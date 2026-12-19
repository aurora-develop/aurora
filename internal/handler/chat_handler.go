package handler

import (
	"io"
	"net/http"
	"strings"
	"time"

	chatgptrequestconverter "aurora/conversion/requests/chatgpt"
	"aurora/internal/accounts"
	"aurora/internal/apierrors"
	"aurora/internal/chatgpt"
	"aurora/internal/config"
	"aurora/internal/httpstream"
	chatgpt_types "aurora/typings/chatgpt"
	officialtypes "aurora/typings/official"
	"aurora/util"

	"github.com/gin-gonic/gin"
)

type ChatHandler struct {
	accountPool *accounts.Pool
	sessions    *SessionManager
	cfg         *config.Config
}

func NewChatHandler(pool *accounts.Pool, cfg *config.Config) *ChatHandler {
	return &ChatHandler{
		accountPool: pool,
		sessions:    NewSessionManager(),
		cfg:         cfg,
	}
}

// Nightmare 处理 POST /v1/chat/completions。
func (h *ChatHandler) Nightmare(c *gin.Context) {
	var request officialtypes.APIRequest
	if err := c.BindJSON(&request); err != nil {
		apierrors.InvalidRequest(c, "Request must be proper JSON", err.Error())
		return
	}
	if len(request.Messages) == 0 {
		apierrors.MissingParam(c, "messages", "missing_required_parameter")
		return
	}
	account, _, err := resolveAccount(c, h.accountPool, h.cfg, original_requestHasFiles(request))
	if err != nil {
		apierrors.AuthError(c, http.StatusBadRequest, err.Error())
		return
	}

	toolsEnabled := toolCallingEnabled(request.Tools, h.cfg)
	stream := request.Stream && h.cfg.StreamMode && !toolsEnabled
	client := clientFor(account)
	converted := chatgptrequestconverter.ConvertAPIRequest(request, account, account.Proxy, client)
	t := h.newTurn(account, client, converted, nil, request.Model, request.ArtifactDelivery, stream)

	if toolsEnabled {
		h.handleToolCalling(c, &request, t)
		return
	}

	var startTime, firstTextAt time.Time
	var cacheWriteTokens, cachedTokens int
	hooks := turnHooks{
		sentinelPing: true,
		onAccepted: func() {
			startTime = time.Now()
			instructions, input := promptText(request.Messages)
			cacheWriteTokens, cachedTokens = RecordCache(t.request.ConversationID, instructions, input)
		},
	}
	if stream {
		hooks.onText = func(string) {
			if firstTextAt.IsZero() {
				firstTextAt = time.Now()
			}
		}
	}
	result, terr := h.runTurn(c, t, hooks)
	if terr != nil {
		terr.write(c)
		return
	}

	if !stream {
		c.JSON(http.StatusOK, officialtypes.NewChatCompletionWithMetadataAndReasoning(
			result.Text, result.Thinking, countMessagesTokens(request.Messages), util.CountToken(result.Text),
			t.model, result.ConversationID, result.Sentinel))
		return
	}
	if request.StreamOptions != nil && request.StreamOptions.IncludeUsage {
		elapsed := time.Since(startTime).Milliseconds()
		ttft := max(firstTextAt.Sub(startTime).Milliseconds(), 0)
		httpstream.WriteUsageChunk(c, t.model, countMessagesTokens(request.Messages), util.CountToken(result.Text),
			cachedTokens, cacheWriteTokens, elapsed, ttft, !firstTextAt.IsZero())
	}
	writeChatCompletionStreamDone(c, result.StopSent, t.model, result.ConversationID)
}

// promptText 把消息拆成 instructions(system) 与 input(其余) 两段，用于缓存指标模拟。
func promptText(messages []officialtypes.APIMessage) (instructions, input string) {
	var system strings.Builder
	var parts []string
	for _, message := range messages {
		if message.Role == "system" {
			system.WriteString(message.Text())
		} else {
			parts = append(parts, message.Text())
		}
	}
	return system.String(), strings.Join(parts, "\n")
}

// Files 处理 POST /v1/files。
func (h *ChatHandler) Files(c *gin.Context) {
	account, _, err := resolveAccount(c, h.accountPool, h.cfg, true)
	if err != nil || account.Token == "" || !account.Type.Satisfies(accounts.CapFileUpload) {
		apierrors.InvalidRequest(c, "Files API requires a logged-in ChatGPT access token.", "missing_access_token")
		return
	}

	formFile, err := c.FormFile("file")
	if err != nil {
		respondError(c, http.StatusBadRequest, err)
		return
	}
	file, err := formFile.Open()
	if err != nil {
		respondError(c, http.StatusBadRequest, err)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		respondError(c, http.StatusBadRequest, err)
		return
	}
	if len(data) == 0 {
		invalidParam(c, "file", "Uploaded file is empty", "empty_file")
		return
	}

	uploaded, status, err := chatgpt.UploadFile(clientFor(account), account, account.Proxy, formFile.Filename, formFile.Header.Get("Content-Type"), data)
	if err != nil {
		param := "file"
		apierrors.JSONError(c, errorStatus(status), "file_upload_error", err.Error(), &param, "file_upload_error")
		return
	}
	uploaded.CreatedAt = time.Now().Unix()
	chatgpt.RegisterUploadedFile(uploaded)
	c.JSON(http.StatusOK, uploaded)
}

// ChatGPTConversation 处理 POST /backend-api/conversation，原样透传上游响应。
func (h *ChatHandler) ChatGPTConversation(c *gin.Context) {
	var request chatgpt_types.ChatGPTRequest
	if err := c.BindJSON(&request); err != nil {
		apierrors.InvalidRequest(c, "Request must be proper JSON", err.Error())
		return
	}
	if len(request.Messages) > 0 && request.Messages[0].Author.Role == "" {
		request.Messages[0].Author.Role = "user"
	}

	account, _, err := resolveAccount(c, h.accountPool, h.cfg, false)
	if err != nil {
		apierrors.AuthError(c, http.StatusBadRequest, err.Error())
		return
	}
	if account.Token == "" || !account.Type.Satisfies(accounts.CapChat) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Not Account Found."})
		return
	}

	client := clientFor(account)
	turnStile, ok := initSentinel(c, h.accountPool, client, account)
	if !ok {
		return
	}
	response, err := chatgpt.POSTconversation(client, request, account, turnStile, account.Proxy)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "error sending request"})
		return
	}
	defer response.Body.Close()
	if chatgpt.Handle_request_error(c, response) {
		return
	}

	c.Header("Content-Type", response.Header.Get("Content-Type"))
	if cacheControl := response.Header.Get("Cache-Control"); cacheControl != "" {
		c.Header("Cache-Control", cacheControl)
	}
	relayStream(c.Writer, response.Body)
}

// relayStream 边读边刷新地转发上游响应。io.Copy 会把 SSE 攒在写缓冲里，下游看不到实时输出。
func relayStream(w gin.ResponseWriter, body io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			w.Flush()
		}
		if err != nil {
			return
		}
	}
}
