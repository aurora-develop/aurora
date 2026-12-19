package chatgpt

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/bogdanfinn/websocket"
	"github.com/gin-gonic/gin"

	responseconverter "aurora/conversion/response/chatgpt"
	"aurora/httpclient"
	"aurora/internal/accounts"
	"aurora/internal/sseparser"
	"aurora/typings"
	chatgpt_types "aurora/typings/chatgpt"
	official_types "aurora/typings/official"
)

var debugSSE = sync.OnceValue(func() bool { return os.Getenv("DEBUG_SSE") != "" })

// turnReader 消费一轮上游 SSE 流。每个帧依次经过：
//
//	解码(一次) → 产物识别 → handoff 控制帧 → 归一化 → chunk / response 处理
//
// 它只负责单轮；continue 续写与会话登记由上层编排。
type turnReader struct {
	c       *gin.Context
	client  httpclient.AuroraHttpClient
	account *accounts.Account
	model   string
	stream  bool // 调用方请求了流式
	emit    bool // 需要写出 chat.completion.chunk
	options HandlerDetailedOptions

	wsConn           *websocket.Conn
	readingWebsocket bool
	handoffTopicID   string
	currentEvent     string

	patch    sseparser.PatchState
	cites    sseparser.CiteStreamPipeline
	artifact *artifactAccumulator

	conversationID     string
	assistantMessageID string
	activeChannel      string
	finishReason       string
	maxTokens          bool
	isEnd              bool
	needRole           bool // 尚未发出 role
	waitSource         bool // 收到孤立引用标记，等待补全
	usedChunkEvents    bool

	previous     typings.StringStruct // 已消费的累计正文（引用标记替换前）
	previousText sseparser.TextBuffer
	visibleText  strings.Builder // chunk 事件路径的可见正文
	thinking     string
	thinkingText sseparser.TextBuffer
	images       []string
	sentinel     []map[string]interface{}
	lastResponse chatgpt_types.ChatGPTResponse

	attributions map[string]string // 本轮已查询过的引用来源，含失败结果
}

func newTurnReader(c *gin.Context, client httpclient.AuroraHttpClient, account *accounts.Account, model string, stream bool, options HandlerDetailedOptions) *turnReader {
	r := &turnReader{
		c:        c,
		client:   client,
		account:  account,
		model:    model,
		stream:   stream,
		emit:     stream && !options.SuppressOutput,
		options:  options,
		artifact: newArtifactAccumulator(),
		needRole: true,
	}
	if r.emit {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
	} else if !stream {
		c.Header("Content-Type", "application/json")
	}
	return r
}

// run 读取整条流。返回时 result 一定已完成收尾。
func (r *turnReader) run(body io.Reader) HandlerResult {
	reader := bufio.NewReader(body)
	for {
		if err := r.clientGone(); err != nil {
			return HandlerResult{Err: err}
		}
		text, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return HandlerResult{Err: fmt.Errorf("read upstream stream: %w", readErr)}
		}

		line := sseparser.ParseLine(text)
		if line.HasEvent {
			r.currentEvent = line.Event
		}
		for _, frame := range line.Frames {
			if frame.Done {
				if next := r.handoff(); next != nil {
					defer next.Close()
					reader, readErr = bufio.NewReader(next), nil
					break // 丢弃本行剩余载荷，改从 WebSocket 继续
				}
				return r.finish(false)
			}
			result := r.handleFrame(frame)
			r.currentEvent = ""
			if result != nil {
				return *result
			}
		}
		if readErr == io.EOF {
			return r.finish(false)
		}
	}
}

// clientGone 在下游断开后尽早停止读取上游。
func (r *turnReader) clientGone() error {
	if r.c.Request == nil {
		return nil
	}
	return r.c.Request.Context().Err()
}

// handoff 在 HTTP 流结束但正文将由 WebSocket 续传时返回新的数据源。
func (r *turnReader) handoff() io.ReadCloser {
	if !shouldUseWebsocketHandoff(r.readingWebsocket, r.handoffTopicID, r.wsConn, r.previous.Text, r.images) {
		return nil
	}
	reader, err := chatWebsocketStreamReader(r.wsConn, r.handoffTopicID)
	if err != nil {
		return nil
	}
	r.readingWebsocket = true
	r.currentEvent = ""
	return reader
}

