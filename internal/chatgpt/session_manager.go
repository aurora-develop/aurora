package chatgpt

import (
        "encoding/base64"
        "encoding/json"
        "fmt"
        "io"
        "net/http"
        "os"
        "strings"
        "sync"
        "time"

        "github.com/ostaddehdari/chatgptclone/httpclient"
        bogdanfinn "github.com/ostaddehdari/chatgptclone/httpclient/bogdanfinn"
)

// SessionTokenEntry یک session token ذخیره‌شده به همراه metadata.
type SessionTokenEntry struct {
        Token          string    `json:"token"`           // session token (ممکنه توسط سرور rotate بشه)
        AccessToken    string    `json:"access_token"`    // access token استخراج‌شده
        Email          string    `json:"email"`           // ایمیل اکانت (از JWT استخراج می‌شه)
        AccountID      string    `json:"account_id"`      // شناسه اکانت (از JWT)
        LastRefresh    time.Time `json:"last_refresh"`    // زمان آخرین refresh موفق
        LastError      string    `json:"last_error"`      // آخرین خطا (اگه بوده)
        Valid          bool      `json:"valid"`           // آیا access token فعلی معتبره؟
        RefreshCount   int       `json:"refresh_count"`   // تعداد refresh موفق
        AddedAt        time.Time `json:"added_at"`        // زمان اضافه شدن
}

// SessionTokenManager session token ها رو مدیریت می‌کنه و خودکار
// access token از https://chatgpt.com/api/auth/session می‌گیره و ذخیره می‌کنه.
//
// کارها:
//   - بارگذاری session_tokens.txt در startup
//   - تبدیل هر session token به access token
//   - نوشتن access token ها در access_tokens.txt
//   - refresh دوره‌ای هر ۱۰ دقیقه
//   - API برای اضافه/حذف از طریق React UI
type SessionTokenManager struct {
        mu            sync.RWMutex
        tokens        []SessionTokenEntry
        sessionFile   string
        accessFile    string
        refreshTicker *time.Ticker
        stopChan      chan struct{}
        proxy         string
        started       bool
}

var (
        globalSessionManager *SessionTokenManager
        smOnce               sync.Once
)

// GetSessionTokenManager singleton instance برمی‌گردونه.
func GetSessionTokenManager() *SessionTokenManager {
        smOnce.Do(func() {
                globalSessionManager = &SessionTokenManager{
                        sessionFile: "session_tokens.txt",
                        accessFile:  "access_tokens.txt",
                        stopChan:    make(chan struct{}),
                }
                globalSessionManager.loadFromFile()
        })
        return globalSessionManager
}

// SetProxy پروکسی رو برای درخواست‌های HTTP ست می‌کنه.
func (m *SessionTokenManager) SetProxy(proxy string) {
        m.mu.Lock()
        defer m.mu.Unlock()
        m.proxy = proxy
}

// StartBackgroundRefresh گوروتین refresh دوره‌ای رو استارت می‌زنه.
// اگر قبلاً استارت خورده باشه، no-op.
func (m *SessionTokenManager) StartBackgroundRefresh(interval time.Duration) {
        m.mu.Lock()
        if m.started {
                m.mu.Unlock()
                return
        }
        m.started = true
        m.mu.Unlock()

        if interval <= 0 {
                interval = 10 * time.Minute
        }

        m.refreshTicker = time.NewTicker(interval)
        go func() {
                // یه refresh اولیه در startup (بعد از ۳ ثانیه تا bootstrap کامل بشه)
                time.Sleep(3 * time.Second)
                m.RefreshAll()

                for {
                        select {
                        case <-m.refreshTicker.C:
                                m.RefreshAll()
                        case <-m.stopChan:
                                m.refreshTicker.Stop()
                                return
                        }
                }
        }()
}

// StopBackgroundRefresh گوروتین رو متوقف می‌کنه.
func (m *SessionTokenManager) StopBackgroundRefresh() {
        m.mu.Lock()
        defer m.mu.Unlock()
        if m.started {
                close(m.stopChan)
                m.started = false
        }
}

