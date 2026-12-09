package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	_ "github.com/lib/pq"
	"github.com/ostaddehdari/chatgptclone/internal/platform/migrations"
)

type App struct {
	cfg    Config
	db     *sql.DB
	http   *http.Client
	mux    *http.ServeMux
	rate   *otpRate
	engine http.Handler
}

func New() (*App, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("postgres", cfg.DB)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(6)
	db.SetConnMaxLifetime(20 * time.Minute)
	app := &App{cfg: cfg, db: db, http: &http.Client{Timeout: cfg.HTTPTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, rate: newOTPRate()}
	app.routes()
	return app, nil
}

// Initialize prepares the PostgreSQL schema. The platform is hosted inside the original Go process.
func (a *App) Initialize(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if err := a.db.PingContext(c); err != nil {
		return fmt.Errorf("PostgreSQL: %w", err)
	}
	return a.applyMigrations(c)
}
func (a *App) Close() error                   { return a.db.Close() }
func (a *App) Handler() http.Handler          { return a.mux }
func (a *App) SetEngine(handler http.Handler) { a.engine = handler }

type Resp map[string]any

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func bad(w http.ResponseWriter, status int, message string) {
	send(w, status, Resp{"error": Resp{"message": message, "code": "request_error"}})
}
func readJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		bad(w, 400, "JSON درخواست معتبر نیست.")
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		bad(w, 400, "درخواست باید یک JSON واحد باشد.")
		return false
	}
	return true
}
func stringVal(v any) string {
	if x, ok := v.(string); ok {
		return strings.TrimSpace(x)
	}
	return ""
}
func bodyJSON(w http.ResponseWriter, r *http.Request) map[string]any {
	var m map[string]any
	if !readJSON(w, r, 2<<20, &m) {
		return nil
	}
	if m == nil {
		bad(w, 400, "بدنه درخواست نامعتبر است.")
	}
	return m
}
func (a *App) routes() {
	mux := http.NewServeMux()
	a.mux = mux
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.PingContext(r.Context()); err != nil {
			bad(w, 503, "database unavailable")
			return
		}
		send(w, 200, Resp{"status": "ok", "service": "chatgptclone", "database": "postgresql"})
	})
	mux.HandleFunc("GET /session", a.sessionInfo)
	mux.HandleFunc("POST /auth/phone", a.sendOTP)
	mux.HandleFunc("POST /auth/verify", a.verifyOTP)
	mux.HandleFunc("POST /auth/reset", a.resetOTP)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("GET /panel/state", a.authorized(a.state))
	mux.HandleFunc("POST /panel/preferences", a.authorized(a.savePreferences))
	mux.HandleFunc("POST /panel/accounts", a.authorized(a.connectAccount))
	mux.HandleFunc("POST /panel/accounts/session", a.authorized(a.connectWithSession))
	mux.HandleFunc("POST /panel/accounts/session/{id}/refresh", a.authorized(a.refreshSessionAccount))
	mux.HandleFunc("DELETE /panel/accounts/{account}", a.authorized(a.disconnectAccount))
	mux.HandleFunc("GET /panel/accounts/{account}/models", a.authorized(a.models))
	mux.HandleFunc("POST /panel/session-archives", a.authorized(a.addArchive))
	mux.HandleFunc("DELETE /panel/session-archives/{id}", a.authorized(a.removeArchive))
	mux.HandleFunc("POST /panel/chats", a.authorized(a.createChat))
	mux.HandleFunc("GET /panel/chats/{id}", a.authorized(a.readChat))
	mux.HandleFunc("PATCH /panel/chats/{id}", a.authorized(a.patchChat))
	mux.HandleFunc("DELETE /panel/chats/{id}", a.authorized(a.deleteChat))
	mux.HandleFunc("POST /panel/chats/{id}/events", a.authorized(a.addEvent))
	mux.HandleFunc("POST /panel/chat", a.authorized(a.chatSSE))
	mux.HandleFunc("POST /panel/media", a.authorized(a.saveMedia))
	mux.HandleFunc("GET /panel/media/{id}", a.authorized(a.readMedia))
	mux.HandleFunc("POST /panel/tools/{account}/{operation}", a.authorized(a.toolRequest))
	mux.HandleFunc("POST /panel/keys", a.authorized(a.addKey))
	mux.HandleFunc("DELETE /panel/keys/{id}", a.authorized(a.revokeKey))
	mux.HandleFunc("POST /api/chat", a.apiChat)
	mux.HandleFunc("POST /v1/chat/completions", a.apiCompletions)
	mux.HandleFunc("GET /api/chats/{id}", a.apiReadChat)
	mux.HandleFunc("GET /v1/models", a.apiModels)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { bad(w, 404, "Route not found") })
	a.mux = http.NewServeMux()
	a.mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		if strings.HasPrefix(r.URL.Path, "/panel/") || strings.HasPrefix(r.URL.Path, "/auth/") || strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") || r.URL.Path == "/session" || r.URL.Path == "/healthz" {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	}))
}
func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
func failDB(w http.ResponseWriter, err error) {
	if err != nil {
		log.Printf("database operation failed: %T", err)
		bad(w, 500, "خطای پایگاه داده؛ عملیات کامل نشد.")
	}
}
func getenvOr(k, d string) string {
	v := os.Getenv(k)
	if v == "" {
		return d
	}
	return v
}

func (a *App) applyMigrations(ctx context.Context) error {
	if _, err := a.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY,checksum text NOT NULL,applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := migrations.FS.ReadDir(".")
	if err != nil {
		return err
	}
	files := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	for _, file := range files {
		code, err := migrations.FS.ReadFile(file)
		if err != nil {
			return err
		}
		checksum := sha(string(code))
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		var stored string
		err = tx.QueryRowContext(ctx, `SELECT checksum FROM schema_migrations WHERE version=$1`, file).Scan(&stored)
		if err == nil {
			if stored != checksum {
				tx.Rollback()
				return fmt.Errorf("migration checksum differs for %s", file)
			}
			tx.Rollback()
			continue
		}
		if !isNoRows(err) {
			tx.Rollback()
			return err
		}
		if _, err = tx.ExecContext(ctx, string(code)); err != nil {
			tx.Rollback()
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations(version,checksum) VALUES($1,$2)`, file, checksum); err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
