package bootstrap

import (
	"time"

	"github.com/ostaddehdari/chatgptclone/internal/chatgpt"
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
