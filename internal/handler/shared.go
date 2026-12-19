package handler

import (
	"errors"
	"net/http"
	"strings"

	"aurora/httpclient"
	"aurora/httpclient/bogdanfinn"
	"aurora/internal/accounts"
	"aurora/internal/apierrors"
	"aurora/internal/chatgpt"
	"aurora/internal/config"
	chatgpt_types "aurora/typings/chatgpt"
	officialtypes "aurora/typings/official"
	"aurora/util"

	"github.com/bogdanfinn/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var ErrNoAvailable = errors.New("no available account of the requested type")

func respondError(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"error": gin.H{
		"message": err.Error(),
		"type":    "invalid_request_error",
		"param":   nil,
		"code":    http.StatusText(status),
	}})
}

// invalidParam 返回指向具体参数的 invalid_request_error。
func invalidParam(c *gin.Context, param, message, code string) {
	apierrors.JSONError(c, http.StatusBadRequest, "invalid_request_error", message, &param, code)
}

// resolveAccount 从请求 Authorization header 解析账号
// 替代旧的 secretFromAuthorization + accessTokenFromRefreshToken
// 返回 (account, http_status, error)
func resolveAccount(c *gin.Context, pool *accounts.Pool, cfg *config.Config, needsPaid bool) (*accounts.Account, int, error) {
	authHeader := c.GetHeader("Authorization")

	// 提取 Bearer token
	payload := strings.TrimSpace(authHeader)
	if len(payload) >= 7 && strings.EqualFold(payload[:7], "Bearer ") {
		payload = strings.TrimSpace(payload[7:])
	}
	parts := strings.SplitN(payload, ",", 2)
	token := strings.TrimSpace(parts[0])
	teamAccountID := ""
	if len(parts) > 1 {
		teamAccountID = strings.TrimSpace(parts[1])
	}

	// 补充检查专用 header: ChatGPT-Account-ID, Team-Account-ID 等
	for _, header := range []string{"ChatGPT-Account-ID", "Chatgpt-Account-Id", "Team-Account-ID", "X-ChatGPT-Account-ID"} {
		if value := strings.TrimSpace(c.GetHeader(header)); value != "" {
			teamAccountID = value
			break
		}
	}

	expected := cfg.Authorization

	// 无 token 或匹配全局密钥 → 先尝试 free,再 fallback 到 noauth
	if token == "" || (expected != "" && token == expected) {
		acct, err := pool.Acquire(accounts.TypeFree)
		if err != nil || acct == nil {
			// free 池空时(无 session/access/refresh token 账号),fallback 到 noauth(UUID 设备)
			acct, err = pool.Acquire(accounts.TypeNoAuth)
		}
		if err != nil || acct == nil {
			return nil, http.StatusUnauthorized, ErrNoAvailable
		}
		if needsPaid && acct.Type == accounts.TypeNoAuth {
			return nil, http.StatusForbidden, errors.New("this endpoint requires a logged-in ChatGPT account")
		}
		return acct, http.StatusOK, nil
	}

	// access_token (JWT) → 创建/复用临时账号 (受 ENABLE_EXTERNAL_TOKEN 控制)
	if strings.HasPrefix(token, "eyJ") {
		if !cfg.EnableExternalToken {
			return nil, http.StatusUnauthorized, errors.New("external access token disabled (set ENABLE_EXTERNAL_TOKEN=true)")
		}
		proxyURL := cfg.ProxyURL
		if proxyURL == "" {
			proxyURL = cfg.HTTPProxy
		}
		return pool.GetOrCreateTeamAccount(token, teamAccountID, c.GetHeader("User-Agent"), proxyURL), http.StatusOK, nil
	}

	// UUID → noauth 账号
	if _, err := uuid.Parse(token); err == nil {
		if needsPaid {
			return nil, http.StatusForbidden, errors.New("this endpoint requires a paid ChatGPT account")
		}
		acct, err := pool.GetOrCreateDeviceAccount(token)
		if err != nil {
			return nil, http.StatusInternalServerError, err
		}
		return acct, http.StatusOK, nil
	}

	// refresh_token → 换 access_token（有效期内复用，不重复兑换）
	if teamAccountID != "" || len(token) > 64 {
		status := http.StatusOK
		acct, err := pool.GetOrCreateRefreshAccount(token, teamAccountID, func() (*accounts.Account, error) {
			var acct *accounts.Account
			var err error
			acct, status, err = exchangeExternalRefreshToken(token, teamAccountID, cfg.ProxyURL)
			return acct, err
		})
		if err != nil {
			return nil, status, err
		}
		return acct, http.StatusOK, nil
	}

	// 兜底：从池里取
	acct, err := pool.Acquire(accounts.TypeFree)
	if err != nil {
		return nil, http.StatusUnauthorized, ErrNoAvailable
	}
	return acct, http.StatusOK, nil
}

func exchangeExternalRefreshToken(refreshToken, teamAccountID, proxyURL string) (*accounts.Account, int, error) {
	result, status, err := chatgpt.GETTokenForRefreshToken(bogdanfinn.NewStdClient(), refreshToken, proxyURL)
	if err != nil {
		return nil, errorStatus(status), err
	}
	data, _ := result.(map[string]interface{})
	accessToken, _ := data["access_token"].(string)
	if accessToken == "" {
		return nil, http.StatusBadRequest, errors.New("refresh token response did not include access_token")
	}
	acct := accounts.NewAccount(accessToken, accounts.TypeFree, accessToken)
	acct.TeamUserID = teamAccountID
	acct.Proxy = proxyURL
	acct.RefreshToken = refreshToken
	if err := acct.InitClient(); err != nil {
		return nil, http.StatusInternalServerError, err
	}
	return acct, http.StatusOK, nil
}

