package accounts

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
)

var ErrNoAvailable = errors.New("no available account of the requested type")

// Pool 账号池管理，按类型分三个数组，Acquire 直接取无需遍历
// 临时账号存放在单独的 map 中,以凭据 hash 为 key
type Pool struct {
	mu      sync.Mutex
	noauth  []*Account
	free    []*Account
	puid    []*Account
	cursors [3]int // 0=noauth,1=free,2=puid

	// 临时账号 (由请求携带的外部凭据创建)
	tempMu    sync.Mutex
	temporary map[string]*tempEntry // key = 凭据 hash
}

// tempEntry 是一个临时账号槽位。mu 串行化同一凭据的创建过程，
// 保证并发请求不会重复建立 TLS client 或重复兑换一次性的 refresh token。
type tempEntry struct {
	mu       sync.Mutex
	account  *Account
	lastUsed time.Time // 受 Pool.tempMu 保护
}

// typeIndex 返回 AccountType 在 cursors 中的索引
func typeIndex(t AccountType) int {
	switch t {
	case TypeNoAuth:
		return 0
	case TypeFree:
		return 1
	case TypePUID:
		return 2
	}
	return -1
}

func (p *Pool) sliceFor(t AccountType) *[]*Account {
	switch t {
	case TypeNoAuth:
		return &p.noauth
	case TypeFree:
		return &p.free
	case TypePUID:
		return &p.puid
	}
	return nil
}

func NewPool(initial []*Account) *Pool {
	pool := &Pool{
		temporary: make(map[string]*tempEntry),
	}
	for _, acct := range initial {
		pool.AddAccount(acct)
	}
	return pool
}

// AddAccount 按类型添加到对应数组
func (p *Pool) AddAccount(acct *Account) {
	if acct == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch acct.Type {
	case TypeNoAuth:
		p.noauth = append(p.noauth, acct)
	case TypeFree:
		p.free = append(p.free, acct)
	case TypePUID:
		p.puid = append(p.puid, acct)
	}
}

// Acquire 从对应类型数组中轮询获取一个可用账号
func (p *Pool) Acquire(acctType AccountType) (*Account, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	slice := p.sliceFor(acctType)
	if slice == nil || len(*slice) == 0 {
		return nil, ErrNoAvailable
	}

	idx := typeIndex(acctType)
	if idx < 0 {
		return nil, ErrNoAvailable
	}

	entries := *slice
	for i := 0; i < len(entries); i++ {
		cur := (p.cursors[idx] + i) % len(entries)
		if entries[cur].Status == StatusActive {
			p.cursors[idx] = (cur + 1) % len(entries)
			entries[cur].TotalCalls++
			entries[cur].LastUsed = time.Now()
			return entries[cur], nil
		}
	}

	return nil, ErrNoAvailable
}

// Release 保留接口但不再需要主动调用（统计在 Acquire 时已更新）。
// 保留以防将来改为独占模式需要。
func (p *Pool) Release(acct *Account, result error) {
}

// ReportFailure 标记账号为过期，Acquire 时自动跳过，后续健康检查会尝试续期
func (p *Pool) ReportFailure(acct *Account) bool {
	if acct == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	acct.Status = StatusExpired
	acct.FailedCalls++
	return true
}

// ExpiredAccounts 返回所有过期账号（用于健康检查）
func (p *Pool) ExpiredAccounts() []*Account {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []*Account
	for _, list := range [][]*Account{p.noauth, p.free, p.puid} {
		for _, a := range list {
			if a.Status == StatusExpired {
				out = append(out, a)
			}
		}
	}
	return out
}

// TokenRenewer 续期回调，由 bootstrap 提供
type TokenRenewer func(acct *Account) bool

// StartHealthCheck 启动健康检查 goroutine
func (p *Pool) StartHealthCheck(interval time.Duration, renew TokenRenewer) func() {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				p.runHealthCheck(renew)
			case <-stop:
				return
			}
		}
	}()
	return func() { close(stop) }
}

func (p *Pool) runHealthCheck(renew TokenRenewer) {
	if renew == nil {
		return
	}
	for _, acct := range p.ExpiredAccounts() {
		// 续期会改写 Token / SessionToken。过期账号可能仍被进行中的请求引用，
		// 因此在副本上续期，成功后整体替换，避免并发读写同一个结构体。
		p.mu.Lock()
		renewed := *acct
		p.mu.Unlock()
		if !renew(&renewed) {
			continue
		}
		renewed.Status = StatusActive
		p.replace(acct, &renewed)
		log.Printf("[health] account %.8s renewed successfully", renewed.ID)
	}
}

// replace 用 next 原位替换池中的 old。
func (p *Pool) replace(old, next *Account) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, list := range [][]*Account{p.noauth, p.free, p.puid} {
		for i, acct := range list {
			if acct == old {
				list[i] = next
				return
			}
		}
	}
}

func (p *Pool) isActive(acct *Account) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return acct.Status == StatusActive
}

// ── 临时账号管理 (外部传入的凭据) ─────────────────────────

// GetOrCreateTempAccount 获取或创建外部 access token 对应的临时账号。
func (p *Pool) GetOrCreateTempAccount(token, userAgent string, proxyURL string) *Account {
	return p.GetOrCreateTeamAccount(token, "", userAgent, proxyURL)
}