// handleFrame 处理单个载荷；返回非 nil 表示本轮结束。
func (r *turnReader) handleFrame(frame sseparser.Frame) *HandlerResult {
	r.observeArtifacts(frame.Raw)
	if topicID, control := sseparser.HandoffTopic(frame.Raw, r.currentEvent); control {
		if topicID != "" {
			r.handoffTopicID = topicID
		}
		return nil
	}
	event, ok := parseConversationFrame(frame, &r.patch, r.model)
	if debugSSE() {
		logStreamEvent(frame.Payload, event, ok)
	}
	if !ok {
		return nil
	}
	if event.chunk != nil {
		return r.handleChunk(event)
	}
	return r.handleResponse(event)
}

// ── OpenAI chunk 形态 ──

func (r *turnReader) handleChunk(event conversationStreamEvent) *HandlerResult {
	r.usedChunkEvents = true
	if event.conversationID != "" {
		r.conversationID = event.conversationID
	}
	if event.chunk.Sentinel != nil {
		r.sentinel = append(r.sentinel, event.chunk.Sentinel)
	}
	delta := r.cites.Feed(r.patch.CiteAlts, sseparser.NormalizeContentDelta(r.previous.Text, event.text))
	if event.channel != "" {
		r.activeChannel = event.channel
	}
	if event.finishReason != "" {
		r.finishReason = event.finishReason
		r.maxTokens = r.maxTokens || event.finishReason == "length"
		r.isEnd = true
	}

	if r.activeChannel == "analysis" {
		r.emitThinking(event.text)
		if !event.isStop {
			return nil
		}
		r.writeStop()
		return r.stopChunkTurn()
	}

	if r.emit {
		r.writeUpstreamChunk(event, delta)
	}
	if delta != "" {
		r.previous.Text = r.previousText.Append(r.previous.Text, delta)
		r.visibleText.WriteString(delta)
		r.notifyText(delta)
	}
	if !event.isStop {
		return nil
	}
	r.flushCites()
	if r.emit {
		r.writeChunk(terminalChunk(event.chunk, r.conversationID))
	}
	return r.stopChunkTurn()
}

// writeUpstreamChunk 转发上游 chunk 的正文部分；结束标记由 terminalChunk 单独发出，
// 以保证暂存的引用文本先于 finish_reason 到达。
func (r *turnReader) writeUpstreamChunk(event conversationStreamEvent, delta string) {
	out := *event.chunk
	out.Choices = append([]official_types.Choices(nil), event.chunk.Choices...)
	sendRole := event.role != "" && r.needRole
	if len(out.Choices) > 0 {
		out.Choices[0].Delta.Content = delta
		if !sendRole {
			out.Choices[0].Delta.Role = ""
		}
		if event.isStop {
			out.Choices[0].FinishReason = nil
		}
	}
	if delta != "" || sendRole || out.Sentinel != nil {
		r.writeChunk(out)
	}
	if sendRole {
		r.needRole = false
	}
}

func terminalChunk(chunk *official_types.ChatCompletionChunk, conversationID string) official_types.ChatCompletionChunk {
	out := *chunk
	out.Choices = append([]official_types.Choices(nil), chunk.Choices...)
	out.ConversationID = firstNonEmpty(out.ConversationID, conversationID)
	if len(out.Choices) > 0 {
		out.Choices[0].Delta = official_types.Delta{}
	}
	return out
}

func (r *turnReader) stopChunkTurn() *HandlerResult {
	var next *ContinueInfo
	if r.maxTokens && r.conversationID != "" && r.assistantMessageID != "" {
		next = &ContinueInfo{ConversationID: r.conversationID, ParentID: r.assistantMessageID}
	}
	return r.result(true, next)
}

// ── ChatGPT 累计 response 形态 ──

