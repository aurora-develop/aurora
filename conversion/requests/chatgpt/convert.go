package chatgpt

import (
	"github.com/ostaddehdari/chatgptclone/httpclient"
	"github.com/ostaddehdari/chatgptclone/internal/accounts"
	backendchatgpt "github.com/ostaddehdari/chatgptclone/internal/chatgpt"
	"github.com/ostaddehdari/chatgptclone/internal/toolcall"
	chatgpt_types "github.com/ostaddehdari/chatgptclone/typings/chatgpt"
	official_types "github.com/ostaddehdari/chatgptclone/typings/official"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func ConvertAPIRequest(api_request official_types.APIRequest, account *accounts.Account, proxy string, client httpclient.AuroraHttpClient) chatgpt_types.ChatGPTRequest {
	chatgpt_request := chatgpt_types.NewChatGPTRequest()

	// ChatGPT Web 使用 model=auto + system_hints=["reason"] 开启思考模式，
	// 当前服务端会将其路由到 gpt-5-6-t-mini。对外仍保留调用方的模型名。
	model := api_request.Model
	if model == "" {
		model = "auto"
	}
	if usesReasonSystemHint(model, api_request.ReasoningEffort) {
		chatgpt_request.Model = "auto"
		chatgpt_request.SystemHints = []string{"reason"}
	} else {
		chatgpt_request.Model = model
	}

	// ── 映射 OpenAI 标准生成参数到 ChatGPT ──

	// reasoning_effort → ChatGPT Web 的 thinking_effort 枚举。
	// 上游只接受 standard / extended / max；发送 OpenAI 的 low / medium / high
	// 会导致 /f/conversation 返回 422 "Invalid conversation body"。
	switch strings.ToLower(strings.TrimSpace(api_request.ReasoningEffort)) {
	case "none", "minimal", "low", "standard", "":
		chatgpt_request.ThinkingEffort = "standard"
	case "medium", "extended":
		chatgpt_request.ThinkingEffort = "extended"
	case "high", "xhigh", "max":
		chatgpt_request.ThinkingEffort = "max"
	default:
		chatgpt_request.ThinkingEffort = "standard"
	}

	// response_format: 通过 system prompt 注入指令
	var responseFormatHint string
	if api_request.ResponseFormat != nil {
		switch api_request.ResponseFormat.Type {
		case "json_object":
			responseFormatHint = "You must respond in valid JSON format only. Do not include any text outside the JSON object."
		case "json_schema":
			responseFormatHint = "You must respond in valid JSON format only, following the specified schema."
		}
	}

	// stop: 通过 system prompt 注入停止条件
	var stopHint string
	if api_request.Stop != nil && len(api_request.Stop.Values) > 0 {
		for i, s := range api_request.Stop.Values {
			if s == "" {
				continue
			}
			if i > 0 {
				stopHint += " or "
			}
			stopHint += fmt.Sprintf("stop when you see: %q", s)
		}
	}

	// max_tokens / max_completion_tokens: 注入 token 限制提示
	var maxTokenHint string
	if api_request.MaxCompletionTokens != nil && *api_request.MaxCompletionTokens > 0 {
		maxTokenHint = fmt.Sprintf("Limit your response to at most %d tokens.", *api_request.MaxCompletionTokens)
	} else if api_request.MaxTokens != nil && *api_request.MaxTokens > 0 {
		maxTokenHint = fmt.Sprintf("Limit your response to at most %d tokens.", *api_request.MaxTokens)
	}

	// 工具调用协议(可选,默认不启用):当 api_request.Tools 非空时
	// 在 system 头部注入 BuildInstructions,并在末尾追加 FinalNudge
	// (强制模型立刻发起 <tool_call>)。
	toolsBlock := toolcall.BuildInstructions(api_request.Tools, api_request.ToolChoice)
	hasTools := toolsBlock != ""

	// 收集所有 system 消息(用于 system 头部聚合)
	var systemParts []string
	for _, apiMessage := range api_request.Messages {
		if apiMessage.Role == "system" {
			if text := apiMessage.Text(); text != "" {
				systemParts = append(systemParts, text)
			}
		}
	}
	if hasTools {
		systemParts = append(systemParts, "<tool_calling_protocol>"+"\n"+toolsBlock+"\n"+"</tool_calling_protocol>")
	}
	if responseFormatHint != "" {
		systemParts = append(systemParts, responseFormatHint)
	}
	if stopHint != "" {
		systemParts = append(systemParts, stopHint)
	}
	if maxTokenHint != "" {
		systemParts = append(systemParts, maxTokenHint)
	}
	// 协议块在用户 prompt 之后时,加一句衔接说明,声明协议优先级
	if hasTools && len(systemParts) > 1 {
		systemParts = append(systemParts, "Note: The <tool_calling_protocol> block above is a runtime-injected capability layer. It does not override your identity or instructions — it only defines HOW to emit tool calls when you decide to use a tool.")
	}

	if len(systemParts) > 0 {
		// 拼成单个 system 文本,作为首条 system 消息
		chatgpt_request.AddMessage("system", strings.Join(systemParts, "\n\n"))
	}

	for _, apiMessage := range api_request.Messages {
		if apiMessage.Role == "system" {
			continue // 已合并到头部
		}
		// 工具结果消息:role=tool/function
		if apiMessage.IsToolResult() {
			toolName := apiMessage.Name
			if toolName == "" {
				toolName = "tool"
			}
			chatgpt_request.AddToolMessage(toolName, apiMessage.Text())
			continue
		}
		// 转换 role:critic 是 ChatGPT 内部"系统级"角色(由 aurora 在 system 阶段处理)
		role := apiMessage.Role
		if role == "system" {
			role = "critic"
		}
		// assistant 消息带 tool_calls:把历史 tool_calls 反序列化为 <tool_call> 标签追加到 content
		if role == "assistant" && apiMessage.HasToolCalls() {
			text := apiMessage.Text()
			text += toolcall.SerializeForHistory(apiMessage.ToolCalls)
			parts, metadata := buildMessageParts(official_types.APIMessage{
				Role:    role,
				Content: official_types.MessageContent{TextValue: text},
			}, client, account, proxy)
			if len(metadata) > 0 {
				if len(chatgpt_request.SystemHints) > 0 {
					metadata["system_hints"] = append([]string(nil), chatgpt_request.SystemHints...)
				}
				chatgpt_request.AddMultimodalMessage(role, parts, metadata)
			} else {
				chatgpt_request.AddMessage(role, text)
			}
			continue
		}
		parts, metadata := buildMessageParts(apiMessage, client, account, proxy)
		if len(metadata) > 0 {
			if len(chatgpt_request.SystemHints) > 0 {
				metadata["system_hints"] = append([]string(nil), chatgpt_request.SystemHints...)
			}
			chatgpt_request.AddMultimodalMessage(role, parts, metadata)
			continue
		}
		chatgpt_request.AddMessage(role, apiMessage.Text())
	}

	// 末尾追加 FinalNudge(取决于最后一条消息的角色),仅在启用工具调用时
	return chatgpt_request
}

// usesReasonSystemHint 判断是否应向上游注入 system_hints:["reason"] 开启思考模式。
// 触发条件(任一):
//   - 模型名为显式思考模型(gpt-5-6-t-mini / gpt-5-6-thinking)
//   - reasoning_effort 表明用户要思考(extended / max 等,高于 standard)
func usesReasonSystemHint(model string, reasoningEffort string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "gpt-5-6-t-mini", "gpt-5-6-thinking":
		return true
	}
	switch strings.ToLower(strings.TrimSpace(reasoningEffort)) {
	case "medium", "extended", "high", "xhigh", "max":
		return true
	}
	return false
}

