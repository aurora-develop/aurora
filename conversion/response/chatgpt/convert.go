package chatgpt

import (
	"strings"

	"aurora/typings"
	chatgpt_types "aurora/typings/chatgpt"
	official_types "aurora/typings/official"
)

// sourceMarker 单独到达时表示引用标记的开头，需等后续帧补全。
const sourceMarker = "【"

// NextChunk 计算累计响应相对 previousText 的增量，并生成对应的流式 chunk。
// ok 为 false 时没有可发送的内容，pending 表示收到了孤立的引用标记开头。
func NextChunk(response *chatgpt_types.ChatGPTResponse, previousText *typings.StringStruct, role bool, model string) (chunk official_types.ChatCompletionChunk, pending bool, ok bool) {
	currentText := firstTextPart(response.Message.Content.Parts)
	// 仅当 previous 是 current 的前缀时才发尾部增量；否则说明内容被上游重写
	// (非累积帧)，整段重发。不能用 strings.Contains/Replace 找中段匹配后裁剪 ——
	// 那会把首次出现处之前的正文吞掉。宁可整段重发，不能丢内容。
	deltaText := currentText
	if strings.HasPrefix(currentText, previousText.Text) {
		deltaText = currentText[len(previousText.Text):]
	}
	if !role && (deltaText == "" || deltaText == sourceMarker) {
		return chunk, deltaText == sourceMarker, false
	}
	chunk = official_types.NewChatCompletionChunk(deltaText, model)
	if role {
		chunk.Choices[0].Delta.Role = response.Message.Author.Role
	}
	previousText.Text = currentText
	return chunk, false, true
}

// ConvertToString 是 NextChunk 的 SSE 文本形式。
func ConvertToString(chatgpt_response *chatgpt_types.ChatGPTResponse, previous_text *typings.StringStruct, role bool, model string) string {
	chunk, pending, ok := NextChunk(chatgpt_response, previous_text, role, model)
	switch {
	case ok:
		return "data: " + chunk.String() + "\n\n"
	case pending:
		return sourceMarker
	default:
		return ""
	}
}

func firstTextPart(parts []interface{}) string {
	if len(parts) == 0 {
		return ""
	}
	text, _ := parts[0].(string)
	return text
}