// errorStatus 保证错误响应使用错误状态码：上游可能以 200 返回缺字段的响应，
// 传输失败时状态码则为 0。
func errorStatus(status int) int {
	if status < http.StatusBadRequest {
		return http.StatusBadGateway
	}
	return status
}

// requireAccount 解析账号并校验登录态与能力，失败时直接写出错误响应。
// feature 用于错误文案，如 "Images API"。
func requireAccount(c *gin.Context, pool *accounts.Pool, cfg *config.Config, feature string, capability accounts.Capability) (*accounts.Account, bool) {
	account, _, err := resolveAccount(c, pool, cfg, true)
	if err != nil {
		apierrors.AuthError(c, http.StatusBadRequest, err.Error())
		return nil, false
	}
	if account.Token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": feature + " requires a logged-in ChatGPT access token."})
		return nil, false
	}
	if !account.Type.Satisfies(capability) {
		c.JSON(http.StatusForbidden, gin.H{"error": feature + " requires a logged-in ChatGPT account."})
		return nil, false
	}
	return account, true
}

// clientFor 返回账号绑定的 HTTP client（已带指纹、代理与连接池）。
// 账号尚未初始化 client 时才临时创建。
func clientFor(account *accounts.Account) httpclient.AuroraHttpClient {
	if account.Client != nil {
		return account.Client
	}
	client := bogdanfinn.NewStdClient()
	client.SetCookies("https://chatgpt.com", chatgpt.BasicCookies)
	if account.Proxy != "" {
		_ = client.SetProxy(account.Proxy)
	}
	return client
}

// initSentinel 执行 sentinel 流程；401 时把账号标记为失效，失败时直接写出错误响应。
func initSentinel(c *gin.Context, pool *accounts.Pool, client httpclient.AuroraHttpClient, account *accounts.Account) (*chatgpt.TurnStile, bool) {
	turnStile, status, err := chatgpt.InitSentinel(client, account, account.Proxy, 0)
	if err != nil {
		if status == http.StatusUnauthorized {
			pool.ReportFailure(account)
		}
		status = errorStatus(status)
		c.JSON(status, gin.H{
			"message": err.Error(),
			"type":    "InitTurnStile_request_error",
			"param":   err,
			"code":    status,
		})
		return nil, false
	}
	return turnStile, true
}

// conversationClientOrder 执行标准的 conversation 流程：
// sentinel → init → ws → prepare → POST
//
// pool 参数用于在 sentinel 401 时标记账号不可用
func conversationClientOrder(client httpclient.AuroraHttpClient, account *accounts.Account, translatedRequest chatgpt_types.ChatGPTRequest, stream bool, state *chatgpt.ChatClientState, pool *accounts.Pool) (*http.Response, *websocket.Conn, *chatgpt.TurnStile, int, error) {
	proxyURL := account.Proxy
	if state != nil {
		state.ApplyToRequest(&translatedRequest)
	}
	turnTraceID := uuid.NewString()

	client.SetCookies("https://chatgpt.com", chatgpt.BasicCookies)

	turnStile, status, err := chatgpt.InitSentinelWithState(client, account, proxyURL, 0, state)
	if err != nil {
		// sentinel 401 说明 token 可能过期，标记账号让 pool 后续绕过
		if status == http.StatusUnauthorized && pool != nil {
			pool.ReportFailure(account)
		}
		return nil, nil, nil, errorStatus(status), err
	}

	chatgpt.POSTConversationInit(client, account, state)

	var wsConn *websocket.Conn
	if chatgpt.RequiresConversationWebsocket(stream, translatedRequest.ThinkingEffort) && account.Type.Satisfies(accounts.CapWebSocket) {
		wsConn, err = chatgpt.DialChatWebsocketWithStateAndProxy(client, account, state, proxyURL)
		if err != nil {
			return nil, nil, nil, http.StatusInternalServerError, err
		}
	}

	var response *http.Response
	conduitToken, err := chatgpt.PrepareConversationConduitFullWithSentinel(client, translatedRequest, account, proxyURL, turnTraceID, state, turnStile)
	if err == nil {
		response, err = chatgpt.POSTconversationPreparedWithState(client, translatedRequest, account, turnStile, proxyURL, conduitToken, turnTraceID, state)
	}
	if err != nil {
		if wsConn != nil {
			wsConn.Close()
		}
		return nil, nil, nil, http.StatusInternalServerError, err
	}
	return response, wsConn, turnStile, http.StatusOK, nil
}

// original_requestHasFiles 检查请求消息中是否包含文件引用
func original_requestHasFiles(request officialtypes.APIRequest) bool {
	for _, message := range request.Messages {
		if len(message.Files()) > 0 {
			return true
		}
	}
	return false
}

// toolCallingEnabled 根据 Config + Tools 列表判定是否启用工具调用模拟。
func toolCallingEnabled(tools []officialtypes.Tool, cfg *config.Config) bool {
	if cfg != nil && !cfg.ToolCallingEnabled {
		return false
	}
	return len(tools) > 0
}

// countMessagesTokens 统计消息的 token 数
func countMessagesTokens(messages []officialtypes.APIMessage) int {
	total := 0
	for _, message := range messages {
		total += util.CountToken(message.Text())
	}
	return total
}

// writeChatCompletionStreamDone 写入流式结束标记
func writeChatCompletionStreamDone(c *gin.Context, stopSent bool, model string, conversationID string) {
	if !stopSent {
		finalLine := officialtypes.StopChunkWithConversation("stop", model, conversationID)
		c.Writer.WriteString("data: " + finalLine.String() + "\n\n")
		c.Writer.Flush()
	}
	c.Writer.WriteString("data: [DONE]\n\n")
	c.Writer.Flush()
}
