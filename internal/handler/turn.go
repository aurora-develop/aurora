package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"aurora/httpclient"
	"aurora/internal/accounts"
	"aurora/internal/chatgpt"
	chatgpt_types "aurora/typings/chatgpt"

	"github.com/bogdanfinn/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// turn 是一次下游请求对应的上游对话回合。
// chat/completions、responses 与工具调用共用它，只在输出协议上有差异。
type turn struct {
	account          *accounts.Account
	client           httpclient.AuroraHttpClient
	state            *chatgpt.ChatClientState
	request          chatgpt_types.ChatGPTRequest
	requestID        string
	model            string // 对下游展示的模型名
	artifactDelivery string
	stream           bool
}

// turnHooks 让调用方介入回合的关键节点。
type turnHooks struct {
	// onAccepted 在上游首次接受请求后、读取正文前调用一次。
	onAccepted func()
	// onText / onThinking 在增量到达时实时调用。
	onText     func(delta string)
	onThinking func(delta string)
	// suppressOutput 关闭内置的 chat.completion.chunk 输出。
	suppressOutput bool
	// sentinelPing 在首次拿到会话 ID 后异步上报一次 sentinel/ping。
	sentinelPing bool
}

// turnResult 是整个回合（含所有 continue 续写）的汇总。
type turnResult struct {
	Text           string
	Thinking       string
	ConversationID string
	Sentinel       []map[string]interface{}
	StopSent       bool
}

// turnError 是回合失败的原因，可按当前响应状态选择合适的输出形式。
type turnError struct {
	status   int
	message  string
	payload  gin.H
	reported bool // 错误内容已由流处理层写出
}

func newConversionError(status int, err error) *turnError {
	return &turnError{status: status, message: err.Error(), payload: gin.H{"error": gin.H{
		"message": err.Error(),
		"type":    "request_conversion_error",
		"param":   "model",
		"code":    "request_conversion_error",
	}}}
}

func newStreamError(result chatgpt.HandlerResult) *turnError {
	return &turnError{
		status:   http.StatusBadGateway,
		message:  result.Err.Error(),
		reported: result.ErrReported,
		payload: gin.H{"error": gin.H{
			"message": result.Err.Error(),
			"type":    "upstream_error",
			"param":   nil,
			"code":    "upstream_stream_error",
		}},
	}
}

// write 输出错误。响应头已发出时只能追加 SSE 错误事件，不能再写裸 JSON。
func (e *turnError) write(c *gin.Context) {
	if !c.Writer.Written() {
		c.JSON(e.status, e.payload)
		return
	}
	if c.Writer.Status() != http.StatusOK {
		return
	}
	if !e.reported {
		data, _ := json.Marshal(e.payload)
		c.Writer.WriteString("data: " + string(data) + "\n\n")
	}
	c.Writer.WriteString("data: [DONE]\n\n")
	c.Writer.Flush()
}

// exchange 把回合的当前请求发往上游，返回已确认为 200 的响应。
func (h *ChatHandler) exchange(t *turn, request chatgpt_types.ChatGPTRequest) (*http.Response, *websocket.Conn, *chatgpt.TurnStile, *turnError) {
	response, wsConn, turnStile, status, err := conversationClientOrder(t.client, t.account, request, t.stream, t.state, h.accountPool)
	if err != nil {
		return nil, nil, nil, newConversionError(status, err)
	}
	if payload := chatgpt.UpstreamError(response); payload != nil {
		response.Body.Close()
		if wsConn != nil {
			wsConn.Close()
		}
		message := fmt.Sprintf("upstream returned %d", response.StatusCode)
		if detail, ok := payload["error"].(gin.H)["message"].(string); ok && detail != "" {
			message = detail
		}
		return nil, nil, nil, &turnError{status: response.StatusCode, message: message, payload: payload}
	}
	return response, wsConn, turnStile, nil
}