func (r *turnReader) handleResponse(event conversationStreamEvent) *HandlerResult {
	response := event.response
	r.lastResponse = response
	if response.Error != nil {
		return r.fail(response.Error)
	}
	r.sentinel = append(r.sentinel, sseparser.SentinelsFromResponse(response)...)

	if response.ConversationID != r.conversationID {
		if r.conversationID != "" {
			return nil // 其他会话的消息
		}
		r.conversationID = response.ConversationID
	}
	if event.channel != "" {
		r.activeChannel = event.channel
	}
	message := &response.Message
	role := message.Author.Role
	if message.ID != "" && (role == "assistant" || role == "tool") {
		r.assistantMessageID = message.ID
	}
	if r.activeChannel == "analysis" {
		r.emitCumulativeThinking(sseparser.FirstStringPart(message.Content.Parts))
		return nil
	}
	if !r.isVisibleMessage(message) {
		return nil
	}

	if endTurn, ok := message.EndTurn.(bool); ok && endTurn {
		r.waitSource = false
		r.isEnd = true
	}
	if len(message.Metadata.Citations) != 0 {
		if !r.expandCitations(message) {
			return nil
		}
	} else if r.waitSource {
		return nil
	}
	if message.Recipient != "all" {
		return nil
	}

	var chunk official_types.ChatCompletionChunk
	var pending, ready bool
	if message.Content.ContentType == "multimodal_text" {
		chunk, ready = r.imageChunk(message), true
		r.notifyText(chunk.Choices[0].Delta.Content)
	} else {
		chunk, pending, ready = responseconverter.NextChunk(&response, &r.previous, r.needRole, r.model)
		if ready && r.live() {
			delta := r.cites.Feed(r.patch.CiteAlts, chunk.Choices[0].Delta.Content)
			chunk.Choices[0].Delta.Content = delta
			r.notifyText(delta)
		}
	}
	if pending {
		r.waitSource = true
		return nil
	}
	if !ready && !r.isEnd {
		return nil
	}
	if ready && r.emit {
		if err := r.writeChunk(chunk); err != nil {
			return &HandlerResult{Err: err}
		}
	}
	r.needRole = false

	if details := message.Metadata.FinishDetails; details != nil {
		r.finishReason = details.Type
		if r.finishReason == "max_tokens" {
			r.maxTokens = true
			r.finishReason = "length"
		}
	}
	if !r.isEnd {
		return nil
	}
	r.finishReason = firstNonEmpty(r.finishReason, "stop")
	r.flushCites()
	r.writeStop()
	return r.result(r.stream, nil)
}

// isVisibleMessage 过滤不应展示给用户的消息（工具调用、思考前导、commentary 等）。
func (r *turnReader) isVisibleMessage(message *chatgpt_types.Message) bool {
	content, metadata := &message.Content, &message.Metadata
	switch message.Author.Role {
	case "assistant":
	case "tool":
		if content.ContentType == "text" {
			return false
		}
	default:
		return false
	}
	if content.Parts == nil || metadata.IsThinkingPreambleMessage || message.Channel == "commentary" {
		return false
	}
	if r.activeChannel != "final" && metadata.MessageType != "next" && metadata.MessageType != "continue" {
		return false
	}
	return strings.HasSuffix(content.ContentType, "text")
}

// expandCitations 把引用区间替换为 Markdown 链接。返回 false 表示还需等待后续帧。
func (r *turnReader) expandCitations(message *chatgpt_types.Message) bool {
	// message 与增量状态共享 Parts，先复制，避免把替换后的文本写回累计正文。
	message.Content.Parts = append([]interface{}(nil), message.Content.Parts...)
	text := []rune(sseparser.FirstStringPart(message.Content.Parts))
	if r.waitSource {
		if len(text) == 0 || text[len(text)-1] != '】' {
			return false
		}
		r.waitSource = false
	}
	offset := 0
	for _, citation := range message.Metadata.Citations {
		start, end := citation.StartIx+offset, citation.EndIx+offset
		if start < 0 || end < start || end > len(text) {
			continue // 区间与正文不符，保留原文
		}
		link := []rune(` ([` + r.attribution(citation.Metadata.URL) + `](` + citation.Metadata.URL + ` "` + citation.Metadata.Title + `"))`)
		replaced := make([]rune, 0, len(text)-(end-start)+len(link))
		replaced = append(append(append(replaced, text[:start]...), link...), text[end:]...)
		offset += len(replaced) - len(text)
		text = replaced
	}
	if len(message.Content.Parts) > 0 {
		message.Content.Parts[0] = string(text)
	}
	return true
}

