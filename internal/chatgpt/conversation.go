package chatgpt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"aurora/httpclient"
	"aurora/internal/accounts"
	"aurora/internal/browserfp"
	"aurora/internal/telemetry"
	chatgpt_types "aurora/typings/chatgpt"
	official_types "aurora/typings/official"
)

// PrepareState 表示 /f/conversation/prepare 的客户端状态机:
// none -> sent -> success -> conversation
type PrepareState string

const (
	PrepareStateNone    PrepareState = "none"
	PrepareStateSent    PrepareState = "sent"
	PrepareStateSuccess PrepareState = "success"
)

// conversationInitResponse 是 POST /conversation/init 的响应。
type conversationInitResponse struct {
	Type             string `json:"type"`
	BannerInfo       any    `json:"banner_info"`
	DefaultModelSlug string `json:"default_model_slug"`
	AtlasModeEnabled any    `json:"atlas_mode_enabled"`
}

// POSTConversationInit 调用 /conversation/init 建立会话上下文。
func POSTConversationInit(client httpclient.AuroraHttpClient, account *accounts.Account, state *ChatClientState) (*conversationInitResponse, error) {
	var apiUrl string
	if account != nil && account.Type == accounts.TypeNoAuth {
		apiUrl = strings.Replace(BaseURL, "backend-api", "backend-anon", 1) + "/conversation/init"
	} else {
		apiUrl = BaseURL + "/conversation/init"
	}
	targetPath := "/backend-api/conversation/init"
	header := createBaseHeaderForState(state)
	header.Set("Accept", "*/*")
	header.Set("Content-Type", "application/json")
	header.Set("Oai-Client-Session", telemetry.Default().HeaderValue())
	header.Set("X-Openai-Rate-Limit-Join-Workspace-Composer", "1")
	header.Set("X-Openai-Target-Path", targetPath)
	header.Set("X-Openai-Target-Route", targetPath)
	if account != nil && account.Type == accounts.TypeNoAuth && account.Token != "" {
		header.Set("Oai-Device-Id", account.Token)
		header.Set("Oai-Did", account.Token)
	}
	if account != nil && !(account.Type == accounts.TypeNoAuth) && account.Token != "" {
		header.Set("Authorization", "Bearer "+account.Token)
	}
	setTeamAccountHeader(header, account)
	// 抓包: system_hints/gizmo_id 显式为 null, timezone 取浏览器所在时区。
	payload := map[string]any{
		"conversation_id":         nil,
		"conversation_origin":     nil,
		"gizmo_id":                nil,
		"requested_default_model": nil,
		"system_hints":            nil,
		"timezone":                conversationTimezone(),
		"timezone_offset_min":     conversationTimezoneOffset(),
	}
	bodyJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	response, err := client.Request(http.MethodPost, apiUrl, header, nil, bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("conversation init failed: %s", readResponseSnippet(response.Body, 500))
	}
	var result conversationInitResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return nil, err
	}
	return &result, nil
}

func getConduitToken(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, chatToken *TurnStile, turnTraceID string) (string, error) {
	return getConduitTokenWithState(client, message, account, chatToken, turnTraceID, nil, PrepareStateNone, "")
}

