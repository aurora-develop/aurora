package chatgpt

import (
	"encoding/json"
	"os"
	"time"

	"github.com/google/uuid"

	"aurora/internal/browserfp"
)

type chatgpt_message struct {
	ID         uuid.UUID              `json:"id"`
	Author     chatgpt_author         `json:"author"`
	CreateTime float64                `json:"create_time,omitempty"`
	Content    chatgpt_content        `json:"content"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
}

type chatgpt_content struct {
	ContentType string        `json:"content_type"`
	Parts       []interface{} `json:"parts"`
}

type chatgpt_author struct {
	Role string `json:"role"`
}

type ChatGPTRequest struct {
	Action                           string                 `json:"action"`
	Messages                         []chatgpt_message      `json:"messages"`
	ParentMessageID                  string                 `json:"parent_message_id"`
	ConversationID                   string                 `json:"conversation_id,omitempty"`
	Model                            string                 `json:"model"`
	ClientPrepareState               string                 `json:"client_prepare_state,omitempty"`
	TimezoneOffsetMin                int                    `json:"timezone_offset_min"`
	Timezone                         string                 `json:"timezone"`
	ConversationMode                 map[string]string      `json:"conversation_mode"`
	EnableMessageFollowups           bool                   `json:"enable_message_followups,omitempty"`
	SystemHints                      []string               `json:"system_hints"`
	SupportsBuffering                bool                   `json:"supports_buffering,omitempty"`
	SupportedEncodings               []string               `json:"supported_encodings,omitempty"`
	ClientContextualInfo             map[string]interface{} `json:"client_contextual_info,omitempty"`
	Suggestions                      []interface{}          `json:"suggestions,omitempty"`
	HistoryAndTrainingDisabled       bool                   `json:"history_and_training_disabled,omitempty"`
	ParagenCotSummaryDisplayOverride string                 `json:"paragen_cot_summary_display_override"`
	ForceParallelSwitch              string                 `json:"force_parallel_switch"`
	ThinkingEffort                   string                 `json:"thinking_effort"`
	ForceRateLimit                   bool                   `json:"force_rate_limit,omitempty"`
	ResetRateLimits                  bool                   `json:"reset_rate_limits,omitempty"`
	ForceUseSse                      bool                   `json:"force_use_sse,omitempty"`
}

func NewChatGPTRequest() ChatGPTRequest {
	disable_history := os.Getenv("ENABLE_HISTORY") != "true"
	return ChatGPTRequest{
		Action:                     "next",
		ParentMessageID:            "client-created-root",
		Model:                      "auto",
		HistoryAndTrainingDisabled: disable_history,
		TimezoneOffsetMin:          420,
		Timezone:                   "America/Los_Angeles",
		ConversationMode:           map[string]string{"kind": "primary_assistant"},
		SystemHints:                []string{},
		// 不在普通 /f/conversation 请求中声明 followups/buffering/encoding 能力。
		// 这些字段会改变上游的流式交付路径，曾导致 completion 响应提前结束。
		// /f/conversation/prepare 的协议字段由 prepare 请求单独构造。
		ParagenCotSummaryDisplayOverride: "allow",
		ForceParallelSwitch:              "auto",
		ThinkingEffort:                   "standard",
	}
}

func (c *ChatGPTRequest) AddMessage(role string, content string) {
	metadata := defaultMessageMetadata()
	if role == "user" {
		metadata = mergeMessageMetadata(messageSystemHintsMetadata(c.SystemHints))
	}
	c.Messages = append(c.Messages, chatgpt_message{
		ID:         uuid.New(),
		Author:     chatgpt_author{Role: role},
		CreateTime: messageCreateTime(),
		Content:    chatgpt_content{ContentType: "text", Parts: []interface{}{content}},
		Metadata:   metadata,
	})
}

func (c *ChatGPTRequest) AddMultimodalMessage(role string, parts []interface{}, metadata map[string]interface{}) {
	contentType := "text"
	if len(parts) > 1 || (len(parts) == 1 && !isStringPart(parts[0])) {
		contentType = "multimodal_text"
	}
	c.Messages = append(c.Messages, chatgpt_message{
		ID:         uuid.New(),
		Author:     chatgpt_author{Role: role},
		CreateTime: messageCreateTime(),
		Content:    chatgpt_content{ContentType: contentType, Parts: parts},
		Metadata:   mergeMessageMetadata(metadata),
	})
}

func (c *ChatGPTRequest) AddAssistantMessage(input string) {
	var msg = chatgpt_message{
		ID:         uuid.New(),
		Author:     chatgpt_author{Role: "assistant"},
		CreateTime: messageCreateTime(),
		Content:    chatgpt_content{ContentType: "text", Parts: []interface{}{input}},
		Metadata:   defaultMessageMetadata(),
	}
	c.Messages = append(c.Messages, msg)
}

// AddToolMessage 把客户端执行工具的结果回传给上游。
// 上游 ChatGPT Web 接口不支持 role="tool" 的明文工具结果消息(会整体忽略导致空回复),
// 因此降级为 role="user" 的纯文本,并用前缀标明来源,便于模型把结果与之前的 tool_call 对应。
// toolName 形如 "bash";result 是工具返回的字符串(可能含换行)。
func (c *ChatGPTRequest) AddToolMessage(toolName, result string) {
	if toolName == "" {
		toolName = "tool"
	}
	text := "[tool result of " + toolName + "]:\n" + result
	c.AddMessage("user", text)
}

func isStringPart(part interface{}) bool {
	_, ok := part.(string)
	return ok
}

func messageCreateTime() float64 {
	return float64(time.Now().UnixMilli()) / 1000.0
}

func messageSystemHintsMetadata(systemHints []string) map[string]interface{} {
	if len(systemHints) == 0 {
		return nil
	}
	return map[string]interface{}{"system_hints": append([]string(nil), systemHints...)}
}

func defaultMessageMetadata() map[string]interface{} {
	// 2026-12 版本的 /f/conversation 消息 metadata 只剩
	// automation_creation_attribution(用户消息),其余旧字段已从线上移除。
	return map[string]interface{}{}
}

// WireMessage 是 /f/conversation 请求里 messages[] 的线上结构。
type WireMessage struct {
	Author     WireAuthor             `json:"author"`
	Channel    any                    `json:"channel"`
	Content    chatgpt_content        `json:"content"`
	CreateTime float64                `json:"create_time"`
	EndTurn    any                    `json:"end_turn"`
	ID         string                 `json:"id"`
	Metadata   map[string]interface{} `json:"metadata"`
	Recipient  string                 `json:"recipient"`
	Status     string                 `json:"status"`
	UpdateTime any                    `json:"update_time"`
	Weight     float64                `json:"weight"`
}

// WireAuthor 是 messages[].author 的线上结构。
type WireAuthor struct {
	Metadata map[string]interface{} `json:"metadata"`
	Name     any                    `json:"name"`
	Role     string                 `json:"role"`
}

// WireBody 是 POST /backend-api/f/conversation 的完整请求体。
type WireBody struct {
	TurnAttribution            map[string]string      `json:"turn_attribution"`
	Action                     string                 `json:"action"`
	Model                      string                 `json:"model"`
	ParentMessageID            string                 `json:"parent_message_id"`
	Timezone                   string                 `json:"timezone"`
	TimezoneOffsetMin          int                    `json:"timezone_offset_min"`
	IsDoNotRemember            bool                   `json:"is_do_not_remember"`
	ClientContextualInfo       map[string]interface{} `json:"client_contextual_info"`
	Messages                   []WireMessage          `json:"messages"`
	SupportedEncodings         []string               `json:"supported_encodings"`
	BrowserContext             map[string]string      `json:"browser_context"`
	GenuiStateSnapshots        []any                  `json:"genui_state_snapshots"`
	ClientPrepareState         string                 `json:"client_prepare_state"`
	SupportsBazaarBottomStaging bool                  `json:"supports_bazaar_bottom_staging"`
	SupportsBazaarAdFollowUps  bool                   `json:"supports_bazaar_ad_follow_ups"`
	ConversationID             string                 `json:"conversation_id,omitempty"`
	SystemHints                []string               `json:"system_hints,omitempty"`
}

// MarshalWire 把内部 ChatGPTRequest 转成线上请求体。
// browserInstanceID 是 browser_context.instance_id (浏览器 sessionStorage 那一个 uuid)。
func (c ChatGPTRequest) MarshalWire(browserInstanceID string) ([]byte, error) {
	body := WireBody{
		TurnAttribution: map[string]string{"turn_trigger": "composer"},
		Action:          c.Action,
		Model:           c.Model,
		ParentMessageID: c.ParentMessageID,
		Timezone:        c.Timezone,
		TimezoneOffsetMin: c.TimezoneOffsetMin,
		IsDoNotRemember: c.HistoryAndTrainingDisabled,
		Messages:        make([]WireMessage, 0, len(c.Messages)),
		SupportedEncodings: []string{"v1"},
		BrowserContext:  map[string]string{"instance_id": browserInstanceID},
		GenuiStateSnapshots: []any{},
		ClientPrepareState:  c.ClientPrepareState,
		SupportsBazaarBottomStaging: true,
		SupportsBazaarAdFollowUps:   true,
		ConversationID:              c.ConversationID,
	}
	if body.Action == "" {
		body.Action = "next"
	}
	if body.Model == "" {
		body.Model = "auto"
	}
	if body.ParentMessageID == "" {
		body.ParentMessageID = "client-created-root"
	}
	if body.ClientPrepareState == "" {
		body.ClientPrepareState = "sent"
	}
	// 时区永远跟随浏览器指纹 (抓包: zh-CN → Asia/Shanghai / -480)。
	if fp := browserfp.Get(); fp != nil {
		if fp.Timezone != "" {
			body.Timezone = fp.Timezone
		}
		body.TimezoneOffsetMin = fp.TimezoneOffset
	}
	// system_hints 只在实际需要时下发 (reason / picture_v2);抓包的普通对话里没有该字段。
	if len(c.SystemHints) > 0 {
		body.SystemHints = append([]string(nil), c.SystemHints...)
	}
	body.ClientContextualInfo = ConversationContextualInfo(c.ClientContextualInfo, true)
	for _, msg := range c.Messages {
		metadata := msg.Metadata
		if metadata == nil {
			metadata = map[string]interface{}{}
		}
		if msg.Author.Role == "user" {
			if _, ok := metadata["automation_creation_attribution"]; !ok {
				metadata["automation_creation_attribution"] = map[string]string{
					"origin":  "conversation",
					"flow_id": msg.ID.String(),
				}
			}
		}
		body.Messages = append(body.Messages, WireMessage{
			Author:     WireAuthor{Metadata: map[string]interface{}{}, Name: nil, Role: msg.Author.Role},
			Channel:    nil,
			Content:    msg.Content,
			CreateTime: msg.CreateTime,
			EndTurn:    nil,
			ID:         msg.ID.String(),
			Metadata:   metadata,
			Recipient:  "all",
			Status:     "finished_successfully",
			UpdateTime: nil,
			Weight:     1,
		})
	}
	return json.Marshal(body)
}

// ConversationContextualInfo 构造抓包里的 client_contextual_info。
// forConversation=true 时 supported_beacon_actions 追加 open_dot_with_draft。
func ConversationContextualInfo(base map[string]interface{}, forConversation bool) map[string]interface{} {
	info := map[string]interface{}{
		"supports_precise_location_deferral": true,
		"app_name":                           "chatgpt.com",
		"app_surface":                        "codex_browser",
		"has_web_push_capabilities":          true,
		"web_push_notification_permission":   "default",
	}
	beacons := []string{"open_plan_pricing"}
	if forConversation {
		beacons = append(beacons, "open_dot_with_draft")
	}
	info["supported_beacon_actions"] = beacons
	for k, v := range base {
		info[k] = v
	}
	return info
}

func mergeMessageMetadata(metadata map[string]interface{}) map[string]interface{} {
	merged := defaultMessageMetadata()
	for key, value := range metadata {
		merged[key] = value
	}
	return merged
}