// AddToken یک session token جدید اضافه می‌کنه و بلافاصله access token می‌گیره.
// اگر token تکراری باشه error برمی‌گردونه.
func (m *SessionTokenManager) AddToken(sessionToken string) (*SessionTokenEntry, error) {
        sessionToken = strings.TrimSpace(sessionToken)
        if sessionToken == "" {
                return nil, fmt.Errorf("session token cannot be empty")
        }

        m.mu.Lock()
        // چک کردن تکراری
        for _, t := range m.tokens {
                if t.Token == sessionToken {
                        m.mu.Unlock()
                        return nil, fmt.Errorf("session token already exists")
                }
        }
        entry := SessionTokenEntry{
                Token:   sessionToken,
                AddedAt: time.Now(),
        }
        // AddedAt رو برای lookup بعدی capture کن (token ممکنه rotate بشه)
        addedAt := entry.AddedAt
        m.tokens = append(m.tokens, entry)
        m.mu.Unlock()

        // بلافاصله access token بگیر
        m.refreshToken(sessionToken)

        // فایل‌ها رو سیو کن
        m.saveSessionFile()
        m.saveAccessFile()

        // پیدا کردن entry با AddedAt (حتی اگه token rotated شده باشه)
        m.mu.RLock()
        defer m.mu.RUnlock()
        for i := range m.tokens {
                if m.tokens[i].AddedAt.Equal(addedAt) {
                        result := m.tokens[i]
                        return &result, nil
                }
        }
        return nil, fmt.Errorf("token not found after add (may have been removed concurrently)")
}

// RemoveToken یک session token رو با index حذف می‌کنه.
func (m *SessionTokenManager) RemoveToken(index int) error {
        m.mu.Lock()
        defer m.mu.Unlock()

        if index < 0 || index >= len(m.tokens) {
                return fmt.Errorf("index out of range")
        }

        m.tokens = append(m.tokens[:index], m.tokens[index+1:]...)
        m.saveSessionFileUnsafe()
        m.saveAccessFileUnsafe()
        return nil
}

// ListTokens همه token ها رو برمی‌گردونه (token ها mask شده برای امنیت).
func (m *SessionTokenManager) ListTokens() []SessionTokenEntry {
        m.mu.RLock()
        defer m.mu.RUnlock()

        result := make([]SessionTokenEntry, len(m.tokens))
        for i, t := range m.tokens {
                result[i] = t
                // mask کردن token برای امنیت
                result[i].Token = maskToken(t.Token)
                // mask کردن access token
                result[i].AccessToken = maskToken(t.AccessToken)
        }
        return result
}

// GetValidAccessTokens همه access token های معتبر رو برمی‌گردونه (برای accounts.Pool).
func (m *SessionTokenManager) GetValidAccessTokens() []string {
        m.mu.RLock()
        defer m.mu.RUnlock()

        var tokens []string
        for _, t := range m.tokens {
                if t.Valid && t.AccessToken != "" {
                        tokens = append(tokens, t.AccessToken)
                }
        }
        return tokens
}

// GetStats آمار کلی برمی‌گردونه.
func (m *SessionTokenManager) GetStats() map[string]interface{} {
        m.mu.RLock()
        defer m.mu.RUnlock()

        total := len(m.tokens)
        valid := 0
        for _, t := range m.tokens {
                if t.Valid {
                        valid++
                }
        }
        return map[string]interface{}{
                "total":       total,
                "valid":       valid,
                "invalid":     total - valid,
                "last_refresh": m.lastRefreshTime(),
        }
}

func (m *SessionTokenManager) lastRefreshTime() string {
        var last time.Time
        for _, t := range m.tokens {
                if t.LastRefresh.After(last) {
                        last = t.LastRefresh
                }
        }
        if last.IsZero() {
                return ""
        }
        return last.Format(time.RFC3339)
}

// RefreshAll همه session token ها رو refresh می‌کنه.
func (m *SessionTokenManager) RefreshAll() {
        m.mu.RLock()
        tokens := make([]string, len(m.tokens))
        for i, t := range m.tokens {
                tokens[i] = t.Token
        }
        m.mu.RUnlock()

        if len(tokens) == 0 {
                return
        }

        for _, token := range tokens {
                m.refreshToken(token)
        }

        m.saveSessionFile()
        m.saveAccessFile()
}

