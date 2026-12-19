package handler

import (
	"net/http"
	"time"

	chatgptrequestconverter "aurora/conversion/requests/chatgpt"
	"aurora/internal/accounts"
	"aurora/internal/apierrors"
	"aurora/internal/chatgpt"
	"aurora/internal/httpstream"
	officialtypes "aurora/typings/official"
	"aurora/util"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Responses 处理 POST /v1/responses。
func (h *ChatHandler) Responses(c *gin.Context) {
	var responsesRequest officialtypes.ResponsesAPIRequest
	if err := c.BindJSON(&responsesRequest); err != nil {
		apierrors.InvalidRequest(c, "Request must be proper JSON", err.Error())
		return
	}

	var previous *chatgpt.ChatClientState
	if id := responsesRequest.PreviousResponseID; id != "" {
		var callNames map[string]string
		previous, callNames = h.sessions.GetResponse(id)
		if previous == nil {
			invalidParam(c, "previous_response_id", "Unknown previous_response_id: "+id, "invalid_previous_response_id")
			return
		}
		responsesRequest.ApplyFunctionCallNames(callNames)
	}

	request, err := responsesRequest.ToAPIRequest()
	if err != nil {
		invalidParam(c, "input", err.Error(), "invalid_request_error")
		return
	}
	account, _, err := resolveAccount(c, h.accountPool, h.cfg, original_requestHasFiles(request))
	if err != nil {
		apierrors.AuthError(c, http.StatusBadRequest, err.Error())
		return
	}
	if !account.Type.Satisfies(accounts.CapResponses) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Responses API requires a logged-in ChatGPT account."})
		return
	}

	toolsEnabled := toolCallingEnabled(request.Tools, h.cfg) && !request.ToolChoice.IsForcedNone()
	stream := responsesRequest.Stream && h.cfg.StreamMode && !toolsEnabled
	client := clientFor(account)
	converted := chatgptrequestconverter.ConvertAPIRequest(request, account, account.Proxy, client)
	t := h.newTurn(account, client, converted, previous, request.Model, request.ArtifactDelivery, stream)

	if toolsEnabled {
		h.respondWithTools(c, &request, t, responsesRequest.Stream)
		return
	}

	instructions, input := promptText(request.Messages)
	cacheWriteTokens, cachedTokens := RecordCache(t.request.ConversationID, instructions, input)
	// build 汇总最终响应并登记会话，供 previous_response_id 续接。
	build := func(id string, result turnResult) officialtypes.ResponsesResponse {
		response := officialtypes.NewResponsesResponse(result.Text, result.Thinking,
			countMessagesTokens(request.Messages), util.CountToken(result.Text), util.CountToken(result.Thinking),
			cachedTokens, cacheWriteTokens, t.model)
		if id != "" {
			response.ID = id
		}
		h.sessions.RegisterResponse(response.ID, t.state, nil)
		return response
	}

	if stream {
		h.streamResponses(c, t, build)
		return
	}
	result, terr := h.runTurn(c, t, turnHooks{})
	if terr != nil {
		terr.write(c)
		return
	}
	c.JSON(http.StatusOK, build("", result))
}

// streamResponses 以 Responses API 事件流输出，增量随上游到达即时转发。
func (h *ChatHandler) streamResponses(c *gin.Context, t *turn, build func(id string, result turnResult) officialtypes.ResponsesResponse) {
	const reasoningIndex, messageIndex = 0, 1
	startTime := time.Now()
	var firstTextAt time.Time
	responseID := "resp_" + uuid.NewString()
	reasoningItemID := "rs_" + uuid.NewString()
	messageItemID := "msg_" + uuid.NewString()

	httpstream.WriteSSEHeader(c)
	writeResponsesEvent(c, "response.created", responsesCreatedEvent(responseID, t.model))
	writeResponsesEvent(c, "response.output_item.added", responsesOutputItemAddedEvent(reasoningIndex, reasoningItemID, "reasoning"))
	writeResponsesEvent(c, "response.output_item.added", responsesOutputItemAddedEvent(messageIndex, messageItemID, "message"))
	c.Writer.Flush()

	result, terr := h.runTurn(c, t, turnHooks{
		suppressOutput: true,
		onThinking: func(delta string) {
			httpstream.WriteSSEEvent(c, "response.reasoning_text.delta", officialtypes.ResponsesReasoningDeltaEvent{
				Type:        "response.reasoning_text.delta",
				ItemID:      reasoningItemID,
				OutputIndex: reasoningIndex,
				Delta:       delta,
			})
		},
		onText: func(delta string) {
			if firstTextAt.IsZero() {
				firstTextAt = time.Now()
			}
			httpstream.WriteSSEEvent(c, "response.output_text.delta", officialtypes.ResponsesTextDeltaEvent{
				Type:        "response.output_text.delta",
				ItemID:      messageItemID,
				OutputIndex: messageIndex,
				Delta:       delta,
			})
		},
	})
	if terr != nil {
		writeResponsesEvent(c, "response.failed", responsesFailedEvent(terr.message))
		c.Writer.Flush()
		return
	}

	writeResponsesEvent(c, "response.output_item.done", responsesOutputItemDoneEvent(reasoningIndex, reasoningItemID, "reasoning", result.Thinking))
	writeResponsesEvent(c, "response.output_item.done", responsesOutputItemDoneEvent(messageIndex, messageItemID, "message", result.Text))

	response := build(responseID, result)
	response.MsSinceStart = time.Since(startTime).Milliseconds()
	if !firstTextAt.IsZero() {
		response.MsTTFT = firstTextAt.Sub(startTime).Milliseconds()
	}
	writeResponsesEvent(c, "response.completed", responsesCompletedEvent(response))
	c.Writer.Flush()
}

// respondWithTools 以 Responses 协议返回工具调用结果。
func (h *ChatHandler) respondWithTools(c *gin.Context, request *officialtypes.APIRequest, t *turn, stream bool) {
	result, terr := h.executeToolCalling(c, request, t)
	if terr != nil {
		terr.write(c)
		return
	}
	response := officialtypes.NewResponsesResponseWithToolCalls(
		result.Text, "", result.ToolCalls,
		countMessagesTokens(request.Messages), util.CountToken(result.Text), 0, 0, 0, t.model,
	)
	callNames := make(map[string]string, len(result.ToolCalls))
	for _, call := range result.ToolCalls {
		callNames[call.ID] = call.Function.Name
	}
	h.sessions.RegisterResponse(response.ID, t.state, callNames)
	if stream {
		h.writeResponsesToolCallingStream(c, response, result.ToolCalls)
		return
	}
	c.JSON(http.StatusOK, response)
}
