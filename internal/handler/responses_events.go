package handler

import (
	"encoding/json"
	"time"

	"aurora/internal/httpstream"
	officialtypes "aurora/typings/official"

	"github.com/gin-gonic/gin"
)

// ── Responses 流式事件构造器 ──

func responsesCreatedEvent(respID, model string) string {
	evt := map[string]interface{}{
		"type": "response.created",
		"response": map[string]interface{}{
			"id": respID, "object": "response", "created_at": time.Now().Unix(),
			"model": model, "status": "in_progress",
		},
	}
	b, _ := json.Marshal(evt)
	return string(b)
}

func responsesOutputItemAddedEvent(outputIndex int, itemID, itemType string) string {
	evt := map[string]interface{}{
		"type":         "response.output_item.added",
		"output_index": outputIndex,
		"item": map[string]interface{}{
			"id": itemID, "type": itemType, "status": "in_progress",
		},
	}
	b, _ := json.Marshal(evt)
	return string(b)
}

func responsesOutputItemDoneEvent(outputIndex int, itemID, itemType, text string) string {
	item := map[string]interface{}{
		"id": itemID, "type": itemType, "status": "completed",
	}
	if itemType == "message" {
		item["role"] = "assistant"
		item["content"] = []map[string]interface{}{
			{"type": "output_text", "text": text},
		}
	} else if itemType == "reasoning" {
		item["content"] = []map[string]interface{}{
			{"type": "reasoning_text", "text": text},
		}
	}
	evt := map[string]interface{}{
		"type":         "response.output_item.done",
		"output_index": outputIndex,
		"item":         item,
	}
	b, _ := json.Marshal(evt)
	return string(b)
}

func responsesFailedEvent(msg string) string {
	evt := map[string]interface{}{
		"type": "response.failed",
		"response": map[string]interface{}{
			"error": map[string]interface{}{
				"message": msg, "type": "server_error",
			},
		},
	}
	b, _ := json.Marshal(evt)
	return string(b)
}

func responsesCompletedEvent(resp officialtypes.ResponsesResponse) string {
	evt := map[string]interface{}{
		"type":     "response.completed",
		"response": resp,
	}
	b, _ := json.Marshal(evt)
	return string(b)
}

// ── Responses 流式写出 ──

func (h *ChatHandler) writeResponsesToolCallingStream(c *gin.Context, response officialtypes.ResponsesResponse, calls []officialtypes.ToolCall) {
	httpstream.WriteSSEHeader(c)

	writeResponsesEvent(c, "response.created", responsesCreatedEvent(response.ID, response.Model))
	if len(calls) == 0 && len(response.Output) > 0 {
		item := response.Output[len(response.Output)-1]
		outputIndex := len(response.Output) - 1
		writeResponsesEvent(c, "response.output_item.added", responsesOutputItemAddedEvent(outputIndex, item.ID, "message"))
		if response.OutputText != "" {
			textEvent := officialtypes.ResponsesTextDeltaEvent{
				Type:         "response.output_text.delta",
				ItemID:       item.ID,
				OutputIndex:  outputIndex,
				ContentIndex: 0,
				Delta:        response.OutputText,
			}
			writeResponsesSSEEvent(c, "response.output_text.delta", textEvent)
		}
		writeResponsesEvent(c, "response.output_item.done", responsesOutputItemDoneEvent(outputIndex, item.ID, "message", response.OutputText))
	}
	for i, call := range calls {
		itemID := response.Output[i].ID
		writeResponsesSSEEvent(c, "response.output_item.added", officialtypes.ResponsesFunctionCallAddedEvent(i, itemID, call))
		writeResponsesSSEEvent(c, "response.function_call_arguments.delta", officialtypes.ResponsesFunctionCallArgumentsDeltaEvent(i, itemID, call.Function.Arguments))
		writeResponsesSSEEvent(c, "response.function_call_arguments.done", officialtypes.ResponsesFunctionCallArgumentsDoneEvent(i, itemID, call))
		writeResponsesSSEEvent(c, "response.output_item.done", officialtypes.ResponsesFunctionCallDoneEvent(i, itemID, call))
	}
	writeResponsesSSEEvent(c, "response.completed", officialtypes.ResponsesCompletedEvent{
		Type:     "response.completed",
		Response: response,
	})
	c.Writer.Flush()
}

// writeResponsesEvent 写出一个已编码的事件，不主动 Flush，便于合并连续事件。
func writeResponsesEvent(c *gin.Context, event, data string) {
	c.Writer.WriteString("event: " + event + "\ndata: " + data + "\n\n")
}

func writeResponsesSSEEvent(c *gin.Context, event string, payload interface{}) {
	data, _ := json.Marshal(payload)
	writeResponsesEvent(c, event, string(data))
}