func getConduitTokenWithState(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, chatToken *TurnStile, turnTraceID string, state *ChatClientState, prepareState PrepareState, previousConduitToken string) (string, error) {
	message = requestWithClientState(message, state)
	apiUrl, targetPath := conversationURL(account, "/f/conversation/prepare")
	parentMessageID := message.ParentMessageID
	if parentMessageID == "" {
		parentMessageID = "client-created-root"
	}
	// 抓包 (2026-12-18) 的 /f/conversation/prepare 字段集合:
	// 已移除 conversation_mode / system_hints / supports_buffering,
	// 新增 browser_context / is_do_not_remember / client_prepare_draft_length。
	payload := map[string]interface{}{
		"action":                      "next",
		"model":                       conversationPrepareModel(message.Model),
		"parent_message_id":           parentMessageID,
		"timezone":                    conversationTimezone(),
		"timezone_offset_min":         conversationTimezoneOffset(),
		"is_do_not_remember":          message.HistoryAndTrainingDisabled,
		"client_contextual_info":      chatgpt_types.ConversationContextualInfo(message.ClientContextualInfo, false),
		"browser_context":             map[string]string{"instance_id": oaiBrowserInstance},
		"supported_encodings":         []string{"v1"},
		"client_prepare_state":        string(prepareState),
		"client_prepare_dispatch":     "debounced",
		"client_prepare_source":       "composer_editor_state",
		"local_function_names":        []string{"local.continue_in_work"},
		"client_prepare_draft_length": len([]rune(conversationPartialText(message))),
	}
	if prepareState == PrepareStateSent || prepareState == PrepareStateSuccess {
		draft := conversationPartialText(message)
		payload["partial_query"] = map[string]interface{}{
			"id":      uuid.NewString(),
			"author":  map[string]string{"role": "user"},
			"content": map[string]interface{}{"content_type": "text", "parts": []string{draft}},
		}
		// 抓包: 上下文变化触发的 prepare 用 immediate + context_change。
		payload["client_prepare_dispatch"] = "immediate"
		payload["client_prepare_source"] = "context_change"
	}
	if message.ConversationID != "" {
		payload["conversation_id"] = message.ConversationID
	}
	// system_hints 仅在有值时下发 (reason / picture_v2);抓包的普通对话没有该字段。
	if len(message.SystemHints) > 0 {
		payload["system_hints"] = append([]string(nil), message.SystemHints...)
	}
	bodyJSON, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	header := conversationHeadersWithState(account, chatToken, "*/*", targetPath, previousConduitToken, turnTraceID, state)
	response, err := client.Request(http.MethodPost, apiUrl, header, nil, bytes.NewReader(bodyJSON))
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("conversation prepare failed: %s", string(body))
	}
	var result struct {
		ConduitToken string `json:"conduit_token"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	return result.ConduitToken, nil
}

// PrepareConversationConduit 执行单步 prepare（无 state）。
func PrepareConversationConduit(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, proxy string, turnTraceID string) (string, error) {
	return PrepareConversationConduitWithState(client, message, account, proxy, turnTraceID, nil)
}

// PrepareConversationConduitWithState 执行单步 prepare（带 state）。
func PrepareConversationConduitWithState(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, proxy string, turnTraceID string, state *ChatClientState) (string, error) {
	if proxy != "" {
		client.SetProxy(proxy)
	}
	return getConduitTokenWithState(client, message, account, nil, turnTraceID, state, PrepareStateNone, "")
}

// PrepareConversationConduitFull 走完整的 none -> sent -> success 三态。
func PrepareConversationConduitFull(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, proxy string, turnTraceID string, state *ChatClientState) (string, error) {
	if proxy != "" {
		client.SetProxy(proxy)
	}
	ensureBootstrapped(client, account)
	token1, err := getConduitTokenWithState(client, message, account, nil, turnTraceID, state, PrepareStateNone, "")
	if err != nil {
		return "", fmt.Errorf("prepare(none) failed: %w", err)
	}
	token2, err := getConduitTokenWithState(client, message, account, nil, turnTraceID, state, PrepareStateSent, token1)
	if err != nil {
		return "", fmt.Errorf("prepare(sent) failed: %w", err)
	}
	token3, err := getConduitTokenWithState(client, message, account, nil, turnTraceID, state, PrepareStateSuccess, token2)
	if err != nil {
		return "", fmt.Errorf("prepare(success) failed: %w", err)
	}
	return token3, nil
}

// PrepareConversationConduitFullWithSentinel 走完整三态 + sentinel headers。
func PrepareConversationConduitFullWithSentinel(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, proxy string, turnTraceID string, state *ChatClientState, turnStile *TurnStile) (string, error) {
	if proxy != "" {
		client.SetProxy(proxy)
	}
	ensureBootstrapped(client, account)
	token1, err := getConduitTokenWithState(client, message, account, turnStile, turnTraceID, state, PrepareStateNone, "")
	if err != nil {
		return "", fmt.Errorf("prepare(none) failed: %w", err)
	}
	token2, err := getConduitTokenWithState(client, message, account, turnStile, turnTraceID, state, PrepareStateSent, token1)
	if err != nil {
		return "", fmt.Errorf("prepare(sent) failed: %w", err)
	}
	token3, err := getConduitTokenWithState(client, message, account, turnStile, turnTraceID, state, PrepareStateSuccess, token2)
	if err != nil {
		return "", fmt.Errorf("prepare(success) failed: %w", err)
	}
	return token3, nil
}

func conversationPrepareModel(model string) string {
	if model == "" {
		return "auto"
	}
	return model
}

// conversationTimezone 返回浏览器指纹里的 IANA 时区 (抓包: Asia/Shanghai)。
func conversationTimezone() string {
	if fp := browserfp.Get(); fp != nil && fp.Timezone != "" {
		return fp.Timezone
	}
	return "Asia/Shanghai"
}

// conversationTimezoneOffset 返回 getTimezoneOffset() 语义的分钟数
// (东八区 = -480,与浏览器一致)。
func conversationTimezoneOffset() int {
	loc, err := time.LoadLocation(conversationTimezone())
	if err != nil {
		return -480
	}
	_, offsetSeconds := time.Now().In(loc).Zone()
	return -offsetSeconds / 60
}

func conversationPartialText(message chatgpt_types.ChatGPTRequest) string {
	for i := len(message.Messages) - 1; i >= 0; i-- {
		msg := message.Messages[i]
		if msg.Author.Role != "user" {
			continue
		}
		for _, part := range msg.Content.Parts {
			if text, ok := part.(string); ok && strings.TrimSpace(text) != "" {
				return runeSlice(text, 5)
			}
		}
	}
	return "h"
}

func runeSlice(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) > maxRunes {
		r = r[:maxRunes]
	}
	return string(r)
}

func conversationPrepareClientContext(message chatgpt_types.ChatGPTRequest) map[string]interface{} {
	info := map[string]interface{}{"app_name": "chatgpt.com"}
	for key, value := range message.ClientContextualInfo {
		info[key] = value
	}
	info["app_name"] = "chatgpt.com"
	return info
}

func sanitizeConversationCompletionRequest(message chatgpt_types.ChatGPTRequest) chatgpt_types.ChatGPTRequest {
	// 线上协议已不含 enable_message_followups / supports_buffering /
	// supported_encodings 这些开关;supported_encodings 由 MarshalWire 统一写 ["v1"]。
	message.EnableMessageFollowups = false
	message.SupportsBuffering = false
	message.SupportedEncodings = nil
	message.ThinkingEffort = normalizeThinkingEffort(message.ThinkingEffort)
	return message
}

func normalizeThinkingEffort(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "", "none", "minimal", "low", "standard":
		return "standard"
	case "medium", "extended":
		return "extended"
	case "high", "xhigh", "max":
		return "max"
	default:
		return "standard"
	}
}

// POSTconversation 发送 /f/conversation（自动 prepare）。
func POSTconversation(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, chat_token *TurnStile, proxy string) (*http.Response, error) {
	if proxy != "" {
		client.SetProxy(proxy)
	}
	turnTraceID := uuid.NewString()
	conduitToken, err := getConduitToken(client, message, account, nil, turnTraceID)
	if err != nil {
		return nil, err
	}
	return POSTconversationPrepared(client, message, account, chat_token, proxy, conduitToken, turnTraceID)
}

// POSTconversationPrepared 发送准备好的 /f/conversation（无 state）。
func POSTconversationPrepared(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, chat_token *TurnStile, proxy string, conduitToken string, turnTraceID string) (*http.Response, error) {
	return POSTconversationPreparedWithState(client, message, account, chat_token, proxy, conduitToken, turnTraceID, nil)
}

// POSTconversationPreparedWithState 发送准备好的 /f/conversation（带 state）。
func POSTconversationPreparedWithState(client httpclient.AuroraHttpClient, message chatgpt_types.ChatGPTRequest, account *accounts.Account, chat_token *TurnStile, proxy string, conduitToken string, turnTraceID string, state *ChatClientState) (*http.Response, error) {
	if proxy != "" {
		client.SetProxy(proxy)
	}
	message = requestWithClientState(message, state)
	message = sanitizeConversationCompletionRequest(message)
	apiUrl, targetPath := conversationURL(account, "/f/conversation")
	if API_REVERSE_PROXY != "" {
		apiUrl = API_REVERSE_PROXY
	}
	body_json, err := message.MarshalWire(oaiBrowserInstance)
	if err != nil {
		return &http.Response{}, err
	}
	header := conversationHeadersWithState(account, chat_token, "text/event-stream", targetPath, conduitToken, turnTraceID, state)
	if account.Type == accounts.TypeNoAuth {
		client.SetCookies("https://chatgpt.com", []*http.Cookie{
			{Name: "oai-device-id", Value: account.Token, Path: "/", Domain: "chatgpt.com"},
		})
	}

	response, err := client.Request(http.MethodPost, apiUrl, header, nil, bytes.NewBuffer(body_json))
	if err != nil {
		return nil, err
	}
	return response, nil
}

// UpstreamError 把上游的非 200 响应转换为下游错误体。响应正常时返回 nil。
func UpstreamError(response *http.Response) gin.H {
	if response.StatusCode == http.StatusOK {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	var upstream map[string]interface{}
	if err := json.Unmarshal(body, &upstream); err != nil {
		return gin.H{"error": gin.H{
			"message": "Unknown error",
			"type":    "internal_server_error",
			"param":   nil,
			"code":    "500",
			"details": string(body),
		}}
	}
	return gin.H{"error": gin.H{
		"message": upstream["detail"],
		"type":    response.Status,
		"param":   nil,
		"code":    "error",
	}}
}

// Handle_request_error 检查响应状态码并在出错时写入 gin.Context。
func Handle_request_error(c *gin.Context, response *http.Response) bool {
	payload := UpstreamError(response)
	if payload == nil {
		return false
	}
	c.JSON(response.StatusCode, payload)
	return true
}

// ContinueInfo 表示需要继续对话的信息。
type ContinueInfo struct {
	ConversationID string `json:"conversation_id"`
	ParentID       string `json:"parent_id"`
}

// HandlerResult 是 HandlerDetailedWithOptions 的返回值。
type HandlerResult struct {
	Text              string
	ThinkingText      string
	ConversationID    string
	ParentMessageID   string
	Sentinel          []map[string]interface{}
	ArtifactSignals   []ArtifactSignal
	SandboxArtifacts  []SandboxArtifact
	PDFArtifacts      []PDFArtifact
	GeneratedImageIDs []string
	StopSent          bool
	Continue          *ContinueInfo
	ToolCalls         []official_types.ToolCall
	// Err 表示流在正常结束前中断（上游报错、连接断开或下游离开），此时其余字段不可用。
	Err error
	// ErrReported 表示错误内容已经写给下游，调用方不应重复输出。
	ErrReported bool
}