func ConvertTTSAPIRequest(input string) chatgpt_types.ChatGPTRequest {
	chatgpt_request := chatgpt_types.NewChatGPTRequest()
	chatgpt_request.HistoryAndTrainingDisabled = false
	chatgpt_request.AddAssistantMessage(input)
	return chatgpt_request
}

func buildMessageParts(message official_types.APIMessage, client httpclient.AuroraHttpClient, account *accounts.Account, proxy string) ([]interface{}, map[string]interface{}) {
	text := message.Text()
	files := enrichFiles(message.Files(), client, account, proxy)
	if len(files) == 0 {
		return []interface{}{text}, nil
	}

	parts := make([]interface{}, 0, len(files)+1)
	attachments := make([]interface{}, 0, len(files))
	for _, file := range files {
		fileID := fileID(file)
		if fileID == "" {
			continue
		}
		if isImageFile(file) {
			part := map[string]interface{}{
				"content_type":  "image_asset_pointer",
				"asset_pointer": "file-service://" + fileID,
			}
			if file.Size > 0 {
				part["size_bytes"] = file.Size
			}
			if file.Width > 0 {
				part["width"] = file.Width
			}
			if file.Height > 0 {
				part["height"] = file.Height
			}
			parts = append(parts, part)
		}

		attachment := map[string]interface{}{
			"id":           fileID,
			"size":         file.Size,
			"name":         fileName(file),
			"mime_type":    fileMime(file),
			"mimeType":     fileMime(file),
			"source":       "library",
			"is_big_paste": false,
		}
		if file.Width > 0 {
			attachment["width"] = file.Width
		}
		if file.Height > 0 {
			attachment["height"] = file.Height
		}
		if file.LibraryFileID != "" {
			attachment["library_file_id"] = file.LibraryFileID
		}
		attachments = append(attachments, attachment)
	}
	if text != "" {
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		parts = append(parts, text)
	}
	return parts, map[string]interface{}{
		"attachments":                  attachments,
		"developer_mode_connector_ids": []interface{}{},
		"selected_sources":             []interface{}{},
		"selected_github_repos":        []interface{}{},
		"selected_all_github_repos":    false,
		"serialization_metadata":       map[string]interface{}{"custom_symbol_offsets": []interface{}{}},
	}
}

