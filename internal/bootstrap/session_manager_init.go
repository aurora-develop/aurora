// Package bootstrap این فایل session token manager رو در startup راه‌اندازی می‌کنه.
//
// نحوه استفاده:
//   1. این فایل رو در internal/bootstrap/ کپی کن
//   2. در bootstrap.Init() بعد از آماده شدن router، تابع StartSessionTokenManager رو صدا بزن
//
// نمونه کد برای اضافه کردن به internal/bootstrap/bootstrap.go (یا فایل init اصلی):
//
//   func Init() (*Application, error) {
//       // ... کد موجود ...
//
//       // شروع session token manager برای refresh خودکار access token
//       authresolver.StartSessionTokenManager()
//
//       return app, nil
//   }
//
// برای ثبت route ها در router.go:
//
//   sessionHandler := handler.NewSessionTokenHandler()
//   admin := router.Group("/admin")
//   admin.Use(authMiddleware) // اگه middleware داری
//   {
//       admin.GET("/session-tokens", sessionHandler.List)
//       admin.POST("/session-tokens", sessionHandler.Add)
//       admin.DELETE("/session-tokens/:index", sessionHandler.Delete)
//       admin.POST("/session-tokens/refresh", sessionHandler.Refresh)
//       admin.GET("/session-tokens/stats", sessionHandler.Stats)
//   }
package bootstrap

import (
	"time"

	"aurora/internal/chatgpt"
)

// StartSessionTokenManager session token manager رو راه‌اندازی می‌کنه و
// refresh دوره‌ای هر ۱۰ دقیقه رو استارت می‌زنه.
//
// این تابع باید یک‌بار در startup صدا زده بشه (مثلاً در bootstrap.Init).
// اگر proxy در environment تنظیم شده باشه، اون هم ست می‌کنه.
func StartSessionTokenManager(proxy string) {
	mgr := chatgpt.GetSessionTokenManager()

	if proxy != "" {
		mgr.SetProxy(proxy)
	}

	// refresh هر ۱۰ دقیقه
	mgr.StartBackgroundRefresh(10 * time.Minute)
}
