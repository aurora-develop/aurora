package platform

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

type otpRate struct {
	mu       sync.Mutex
	counters map[string][]time.Time
}

func newOTPRate() *otpRate { return &otpRate{counters: map[string][]time.Time{}} }
func (l *otpRate) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	a := l.counters[key][:0]
	for _, t := range l.counters[key] {
		if now.Sub(t) < 10*time.Minute {
			a = append(a, t)
		}
	}
	if len(a) >= 8 {
		l.counters[key] = a
		return false
	}
	l.counters[key] = append(a, now)
	return true
}

type session struct {
	Token     string
	User      string
	Phone     string
	Pending   string
	CSRF      string
	OTPDigest string
}
type contextKey string

const userKey contextKey = "cgc_user"

func phoneNorm(v string) string {
	v = strings.NewReplacer("۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9", "٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9", " ", "", "-", "", "(", "", ")", "").Replace(v)
	if strings.HasPrefix(v, "+98") && len(v) == 13 {
		v = "0" + v[3:]
	}
	if strings.HasPrefix(v, "0098") && len(v) == 14 {
		v = "0" + v[4:]
	}
	return v
}

var phonePattern = regexp.MustCompile(`^\+?[0-9]{10,15}$`)

func (a *App) cookie(w http.ResponseWriter, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: "cgc_session", Value: value, Path: "/", HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(ttl.Seconds())})
}
func (a *App) readSession(r *http.Request) session {
	ck, err := r.Cookie("cgc_session")
	if err != nil || len(ck.Value) != 64 {
		return session{}
	}
	var s session
	s.Token = ck.Value
	err = a.db.QueryRowContext(r.Context(), `SELECT COALESCE(s.user_id,''), COALESCE(u.phone,''), COALESCE(s.pending_phone,''),COALESCE(s.csrf,''),COALESCE(s.otp_digest,'') FROM sessions s LEFT JOIN users u ON u.id=s.user_id WHERE token_digest=$1 AND expires_at>now()`, sha(s.Token)).Scan(&s.User, &s.Phone, &s.Pending, &s.CSRF, &s.OTPDigest)
	if err != nil {
		return session{}
	}
	return s
}
func (a *App) sessionInfo(w http.ResponseWriter, r *http.Request) {
	s := a.readSession(r)
	send(w, 200, Resp{"signedIn": s.User != "", "phone": s.Phone, "csrf": s.CSRF, "pending": s.Pending, "sessionArchiveEnabled": true})
}
func (a *App) sendOTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("x-cgc-ui") != "1" {
		bad(w, 403, "Invalid client request")
		return
	}
	b := bodyJSON(w, r)
	if b == nil {
		return
	}
	p := phoneNorm(stringVal(b["phone"]))
	if !phonePattern.MatchString(p) {
		bad(w, 400, "شماره موبایل معتبر وارد کنید.")
		return
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.rate.allow(host + ":" + p + ":send") {
		bad(w, 429, "تعداد درخواست‌های کد بیش از حد مجاز است.")
		return
	}
	token := randomHex(32)
	otpDigest := ""
	otpCode := ""
	if !a.cfg.DemoOTP {
		n, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			bad(w, 500, "تولید کد ممکن نیست.")
			return
		}
		otpCode = fmt.Sprintf("%06d", n.Int64())
		otpDigest = sha(token + ":" + otpCode)
	}
	if _, err := a.db.ExecContext(r.Context(), `INSERT INTO sessions(token_digest,pending_phone,otp_digest,expires_at) VALUES($1,$2,$3,now()+interval '10 minutes')`, sha(token), p, otpDigest); err != nil {
		failDB(w, err)
		return
	}
	if !a.cfg.DemoOTP {
		raw, _ := json.Marshal(Resp{"phone": p, "code": otpCode})
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "POST", a.cfg.OTPWebhookURL, bytes.NewReader(raw))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if a.cfg.OTPWebhookBearer != "" {
				req.Header.Set("Authorization", "Bearer "+a.cfg.OTPWebhookBearer)
			}
			// Use a separate timeout; main AI model client has a much longer timeout.
			resp, requestErr := (&http.Client{Timeout: 10 * time.Second}).Do(req)
			if requestErr != nil {
				err = requestErr
			} else {
				resp.Body.Close()
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					err = fmt.Errorf("SMS webhook returned %d", resp.StatusCode)
				}
			}
		}
		if err != nil {
			_, _ = a.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_digest=$1`, sha(token))
			bad(w, 502, "ارسال کد تأیید ناموفق بود.")
			return
		}
	}
	a.cookie(w, token, 10*time.Minute)
	send(w, 200, Resp{"pending": p})
}
func (a *App) verifyOTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("x-cgc-ui") != "1" {
		bad(w, 403, "Invalid client request")
		return
	}
	s := a.readSession(r)
	if s.Pending == "" {
		bad(w, 400, "ابتدا شماره موبایل را ثبت کنید.")
		return
	}
	b := bodyJSON(w, r)
	if b == nil {
		return
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !a.rate.allow(host + ":" + s.Pending + ":verify") {
		bad(w, 429, "تعداد تلاش‌ها بیش از حد مجاز است.")
		return
	}
	code := phoneNorm(stringVal(b["code"]))
	valid := false
	if a.cfg.DemoOTP {
		valid = same(code, a.cfg.OTPCode)
	} else {
		valid = same(sha(s.Token+":"+code), s.OTPDigest)
	}
	if !valid {
		bad(w, 400, "کد تأیید معتبر نیست.")
		return
	}
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		failDB(w, err)
		return
	}
	defer tx.Rollback()
	user := "usr_" + randomHex(12)
	err = tx.QueryRowContext(r.Context(), `INSERT INTO users(id,phone) VALUES($1,$2) ON CONFLICT(phone) DO UPDATE SET phone=excluded.phone RETURNING id`, user, s.Pending).Scan(&user)
	if err != nil {
		failDB(w, err)
		return
	}
	token := randomHex(32)
	csrf := randomHex(24)
	_, err = tx.ExecContext(r.Context(), `INSERT INTO sessions(token_digest,user_id,csrf,expires_at) VALUES($1,$2,$3,now()+interval '30 days')`, sha(token), user, csrf)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_digest=$1`, sha(s.Token))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		failDB(w, err)
		return
	}
	a.cookie(w, token, 30*24*time.Hour)
	send(w, 200, Resp{"signedIn": true, "phone": s.Pending, "csrf": csrf, "sessionArchiveEnabled": true})
}
func (a *App) resetOTP(w http.ResponseWriter, r *http.Request) {
	s := a.readSession(r)
	if s.Token != "" {
		_, _ = a.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_digest=$1`, sha(s.Token))
	}
	a.cookie(w, "", -1)
	w.WriteHeader(204)
}
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	s := a.readSession(r)
	if s.User == "" {
		bad(w, 401, "ابتدا وارد شوید.")
		return
	}
	if !same(r.Header.Get("x-csrf-token"), s.CSRF) {
		bad(w, 403, "CSRF نامعتبر است.")
		return
	}
	_, _ = a.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_digest=$1`, sha(s.Token))
	a.cookie(w, "", -1)
	w.WriteHeader(204)
}
func (a *App) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := a.readSession(r)
		if s.User == "" {
			bad(w, 401, "ابتدا وارد شوید.")
			return
		}
		if r.Method != "GET" && !same(r.Header.Get("x-csrf-token"), s.CSRF) {
			bad(w, 403, "نشست را دوباره بارگیری کنید.")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, s.User)))
	}
}
func owner(r *http.Request) string { v, _ := r.Context().Value(userKey).(string); return v }
func queryExists(db *sql.DB, ctx context.Context, sqlText string, args ...any) bool {
	var ok bool
	_ = db.QueryRowContext(ctx, sqlText, args...).Scan(&ok)
	return ok
}