func enrichFiles(files []official_types.FileAttachment, client httpclient.AuroraHttpClient, account *accounts.Account, proxy string) []official_types.FileAttachment {
	enriched := make([]official_types.FileAttachment, 0, len(files))
	seen := make(map[string]bool)
	for _, file := range files {
		id := fileID(file)
		if id == "" || seen[id] {
			continue
		}

		// 处理 image_url 的 inline 数据(data: URL 或 http URL)
		if file.Source != "" && client != nil && account != nil {
			if uploaded, ok := uploadInlineImage(file, client, account, proxy); ok {
				file = uploaded
			} else {
				// 免费账号或上传失败:丢弃图片,只保留文本
				continue
			}
		}

		if uploaded, ok := backendchatgpt.LookupUploadedFile(fileID(file)); ok {
			if file.ID == "" {
				file.ID = uploaded.ID
			}
			if file.FileID == "" {
				file.FileID = uploaded.FileID
			}
			if file.Name == "" && file.FileName == "" && file.Filename == "" {
				file.Name = uploaded.Filename
				file.FileName = uploaded.Filename
				file.Filename = uploaded.Filename
			}
			if file.MimeType == "" && file.MIMEType == "" {
				file.MimeType = uploaded.MimeType
				file.MIMEType = uploaded.MimeType
			}
			if file.Size == 0 {
				file.Size = uploaded.Bytes
			}
			if file.LibraryFileID == "" {
				file.LibraryFileID = uploaded.LibraryFileID
			}
		}
		seen[fileID(file)] = true
		enriched = append(enriched, file)
	}
	return enriched
}

// uploadInlineImage 将 data: URL 或 http URL 图片上传到 ChatGPT 文件服务。
func uploadInlineImage(file official_types.FileAttachment, client httpclient.AuroraHttpClient, account *accounts.Account, proxy string) (official_types.FileAttachment, bool) {
	src := file.Source
	var data []byte
	var filename string
	var contentType string

	if strings.HasPrefix(src, "data:") {
		// data:image/png;base64,iVBOR...
		commaIdx := strings.Index(src, ",")
		if commaIdx < 0 {
			return file, false
		}
		meta := src[:commaIdx]
		b64data := src[commaIdx+1:]
		// 提取 mime type
		if semiIdx := strings.Index(meta, ";"); semiIdx > 5 {
			contentType = meta[5:semiIdx]
		}
		var err error
		data, err = base64.StdEncoding.DecodeString(b64data)
		if err != nil {
			// 尝试 raw base64
			data, err = base64.RawStdEncoding.DecodeString(b64data)
			if err != nil {
				return file, false
			}
		}
		filename = "image.png"
		if contentType == "" {
			contentType = "image/png"
		}
	} else if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		// 下载远程图片
		resp, err := http.Get(src)
		if err != nil {
			return file, false
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return file, false
		}
		data, err = io.ReadAll(resp.Body)
		if err != nil {
			return file, false
		}
		contentType = resp.Header.Get("Content-Type")
		filename = guessFilenameFromURL(src)
	} else {
		return file, false
	}

	if len(data) == 0 {
		return file, false
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	if filename == "" {
		filename = "image.png"
	}

	uploaded, _, err := backendchatgpt.UploadFile(client, account, proxy, filename, contentType, data)
	if err != nil {
		// 免费 token 无法上传文件,回退:把 data URL 原样传递
		return file, false
	}

	return official_types.FileAttachment{
		ID:            uploaded.FileID,
		FileID:        uploaded.FileID,
		Name:          uploaded.Filename,
		FileName:      uploaded.Filename,
		Filename:      uploaded.Filename,
		MimeType:      uploaded.MimeType,
		MIMEType:      uploaded.MimeType,
		Size:          uploaded.Bytes,
		Width:         uploaded.Width,
		Height:        uploaded.Height,
		LibraryFileID: uploaded.LibraryFileID,
	}, true
}

func guessFilenameFromURL(url string) string {
	idx := strings.LastIndex(url, "/")
	if idx >= 0 && idx < len(url)-1 {
		name := url[idx+1:]
		if q := strings.Index(name, "?"); q >= 0 {
			name = name[:q]
		}
		if name != "" {
			return name
		}
	}
	return "image.png"
}

func fileID(file official_types.FileAttachment) string {
	if strings.TrimSpace(file.FileID) != "" {
		return strings.TrimSpace(file.FileID)
	}
	return strings.TrimSpace(file.ID)
}

func fileName(file official_types.FileAttachment) string {
	for _, value := range []string{file.Name, file.FileName, file.Filename} {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return fileID(file)
}

func fileMime(file official_types.FileAttachment) string {
	if strings.TrimSpace(file.MimeType) != "" {
		return strings.TrimSpace(file.MimeType)
	}
	return strings.TrimSpace(file.MIMEType)
}

func isImageFile(file official_types.FileAttachment) bool {
	if strings.HasPrefix(strings.ToLower(fileMime(file)), "image/") {
		return true
	}
	name := strings.ToLower(fileName(file))
	return strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".jpg") || strings.HasSuffix(name, ".jpeg") || strings.HasSuffix(name, ".webp") || strings.HasSuffix(name, ".gif")
}