// readSegment 消费一段上游响应，并把会话进度写回 state 与会话表。
func (h *ChatHandler) readSegment(c *gin.Context, t *turn, request chatgpt_types.ChatGPTRequest, response *http.Response, wsConn *websocket.Conn, hooks turnHooks) (chatgpt.HandlerResult, *turnError) {
	defer response.Body.Close()
	result := chatgpt.HandlerDetailedWithOptions(c, response, t.client, t.account, t.requestID, request, t.stream, t.model, chatgpt.HandlerDetailedOptions{
		Websocket:        wsConn,
		ClientState:      t.state,
		ArtifactDelivery: t.artifactDelivery,
		ProxyURL:         t.account.Proxy,
		SuppressOutput:   hooks.suppressOutput,
		OnText:           hooks.onText,
		OnThinking:       hooks.onThinking,
	})
	if result.Err != nil {
		return result, newStreamError(result)
	}
	return result, nil
}

func (h *ChatHandler) noteProgress(t *turn, result chatgpt.HandlerResult) {
	parentMessageID := result.ParentMessageID
	if result.Continue != nil {
		parentMessageID = result.Continue.ParentID
	}
	t.state.NoteTurnResult(result.ConversationID, parentMessageID)
	h.sessions.Register(result.ConversationID, t.state)
}

// runTurn 执行完整回合：请求上游、读取响应，并在被长度截断时自动续写。
func (h *ChatHandler) runTurn(c *gin.Context, t *turn, hooks turnHooks) (turnResult, *turnError) {
	var out turnResult
	var text, thinking strings.Builder
	pinged := false

	for segment := 0; segment < max(h.cfg.MaxContinueCount, 1); segment++ {
		response, wsConn, turnStile, terr := h.exchange(t, t.request)
		if terr != nil {
			return out, terr
		}
		if segment == 0 && hooks.onAccepted != nil {
			hooks.onAccepted()
		}
		result, terr := h.readSegment(c, t, t.request, response, wsConn, hooks)
		if terr != nil {
			return out, terr
		}

		text.WriteString(result.Text)
		thinking.WriteString(result.ThinkingText)
		out.Text, out.Thinking = text.String(), thinking.String()
		out.Sentinel = append(out.Sentinel, result.Sentinel...)
		out.StopSent = out.StopSent || result.StopSent
		if result.ConversationID != "" {
			out.ConversationID = result.ConversationID
			if hooks.sentinelPing && !pinged && turnStile != nil {
				pinged = true
				go h.pingSentinel(t, *t.state, turnStile, result)
			}
		}
		h.noteProgress(t, result)

		if result.Continue == nil {
			break
		}
		t.request.Messages = nil
		t.request.Action = "continue"
		t.request.ConversationID = result.Continue.ConversationID
		t.request.ParentMessageID = result.Continue.ParentID
	}
	return out, nil
}

// pingSentinel 使用 state 的快照，避免与后续续写并发改写同一份状态。
func (h *ChatHandler) pingSentinel(t *turn, state chatgpt.ChatClientState, turnStile *chatgpt.TurnStile, result chatgpt.HandlerResult) {
	err := chatgpt.POSTSentinelPing(t.client, t.account, turnStile, result.ConversationID, result.ParentMessageID, &state)
	if h.cfg.DebugSentinel {
		fmt.Printf("[sentinel-ping] conv=%s lastMsg=%s err=%v\n", result.ConversationID, result.ParentMessageID, err)
	}
}

// newTurn 组装回合。previous 非 nil 时延续 previous_response_id 指向的会话。
func (h *ChatHandler) newTurn(account *accounts.Account, client httpclient.AuroraHttpClient, request chatgpt_types.ChatGPTRequest, previous *chatgpt.ChatClientState, model, artifactDelivery string, stream bool) *turn {
	state := previous
	if state != nil {
		request.ConversationID = state.ConversationID
		request.ParentMessageID = state.ParentMessageID
	} else {
		// 按 conversationID 复用 ChatClientState，保持 DeviceID/SessionID 一致
		if state = h.sessions.Get(request.ConversationID); state == nil {
			state = chatgpt.NewChatClientState()
		}
		state.ConversationID = request.ConversationID
		state.ParentMessageID = request.ParentMessageID
	}
	if model == "" {
		model = "auto"
	}
	return &turn{
		account:          account,
		client:           client,
		state:            state,
		request:          request,
		requestID:        uuid.NewString(),
		model:            model,
		artifactDelivery: artifactDelivery,
		stream:           stream,
	}
}
