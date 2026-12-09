package handler

import (
        "fmt"
        "net/http"
        "strconv"
        "time"

        "github.com/ostaddehdari/chatgptclone/internal/chatgpt"

        "github.com/gin-gonic/gin"
)

// SessionTokenHandler HTTP API برای مدیریت session token ها از React UI.
//
// Endpoint ها:
//   GET    /admin/session-tokens           لیست همه token ها (mask شده)
//   POST   /admin/session-tokens           اضافه کردن session token جدید
//   DELETE /admin/session-tokens/:index    حذف یک token
//   POST   /admin/session-tokens/refresh   force refresh همه token ها
//   GET    /admin/session-tokens/stats     آمار کلی
type SessionTokenHandler struct {
        manager *chatgpt.SessionTokenManager
}

// NewSessionTokenHandler یک handler جدید می‌سازه.
func NewSessionTokenHandler() *SessionTokenHandler {
        return &SessionTokenHandler{
                manager: chatgpt.GetSessionTokenManager(),
        }
}

// addSessionTokenRequest بدنه درخواست POST /admin/session-tokens
type addSessionTokenRequest struct {
        SessionToken string `json:"session_token" binding:"required"`
}

// List همه session token ها رو برمی‌گردونه (token ها mask شده).
// GET /admin/session-tokens
func (h *SessionTokenHandler) List(c *gin.Context) {
        tokens := h.manager.ListTokens()
        c.JSON(http.StatusOK, gin.H{
                "tokens": tokens,
                "count":  len(tokens),
        })
}

// Add یک session token جدید اضافه می‌کنه و بلافاصله access token می‌گیره.
// POST /admin/session-tokens
// Body: {"session_token": "..."}
func (h *SessionTokenHandler) Add(c *gin.Context) {
        var req addSessionTokenRequest
        if err := c.ShouldBindJSON(&req); err != nil {
                c.JSON(http.StatusBadRequest, gin.H{
                        "error":   "invalid request",
                        "detail":  err.Error(),
                        "message": "session_token field is required",
                })
                return
        }

        entry, err := h.manager.AddToken(req.SessionToken)
        if err != nil {
                c.JSON(http.StatusConflict, gin.H{
                        "error":   err.Error(),
                        "message": "Failed to add session token",
                })
                return
        }

        // mask کردن توکن برای پاسخ
        responseEntry := *entry
        responseEntry.Token = maskTokenForResponse(entry.Token)
        responseEntry.AccessToken = maskTokenForResponse(entry.AccessToken)

        c.JSON(http.StatusOK, gin.H{
                "message": "Session token added and access token fetched successfully",
                "entry":   responseEntry,
                "valid":   entry.Valid,
        })
}

// Delete یک session token رو با index حذف می‌کنه.
// DELETE /admin/session-tokens/:index
func (h *SessionTokenHandler) Delete(c *gin.Context) {
        indexStr := c.Param("index")
        index, err := strconv.Atoi(indexStr)
        if err != nil {
                c.JSON(http.StatusBadRequest, gin.H{
                        "error": "invalid index",
                })
                return
        }

        if err := h.manager.RemoveToken(index); err != nil {
                c.JSON(http.StatusNotFound, gin.H{
                        "error":   err.Error(),
                        "message": "Token not found",
                })
                return
        }

        c.JSON(http.StatusOK, gin.H{
                "message": "Session token removed",
        })
}

// Refresh همه session token ها رو force-refresh می‌کنه.
// POST /admin/session-tokens/refresh
func (h *SessionTokenHandler) Refresh(c *gin.Context) {
        // در goroutine اجرا کن تا timeout نشه
        done := make(chan struct{})
        go func() {
                h.manager.RefreshAll()
                close(done)
        }()

        // تا ۳۰ ثانیه صبر کن
        select {
        case <-done:
                c.JSON(http.StatusOK, gin.H{
                        "message": "All session tokens refreshed",
                        "stats":   h.manager.GetStats(),
                })
        case <-time.After(30 * time.Second):
                c.JSON(http.StatusAccepted, gin.H{
                        "message": "Refresh is still running in background. Check stats in a few seconds.",
                        "stats":   h.manager.GetStats(),
                })
        }
}

// Stats آمار کلی برمی‌گردونه.
// GET /admin/session-tokens/stats
func (h *SessionTokenHandler) Stats(c *gin.Context) {
        c.JSON(http.StatusOK, h.manager.GetStats())
}

// maskTokenForResponse یک token رو برای پاسخ HTTP mask می‌کنه.
func maskTokenForResponse(token string) string {
        if len(token) <= 12 {
                return ""
        }
        return fmt.Sprintf("%s...%s", token[:6], token[len(token)-6:])
}