// attribution 查询引用来源名称。累计帧会反复携带同一批引用，
// 因此失败结果也在本轮内记住，避免每帧都发一次请求。
func (r *turnReader) attribution(link string) string {
	if name, ok := urlAttributions.Load(link); ok {
		return name.(string)
	}
	if name, ok := r.attributions[link]; ok {
		return name
	}
	name := ""
	if u, err := url.Parse(link); err == nil {
		name = getURLAttribution(r.client, r.account, u.Scheme+"://"+u.Host+"/")
	}
	if name != "" {
		urlAttributions.Store(link, name)
	}
	if r.attributions == nil {
		r.attributions = make(map[string]string)
	}
	r.attributions[link] = name
	return name
}

// imageChunk 并发解析多模态消息里的图片资源，并生成对应的 Markdown chunk。
func (r *turnReader) imageChunk(message *chatgpt_types.Message) official_types.ChatCompletionChunk {
	apiURL := BaseURL + "/files/"
	if FILES_REVERSE_PROXY != "" {
		apiURL = FILES_REVERSE_PROXY
	}
	r.images = make([]string, len(message.Content.Parts))
	var wg sync.WaitGroup
	for index, part := range message.Content.Parts {
		if _, ok := part.(map[string]interface{}); !ok {
			continue
		}
		data, _ := json.Marshal(part)
		var dalle chatgpt_types.DalleContent
		if json.Unmarshal(data, &dalle) != nil {
			continue
		}
		_, fileID, ok := strings.Cut(dalle.AssetPointer, "//")
		if !ok {
			continue
		}
		wg.Add(1)
		go GetImageSource(r.client, &wg, apiURL+fileID+"/download", dalle.Metadata.Dalle.Prompt, r.account, index, r.images)
	}
	wg.Wait()
	chunk := official_types.NewChatCompletionChunk(strings.Join(r.images, ""), r.model)
	if r.needRole {
		chunk.Choices[0].Delta.Role = message.Author.Role
	}
	return chunk
}

// fail 处理上游在流内返回的错误。响应头已发出时只能以 SSE 事件告知下游。
func (r *turnReader) fail(upstream interface{}) *HandlerResult {
	payload := gin.H{"error": upstream}
	reported := true
	if !r.c.Writer.Written() {
		r.c.JSON(http.StatusInternalServerError, payload)
	} else if r.emit {
		data, _ := json.Marshal(payload)
		r.c.Writer.WriteString("data: " + string(data) + "\n\n")
		r.c.Writer.Flush()
	} else {
		reported = false
	}
	return &HandlerResult{Err: fmt.Errorf("upstream error: %v", upstream), ErrReported: reported}
}

// ── 产物 / 思维链 / 输出 ──

func (r *turnReader) observeArtifacts(raw map[string]interface{}) {
	if raw == nil {
		return
	}
	if r.conversationID == "" {
		r.conversationID = firstConversationID(raw)
	}
	r.emitSentinels(r.materialize(r.artifact.ObserveRaw(raw, r.conversationID)))
	r.assistantMessageID = firstNonEmpty(r.artifact.LastAssistantMsgID, r.assistantMessageID)
	r.conversationID = firstNonEmpty(r.conversationID, r.artifact.ConversationID)
}

func (r *turnReader) materialize(events []StreamEvent) []map[string]interface{} {
	if len(events) == 0 {
		return nil
	}
	return materializeArtifactEvents(r.client, r.account, r.conversationID, events, ArtifactStreamConfig{Delivery: r.options.ArtifactDelivery})
}

func (r *turnReader) emitSentinels(items []map[string]interface{}) {
	r.sentinel = append(r.sentinel, items...)
	if !r.emit {
		return
	}
	for _, item := range items {
		chunk := official_types.NewChatCompletionChunk("", r.model)
		chunk.ConversationID = r.conversationID
		chunk.Sentinel = item
		r.writeChunk(chunk)
	}
}

