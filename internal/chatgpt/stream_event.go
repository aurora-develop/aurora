package chatgpt

import (
	"encoding/json"

	"aurora/internal/sseparser"
	chatgpt_types "aurora/typings/chatgpt"
	official_types "aurora/typings/official"
)

// conversationStreamEvent 是一个上游帧归一化后的结果：
// 要么是 OpenAI 形态的 chunk，要么是 ChatGPT 形态的累计 response。
type conversationStreamEvent struct {
	response       chatgpt_types.ChatGPTResponse
	chunk          *official_types.ChatCompletionChunk
	text           string
	role           string
	conversationID string
	messageID      string
	channel        string
	finishReason   string
	isStop         bool
}

// parseConversationEvent 解析单个载荷文本。流水线内部使用 parseConversationFrame 以复用解码结果。
func parseConversationEvent(line string, state *sseparser.PatchState, model string) (conversationStreamEvent, bool) {
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return conversationStreamEvent{}, false
	}
	return parseConversationFrame(sseparser.Frame{Payload: line, Raw: raw}, state, model)
}

func parseConversationFrame(frame sseparser.Frame, state *sseparser.PatchState, model string) (conversationStreamEvent, bool) {
	raw := frame.Raw
	if raw == nil {
		return conversationStreamEvent{}, false
	}

	if chunk, ok := sseparser.ChunkFromRaw(raw, model); ok {
		event := conversationStreamEvent{
			chunk:          &chunk,
			text:           sseparser.ChunkContent(chunk),
			role:           sseparser.ChunkRole(chunk),
			conversationID: chunk.ConversationID,
			channel:        sseparser.ChannelFromValue(raw),
			finishReason:   sseparser.ChunkFinishReason(chunk),
		}
		event.isStop = event.finishReason != ""
		return event, true
	}

	// 完整响应帧。只有携带 message / error 的对象才值得做第二次结构化解码。
	if sseparser.HasAnyKey(raw, "message", "error") {
		var direct chatgpt_types.ChatGPTResponse
		if err := json.Unmarshal([]byte(frame.Payload), &direct); err == nil && sseparser.IsUsableConversationResponse(direct) {
			state.Channel = firstNonEmpty(sseparser.ChannelFromValue(raw), state.Channel)
			return conversationStreamEvent{response: direct, messageID: direct.Message.ID, channel: state.Channel}, true
		}
	}

	if applyConversationPatch(raw, state) {
		return conversationStreamEvent{response: state.Response, messageID: state.Response.Message.ID, channel: state.Channel}, true
	}
	return conversationStreamEvent{}, false
}

// applyConversationPatch 把增量编码帧应用到 state，返回是否产生了变化。
func applyConversationPatch(raw map[string]interface{}, state *sseparser.PatchState) bool {
	value := raw["v"]
	patchPath, hasPath := raw["p"].(string)

	// {"v":{...}}: 整条消息信封
	if response, ok := sseparser.ResponseFromValue(value); ok {
		if state.Response.Message.ID != "" && response.Message.ID != "" && response.Message.ID != state.Response.Message.ID {
			sseparser.ResetMessage(state)
		}
		state.Response = response
		if channel := sseparser.ChannelFromValue(value); channel != "" {
			state.Channel = channel
		}
		return true
	}

	if raw["p"] == nil {
		switch v := value.(type) {
		case string: // {"v":"text"}: 省略路径的正文追加
			state.AppendText(v)
			return true
		case []interface{}: // {"v":[...]} 或 {"o":"patch","v":[...]}: 裸补丁数组
			sseparser.EnsurePatchDefaults(state)
			return applyPatchBatch(state, v)
		}
		return false
	}
	if !hasPath {
		return false
	}

	operation, _ := raw["o"].(string)
	if patchPath == "" && operation == "patch" {
		if batch, ok := value.([]interface{}); ok && applyPatchBatch(state, batch) {
			return true
		}
	}
	return sseparser.ApplyPatch(state, patchPath, operation, value)
}

func applyPatchBatch(state *sseparser.PatchState, batch []interface{}) bool {
	applied := false
	for _, item := range batch {
		op, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		subPath, _ := op["p"].(string)
		subOp, _ := op["o"].(string)
		if sseparser.ApplyPatch(state, subPath, subOp, op["v"]) {
			applied = true
		}
	}
	return applied
}
