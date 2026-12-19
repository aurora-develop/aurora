package chatgpt

import (
	"io"
	"net/http"
	"sync"
	"time"

	"aurora/httpclient"
	"aurora/internal/accounts"
)

// CookieBootstrap 负责把 Cloudflare 在 chatgpt.com 下发的
// cf_clearance / __cf_bm / session-token / oai-chat-web-route / oai-sc
// / __Secure-oai-is / _dd_s / _uasid / _umsid 等 cookie 引导进 CookieJar。
//
// 真实登录用户(浏览器)首次访问 chatgpt.com 时,CF 会通过 Set-Cookie 注入
// 这些关键 cookie,后续请求会自动带上。Go HTTP client 在没有这些 cookie 的
// 情况下,直接发 /f/conversation/prepare 会被 CF 当作机器人拦截。
//
// CookieBootstrap 不会"破解" Turnstile —— 那是 JS challenge,纯 HTTP 过不去。
// 它只是**接收** CF 在简单 GET 请求(非 challenge 路径)下发的 cookie,并维持
// CookieJar 的活跃度。当 cf_clearance 过期(15-30 分钟)时,需要重新走一次
// 浏览器登录刷新。
//
// 引导状态按 client 隔离：每个账号有自己的 CookieJar，互不阻塞；
// 同一个 client 的并发请求只会触发一次引导。
type CookieBootstrap struct {
	mu      sync.Mutex
	clients map[httpclient.AuroraHttpClient]*clientBootstrap
}

type clientBootstrap struct {
	mu     sync.Mutex
	bootAt time.Time // 受 CookieBootstrap.mu 保护
}

// cookieBootstrapCooldown 是同一 client 两次引导的最小间隔。纯 HTTP 引导经常拿不到
// cf_clearance，没有冷却的话每个对话请求都会重复这几次预热 GET。
const cookieBootstrapCooldown = 10 * time.Minute

var cookieBootstrap = CookieBootstrap{clients: make(map[httpclient.AuroraHttpClient]*clientBootstrap)}

// entry 返回 client 的引导状态，并顺带清理早已过期的条目。
func (b *CookieBootstrap) entry(client httpclient.AuroraHttpClient) *clientBootstrap {
	b.mu.Lock()
	defer b.mu.Unlock()
	if state, ok := b.clients[client]; ok {
		return state
	}
	for key, state := range b.clients {
		if !state.bootAt.IsZero() && time.Since(state.bootAt) > cookieBootstrapCooldown {
			delete(b.clients, key)
		}
	}
	state := &clientBootstrap{}
	b.clients[client] = state
	return state
}

func (b *CookieBootstrap) coolingDown(state *clientBootstrap) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !state.bootAt.IsZero() && time.Since(state.bootAt) < cookieBootstrapCooldown
}

// finish 记录引导结果。全部请求都失败(网络不通)时移除条目，让下个请求可以立即重试。
func (b *CookieBootstrap) finish(client httpclient.AuroraHttpClient, state *clientBootstrap, reached bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if reached {
		state.bootAt = time.Now()
		b.clients[client] = state
	} else {
		delete(b.clients, client)
	}
}

// bootstrapCookieJar 主动访问 chatgpt.com 几个非 challenge 端点,
// 让 CF 把 cf_clearance / __cf_bm 等 cookie 写入 jar。
//
// 返回 true 表示 jar 已经有"基本可用"的 cookie,可以继续发请求。
// 返回 false 表示拿不到(被 CF 拦了)。
func bootstrapCookieJar(client httpclient.AuroraHttpClient, account *accounts.Account) bool {
	state := cookieBootstrap.entry(client)
	state.mu.Lock()
	defer state.mu.Unlock()

	if cookieBootstrap.coolingDown(state) {
		return hasUsableCookies(client.GetCookies("https://chatgpt.com"))
	}

	header := createBaseHeader()
	urls := []string{
		"https://chatgpt.com/",                 // 首页 — CF 注入核心 cookie
		"https://chatgpt.com/api/auth/session", // 拉 session 状态,触发更多 Set-Cookie
		"https://chatgpt.com/cdn-cgi/trace",    // CF trace,简单 200
	}
	reached := false
	for _, u := range urls {
		resp, err := client.Request(http.MethodGet, u, header, nil, nil)
		if err != nil || resp == nil {
			continue
		}
		reached = true
		// tls-client 的 jar 在 Do() 时就会解析 Set-Cookie,这里只需 Drain body 以复用连接
		if resp.Body != nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}
	cookieBootstrap.finish(client, state, reached)
	return hasUsableCookies(client.GetCookies("https://chatgpt.com"))
}

// hasUsableCookies 检查 jar 里是否有"能过 CF"的关键 cookie。
// 至少要有 cf_clearance 或 __Secure-next-auth.session-token.0 之一。
func hasUsableCookies(cookies []*http.Cookie) bool {
	if len(cookies) == 0 {
		return false
	}
	names := make(map[string]bool, len(cookies))
	for _, c := range cookies {
		names[c.Name] = true
	}
	return names["cf_clearance"] || names["__Secure-next-auth.session-token.0"]
}

// ensureBootstrapped 在请求前调用,jar 没初始化就主动引导一次。
// 失败也不 fatal —— 调用方自己判断后续请求是否被 CF 拦截。
func ensureBootstrapped(client httpclient.AuroraHttpClient, account *accounts.Account) {
	cookies := client.GetCookies("https://chatgpt.com")
	if hasUsableCookies(cookies) {
		return
	}
	bootstrapCookieJar(client, account)
}