// emitCumulativeThinking 处理累计形态的思维链，直接沿用上游全文以避免重复拼接。
func (r *turnReader) emitCumulativeThinking(full string) {
	if !strings.HasPrefix(full, r.thinking) {
		r.emitThinking(full) // 切换到新的思考段
		return
	}
	delta := full[len(r.thinking):]
	r.thinking = full
	r.notifyThinking(delta)
}

func (r *turnReader) emitThinking(delta string) {
	if delta == "" {
		return
	}
	r.thinking = r.thinkingText.Append(r.thinking, delta)
	r.notifyThinking(delta)
}

func (r *turnReader) notifyThinking(delta string) {
	if delta == "" {
		return
	}
	r.emitSentinels([]map[string]interface{}{{"event": "thinking", "kind": "analysis", "delta": delta}})
	if r.emit {
		chunk := official_types.NewReasoningChunk(delta, r.model)
		chunk.ConversationID = r.conversationID
		r.writeChunk(chunk)
	}
	if r.options.OnThinking != nil {
		r.options.OnThinking(delta)
	}
}

func (r *turnReader) notifyText(delta string) {
	if delta != "" && r.options.OnText != nil {
		r.options.OnText(delta)
	}
}

// live 表示有下游正在实时消费正文，需要走引用标记暂存管道。
func (r *turnReader) live() bool { return r.emit || r.options.OnText != nil }

func (r *turnReader) flushCites() {
	flushed := r.cites.Flush(r.patch.CiteAlts)
	if flushed == "" {
		return
	}
	if r.emit {
		chunk := official_types.NewChatCompletionChunk(flushed, r.model)
		chunk.ConversationID = r.conversationID
		r.writeChunk(chunk)
	}
	if r.usedChunkEvents {
		r.visibleText.WriteString(flushed)
	}
	r.notifyText(flushed)
}

func (r *turnReader) writeStop() {
	if r.emit {
		r.writeChunk(official_types.StopChunkWithConversation(r.finishReason, r.model, r.conversationID))
	}
}

func (r *turnReader) writeChunk(chunk official_types.ChatCompletionChunk) error {
	if _, err := r.c.Writer.WriteString("data: " + chunk.String() + "\n\n"); err != nil {
		return err
	}
	r.c.Writer.Flush()
	return nil
}

// ── 收尾 ──

// finish 处理上游只发 [DONE] / 直接 EOF 而没有显式结束标记的情形。
func (r *turnReader) finish(stopSent bool) HandlerResult {
	r.flushCites()
	var next *ContinueInfo
	if r.maxTokens {
		next = &ContinueInfo{ConversationID: r.lastResponse.ConversationID, ParentID: r.lastResponse.Message.ID}
	}
	return *r.result(stopSent, next)
}

func (r *turnReader) result(stopSent bool, next *ContinueInfo) *HandlerResult {
	r.emitSentinels(r.materialize(r.artifact.Finalize()))
	return &HandlerResult{
		Text:              strings.Join(r.images, "") + r.finalText(),
		ThinkingText:      r.thinking,
		ConversationID:    r.conversationID,
		ParentMessageID:   r.assistantMessageID,
		Sentinel:          r.sentinel,
		ArtifactSignals:   r.artifact.Signals,
		SandboxArtifacts:  r.artifact.SandboxArtifacts,
		PDFArtifacts:      r.artifact.PDFArtifacts,
		GeneratedImageIDs: r.artifact.ImageFileIDs,
		StopSent:          stopSent,
		Continue:          next,
	}
}

func (r *turnReader) finalText() string {
	if r.usedChunkEvents {
		return r.visibleText.String()
	}
	return sseparser.ReplaceCiteMarkers(r.previous.Text, r.patch.CiteAlts)
}

func logStreamEvent(payload string, event conversationStreamEvent, parsed bool) {
	text, source := event.text, "chunk"
	if event.response.Message.ID != "" {
		text, source = sseparser.FirstStringPart(event.response.Message.Content.Parts), "response"
	}
	if len(payload) > 200 {
		payload = payload[:200] + "..."
	}
	fmt.Printf("[sse-in] src=%s channel=%q textLen=%d finish=%q parsed=%v raw=%q\n", source, event.channel, len(text), event.finishReason, parsed, payload)
}
