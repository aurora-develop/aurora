package chatgpt

import (
	"math"
	"time"

	"github.com/google/uuid"

	chatgpt_types "github.com/ostaddehdari/chatgptclone/typings/chatgpt"
	"github.com/ostaddehdari/chatgptclone/util"
)

type ChatClientState struct {
	DeviceID        string
	SessionID       string
	StartTime       time.Time
	ConversationID  string
	ParentMessageID string
	UserAgent       string
}

func NewChatClientState() *ChatClientState {
	return &ChatClientState{
		DeviceID:        uuid.NewString(),
		SessionID:       uuid.NewString(),
		StartTime:       time.Now(),
		ParentMessageID: "client-created-root",
		UserAgent:       util.FixedUserAgent,
	}
}

func (s *ChatClientState) TimeSinceLoadedSeconds() int {
	if s == nil || s.StartTime.IsZero() {
		return 0
	}
	seconds := math.Round(float64(time.Since(s.StartTime).Milliseconds()) / 1000.0)
	if seconds < 0 {
		return 0
	}
	return int(seconds)
}

func (s *ChatClientState) ApplyToRequest(request *chatgpt_types.ChatGPTRequest) {
	if s == nil || request == nil {
		return
	}
	if request.ParentMessageID == "" || request.ParentMessageID == "client-created-root" {
		request.ParentMessageID = s.ParentMessageID
	}
	if request.ConversationID == "" && s.ConversationID != "" {
		request.ConversationID = s.ConversationID
	}
	// 对齐浏览器: /f/conversation 主请求必须携带 client_prepare_state=success,
	// 告知服务端客户端已完成三态 prepare 流程。缺此字段会被路由到 mini 池。
	// ClientContextualInfo 仍用于 prepare 请求；普通主请求在发送前单独清理。
	request.ClientPrepareState = "success"
	ensureClientContextualInfo(request)
	request.ClientContextualInfo["time_since_loaded"] = s.TimeSinceLoadedSeconds()
}

func (s *ChatClientState) ClientContextualInfo() map[string]interface{} {
	request := chatgpt_types.ChatGPTRequest{}
	ensureClientContextualInfo(&request)
	if s != nil {
		request.ClientContextualInfo["time_since_loaded"] = s.TimeSinceLoadedSeconds()
	} else {
		request.ClientContextualInfo["time_since_loaded"] = 0
	}
	return request.ClientContextualInfo
}

func (s *ChatClientState) NoteTurnResult(conversationID, parentMessageID string) {
	if s == nil {
		return
	}
	if conversationID != "" {
		s.ConversationID = conversationID
	}
	if parentMessageID != "" {
		s.ParentMessageID = parentMessageID
	}
}

func ensureClientContextualInfo(request *chatgpt_types.ChatGPTRequest) {
	if request.ClientContextualInfo == nil {
		request.ClientContextualInfo = map[string]interface{}{}
	}
	if _, ok := request.ClientContextualInfo["is_dark_mode"]; !ok {
		request.ClientContextualInfo["is_dark_mode"] = false
	}
	if _, ok := request.ClientContextualInfo["page_height"]; !ok {
		request.ClientContextualInfo["page_height"] = 1014
	}
	if _, ok := request.ClientContextualInfo["page_width"]; !ok {
		request.ClientContextualInfo["page_width"] = 1055
	}
	if _, ok := request.ClientContextualInfo["pixel_ratio"]; !ok {
		request.ClientContextualInfo["pixel_ratio"] = 1
	}
	if _, ok := request.ClientContextualInfo["screen_height"]; !ok {
		request.ClientContextualInfo["screen_height"] = 1080
	}
	if _, ok := request.ClientContextualInfo["screen_width"]; !ok {
		request.ClientContextualInfo["screen_width"] = 1920
	}
	request.ClientContextualInfo["app_name"] = "chatgpt.com"
}

func requestWithClientState(request chatgpt_types.ChatGPTRequest, state *ChatClientState) chatgpt_types.ChatGPTRequest {
	if state != nil {
		state.ApplyToRequest(&request)
	}
	return request
}