// GetOrCreateTeamAccount 同 GetOrCreateTempAccount，但按工作区隔离：
// 同一 token 选择不同 team 时使用各自的账号，避免并发请求互相改写 TeamUserID。
func (p *Pool) GetOrCreateTeamAccount(token, teamID, userAgent, proxyURL string) *Account {
	acct, _ := p.temp("access", token, teamID, nil, func() (*Account, error) {
		fp := BrowserFingerprint{
			OaiDeviceID:         uuid.NewString(),
			OaiSessionID:        uuid.NewString(),
			UserAgent:           userAgent,
			ScreenWidth:         1920,
			ScreenHeight:        1080,
			HardwareConcurrency: 8,
			Platform:            "Win32",
			TLSProfileName:      "chrome_154",
		}
		// 如果请求没传 User-Agent,用默认
		if fp.UserAgent == "" {
			fp.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36"
		}
		acct := NewAccount(uuid.NewString(), TypeFree, token)
		acct.ChatGPTAccountID = ExtractChatGPTAccountID(token)
		acct.TeamUserID = teamID
		acct.Fingerprint = fp
		acct.Proxy = proxyURL
		acct.Status = StatusActive
		_ = acct.InitClient()
		return acct, nil
	})
	return acct
}

// GetOrCreateDeviceAccount 获取匿名设备 UUID 对应的账号。
//
// TLS client 在同一 UUID 的请求间复用；返回的是副本，因为匿名流程在 401 时会
// 就地更换 Token，不能让这种改写泄漏到并发请求。
func (p *Pool) GetOrCreateDeviceAccount(deviceID string) (*Account, error) {
	acct, err := p.temp("device", deviceID, "", nil, func() (*Account, error) {
		acct := NewAccount(deviceID, TypeNoAuth, deviceID)
		if err := acct.InitClient(); err != nil {
			return nil, err
		}
		acct.Status = StatusActive
		return acct, nil
	})
	if err != nil {
		return nil, err
	}
	copied := *acct
	return &copied, nil
}

const (
	// 提前于真实过期时间刷新，避免长对话中途失效。
	tokenExpiryMargin = time.Minute
	// access token 不含 exp 时的保守缓存时长。
	defaultTokenLifetime = 10 * time.Minute
)

// GetOrCreateRefreshAccount 获取 refresh token 对应的账号，仅在首次使用、
// access token 过期或账号被标记失效时才调用 exchange 兑换。
func (p *Pool) GetOrCreateRefreshAccount(refreshToken, teamID string, exchange func() (*Account, error)) (*Account, error) {
	usable := func(acct *Account) bool {
		return p.isActive(acct) && time.Now().Before(acct.ExpiresAt)
	}
	return p.temp("refresh", refreshToken, teamID, usable, func() (*Account, error) {
		acct, err := exchange()
		if err != nil {
			return nil, err
		}
		if expiry := ExtractExpiry(acct.Token); expiry.IsZero() {
			acct.ExpiresAt = time.Now().Add(defaultTokenLifetime)
		} else {
			acct.ExpiresAt = expiry.Add(-tokenExpiryMargin)
		}
		acct.Status = StatusActive
		return acct, nil
	})
}

// temp 是临时账号的统一入口：命中则刷新使用时间，未命中或 usable 判定失效时创建。
// 不同凭据之间互不阻塞。
func (p *Pool) temp(kind, credential, teamID string, usable func(*Account) bool, create func() (*Account, error)) (*Account, error) {
	key := tokenHashOf(kind + "\x00" + credential + "\x00" + teamID)
	p.tempMu.Lock()
	entry, ok := p.temporary[key]
	if !ok {
		entry = &tempEntry{}
		p.temporary[key] = entry
	}
	entry.lastUsed = time.Now()
	p.tempMu.Unlock()

	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.account != nil && (usable == nil || usable(entry.account)) {
		return entry.account, nil
	}
	acct, err := create()
	if err != nil {
		return nil, err
	}
	acct.IsTemporary = true
	acct.LastUsed = time.Now()
	stale := entry.account
	entry.account = acct
	closeIdle(stale)
	return acct, nil
}

// closeIdle 释放不再使用的账号所持有的空闲连接；进行中的请求不受影响。
func closeIdle(acct *Account) {
	if acct == nil {
		return
	}
	if client, ok := acct.Client.(interface{ CloseIdleConnections() }); ok {
		client.CloseIdleConnections()
	}
}

// StartTempAccountGC 启动后台 GC,清理 idle 超过 idleTimeout 的临时账号。
// 返回 stop 函数。
func (p *Pool) StartTempAccountGC(idleTimeout time.Duration, interval time.Duration) func() {
	if idleTimeout <= 0 {
		idleTimeout = 10 * time.Minute
	}
	if interval <= 0 {
		interval = 1 * time.Minute
	}
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				p.evictIdleTempAccounts(idleTimeout)
			case <-stop:
				return
			}
		}
	}()
	return func() { close(stop) }
}

func (p *Pool) evictIdleTempAccounts(idleTimeout time.Duration) {
	now := time.Now()
	var evicted []*tempEntry
	p.tempMu.Lock()
	for key, entry := range p.temporary {
		if now.Sub(entry.lastUsed) > idleTimeout {
			delete(p.temporary, key)
			evicted = append(evicted, entry)
		}
	}
	p.tempMu.Unlock()
	for _, entry := range evicted {
		entry.mu.Lock()
		closeIdle(entry.account)
		entry.mu.Unlock()
	}
}

// TokenHashOf 暴露给外部包 (handler) 使用
func TokenHashOf(token string) string {
	return tokenHashOf(token)
}

func tokenHashOf(token string) string {
	h := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", h[:16])
}
