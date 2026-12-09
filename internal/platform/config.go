package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

type ProviderConfig struct {
	URL         string `json:"url"`
	Label       string `json:"label"`
	ServiceKey  string `json:"service_key"`
	ConnectCode string `json:"connect_code"`
}
type Config struct {
	Addr             string
	DB               string
	CookieSecure     bool
	DemoOTP          bool
	OTPCode          string
	OTPWebhookURL    string
	OTPWebhookBearer string
	AESKey           []byte
	MediaDir         string
	Providers        map[string]ProviderConfig
	HTTPTimeout      time.Duration
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
func loadConfig() (Config, error) {
	c := Config{Addr: env("APP_ADDR", ":8080"), DB: os.Getenv("DATABASE_URL"), CookieSecure: os.Getenv("COOKIE_SECURE") == "true", DemoOTP: os.Getenv("DEMO_OTP_ENABLED") == "true", OTPCode: env("DEMO_OTP_CODE", "12345"), MediaDir: env("MEDIA_DIR", "/data/media"), OTPWebhookURL: os.Getenv("OTP_WEBHOOK_URL"), OTPWebhookBearer: os.Getenv("OTP_WEBHOOK_BEARER"), HTTPTimeout: 175 * time.Second, Providers: map[string]ProviderConfig{}}
	if !c.DemoOTP && c.OTPWebhookURL == "" {
		return c, errors.New("OTP_WEBHOOK_URL required when demo OTP is disabled")
	}
	if c.OTPWebhookURL != "" && !strings.HasPrefix(c.OTPWebhookURL, "https://") {
		return c, errors.New("OTP webhook must be https")
	}
	if c.DB == "" {
		return c, errors.New("DATABASE_URL required")
	}
	key, err := hex.DecodeString(os.Getenv("ENCRYPTION_KEY_HEX"))
	if err != nil || len(key) != 32 {
		return c, errors.New("ENCRYPTION_KEY_HEX must be 64 hex chars (32 bytes)")
	}
	c.AESKey = key
	if raw := os.Getenv("PROVIDER_CONNECTIONS_JSON"); raw != "" {
		if err = json.Unmarshal([]byte(raw), &c.Providers); err != nil {
			return c, fmt.Errorf("PROVIDER_CONNECTIONS_JSON: %w", err)
		}
	}
	// Engine is in this same Go process; do not make a second backend or network service.
	// One account claim is exclusive to a user; a shared account is never silently exposed to everyone.
	if code := os.Getenv("ENGINE_CONNECT_CODE"); len(code) >= 16 {
		serviceKey := os.Getenv("Authorization")
		if serviceKey == "" {
			return c, errors.New("Authorization is required with ENGINE_CONNECT_CODE")
		}
		c.Providers["builtin"] = ProviderConfig{URL: "http://engine.internal", Label: "موتور داخلی", ServiceKey: serviceKey, ConnectCode: code}
	}
	// A blank config means demo-only mode. Never infer credentials from browser sessions.
	for id, p := range c.Providers {
		if id == "demo" || len(id) > 64 || p.ConnectCode == "" || len(p.ConnectCode) < 16 || p.URL == "" || p.ServiceKey == "" {
			return c, fmt.Errorf("invalid provider config %q", id)
		}
		if !strings.HasPrefix(p.URL, "https://") && !strings.HasPrefix(p.URL, "http://") {
			return c, fmt.Errorf("invalid provider URL %q", id)
		}
	}
	return c, nil
}
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func same(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 && len(a) == len(b)
}
func (c Config) encrypt(raw string) ([]byte, error) {
	block, err := aes.NewCipher(c.AESKey)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, []byte(raw), nil), nil
}