// refreshToken یک session token رو با https://chatgpt.com/api/auth/session عوض می‌کنه
// و access token جدید استخراج می‌کنه.
func (m *SessionTokenManager) refreshToken(sessionToken string) {
        accessToken, newSessionToken, email, accountID, err := fetchSessionToken(sessionToken, m.getProxy())

        m.mu.Lock()
        defer m.mu.Unlock()

        for i := range m.tokens {
                if m.tokens[i].Token == sessionToken {
                        m.tokens[i].LastRefresh = time.Now()
                        if err != nil {
                                m.tokens[i].LastError = err.Error()
                                m.tokens[i].Valid = false
                                return
                        }
                        m.tokens[i].AccessToken = accessToken
                        m.tokens[i].Email = email
                        m.tokens[i].AccountID = accountID
                        m.tokens[i].LastError = ""
                        m.tokens[i].Valid = true
                        m.tokens[i].RefreshCount++
                        // اگه سرور session token جدید (rotated) داده، آپدت کن
                        if newSessionToken != "" && newSessionToken != sessionToken {
                                m.tokens[i].Token = newSessionToken
                        }
                        return
                }
        }
}

func (m *SessionTokenManager) getProxy() string {
        m.mu.RLock()
        defer m.mu.RUnlock()
        return m.proxy
}

// fetchSessionToken مستقیماً https://chatgpt.com/api/auth/session رو صدا می‌زنه،
// accessToken رو از JSON استخراج می‌کنه، و session token rotated رو از Set-Cookie می‌خونه.
//
// این تابع هسته راه‌حله: بدون این، access_tokens.txt خالی می‌مونه و مدل‌ها نشون داده نمیشن.
func fetchSessionToken(sessionToken, proxy string) (accessToken, newSessionToken, email, accountID string, err error) {
        client := bogdanfinn.NewStdClient()
        if proxy != "" {
                client.SetProxy(proxy)
        }

        url := "https://chatgpt.com/api/auth/session"
        header := make(httpclient.AuroraHeaders)
        header.Set("Authority", "chat.openai.com")
        header.Set("Accept-Language", "en-US,en;q=0.9")
        header.Set("User-Agent", defaultUserAgent())
        header.Set("Accept", "*/*")
        header.Set("Oai-Language", "en-US")
        header.Set("Origin", "https://chatgpt.com")
        header.Set("Referer", "https://chatgpt.com/")
        header.Set("Cookie", "__Secure-next-auth.session-token="+sessionToken)

        resp, err := client.Request(http.MethodGet, url, header, nil, nil)
        if err != nil {
                return "", "", "", "", fmt.Errorf("http request failed: %w", err)
        }
        defer resp.Body.Close()

        if resp.StatusCode != http.StatusOK {
                body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
                return "", "", "", "", fmt.Errorf("status %d: %s", resp.StatusCode, string(body))
        }

        // پاس کردن JSON پاسخ
        var sessionResp struct {
                User struct {
                        ID    string `json:"id"`
                        Email string `json:"email"`
                        Name  string `json:"name"`
                } `json:"user"`
                AccessToken string `json:"accessToken"`
                Expires     string `json:"expires"`
        }
        if err := json.NewDecoder(resp.Body).Decode(&sessionResp); err != nil {
                return "", "", "", "", fmt.Errorf("json decode failed: %w", err)
        }

        if sessionResp.AccessToken == "" {
                return "", "", "", "", fmt.Errorf("empty access token in response (session token may be expired)")
        }

        // استخراج email و account_id از JWT access token
        email = sessionResp.User.Email
        accountID = sessionResp.User.ID
        if email == "" || accountID == "" {
                // fallback: از JWT decode کن
                jwtEmail, jwtSub := parseJWT(sessionResp.AccessToken)
                if email == "" {
                        email = jwtEmail
                }
                if accountID == "" {
                        accountID = jwtSub
                }
        }

        // خواندن session token rotated از Set-Cookie
        for _, cookie := range resp.Cookies() {
                if cookie.Name == "__Secure-next-auth.session-token" {
                        newSessionToken = cookie.Value
                        break
                }
        }

        return sessionResp.AccessToken, newSessionToken, email, accountID, nil
}

// parseJWT payload یک JWT رو decode می‌کنه و sub (user id) برمی‌گردونه.
// email از JWT قابل استخراج نیست چون در nested object هست،
// اما از پاسخ /api/auth/session مستقیم گرفته می‌شه.
func parseJWT(token string) (email, sub string) {
        parts := strings.Split(token, ".")
        if len(parts) != 3 {
                return "", ""
        }
        // base64url decode payload
        payload, err := base64.RawURLEncoding.DecodeString(parts[1])
        if err != nil {
                // fallback به paddingدار
                payload, err = base64.URLEncoding.DecodeString(parts[1] + "==")
                if err != nil {
                        return "", ""
                }
        }

        // JWT OpenAI این ساختار داره:
        // { "sub": "user-xxx", "https://api.openai.com/auth": {...}, ... }
        var claims struct {
                Sub          string `json:"sub"`
                AuthClaim    struct {
                        UserID string `json:"user_id"`
                        Email  string `json:"email"`
                } `json:"https://api.openai.com/auth"`
                ProfileClaim struct {
                        Email string `json:"email"`
                } `json:"https://api.openai.com/profile"`
        }
        _ = json.Unmarshal(payload, &claims)

        if claims.AuthClaim.Email != "" {
                email = claims.AuthClaim.Email
        } else if claims.ProfileClaim.Email != "" {
                email = claims.ProfileClaim.Email
        }
        if claims.Sub != "" {
                sub = claims.Sub
        } else if claims.AuthClaim.UserID != "" {
                sub = claims.AuthClaim.UserID
        }
        return email, sub
}

// loadFromFile session_tokens.txt رو در startup بارگذاری می‌کنه.
// فرمت: هر خط یک session token (می‌تونه با :team_id هم باشه که قسمت team_id نادیده گرفته می‌شه).
func (m *SessionTokenManager) loadFromFile() {
        data, err := os.ReadFile(m.sessionFile)
        if err != nil {
                // فایل وجود نداره — مهم نیست، بعداً save می‌شه
                return
        }

        lines := strings.Split(string(data), "\n")
        m.mu.Lock()
        defer m.mu.Unlock()

        for _, line := range lines {
                line = strings.TrimSpace(line)
                if line == "" || strings.HasPrefix(line, "#") {
                        continue
                }
                // پشتیبانی از فرمت token:team_id
                parts := strings.SplitN(line, ":", 2)
                token := parts[0]
                if token == "" {
                        continue
                }
                m.tokens = append(m.tokens, SessionTokenEntry{
                        Token:   token,
                        AddedAt: time.Now(),
                })
        }
}

// saveSessionFile session_tokens.txt رو با همه token های فعلی می‌نویسه.
func (m *SessionTokenManager) saveSessionFile() {
        m.mu.Lock()
        defer m.mu.Unlock()
        m.saveSessionFileUnsafe()
}

func (m *SessionTokenManager) saveSessionFileUnsafe() {
        var lines []string
        for _, t := range m.tokens {
                if t.Token != "" {
                        lines = append(lines, t.Token)
                }
        }
        content := strings.Join(lines, "\n") + "\n"
        _ = os.WriteFile(m.sessionFile, []byte(content), 0600)
}

// saveAccessFile access_tokens.txt رو با همه access token های معتبر می‌نویسه.
// این فایل توسط accounts.Pool خونده می‌شه تا مدل‌ها و chat completion کار کنن.
func (m *SessionTokenManager) saveAccessFile() {
        m.mu.Lock()
        defer m.mu.Unlock()
        m.saveAccessFileUnsafe()
}

func (m *SessionTokenManager) saveAccessFileUnsafe() {
        var lines []string
        for _, t := range m.tokens {
                if t.Valid && t.AccessToken != "" {
                        lines = append(lines, t.AccessToken)
                }
        }
        content := strings.Join(lines, "\n")
        if content != "" {
                content += "\n"
        }
        _ = os.WriteFile(m.accessFile, []byte(content), 0600)
}

// maskToken یک token رو برای نمایش امن mask می‌کنه.
func maskToken(token string) string {
        if len(token) <= 12 {
                return strings.Repeat("*", len(token))
        }
        return token[:6] + "..." + token[len(token)-6:]
}
