package chatgpt

import (
	"net/http"

	"github.com/bogdanfinn/websocket"
	"github.com/gin-gonic/gin"

	"aurora/httpclient"
	"aurora/internal/accounts"
	chatgpt_types "aurora/typings/chatgpt"
)

// Handler 处理对话响应（简化版）。
func Handler(c *gin.Context, response *http.Response, client httpclient.AuroraHttpClient, account *accounts.Account, uuid string, translated_request chatgpt_types.ChatGPTRequest, stream bool, model string) (string, *ContinueInfo) {
	result := HandlerDetailed(c, response, client, account, uuid, translated_request, stream, model)
	return result.Text, result.Continue
}

// HandlerDetailed 处理对话响应（详细版）。
func HandlerDetailed(c *gin.Context, response *http.Response, client httpclient.AuroraHttpClient, account *accounts.Account, uuid string, translated_request chatgpt_types.ChatGPTRequest, stream bool, model string) HandlerResult {
	return HandlerDetailedWithOptions(c, response, client, account, uuid, translated_request, stream, model, HandlerDetailedOptions{})
}

// HandlerDetailedOptions 是 HandlerDetailedWithOptions 的可选参数。
type HandlerDetailedOptions struct {
	Websocket        *websocket.Conn
	ClientState      *ChatClientState
	ArtifactDelivery string
	ProxyURL         string
	// SuppressOutput 关闭 chat.completion.chunk 输出，由调用方自行编码下游协议。
	SuppressOutput bool
	// OnText / OnThinking 在增量到达的当下同步回调（已完成引用标记替换），
	// 供 Responses API 等非 chat.completion 协议做真正的流式转发。
	OnText     func(delta string)
	OnThinking func(delta string)
}

// HandlerDetailedWithOptions 读取一轮上游响应流，按需写出 chat.completion.chunk，并返回汇总结果。
func HandlerDetailedWithOptions(c *gin.Context, response *http.Response, client httpclient.AuroraHttpClient, account *accounts.Account, uuid string, translated_request chatgpt_types.ChatGPTRequest, stream bool, model string, options HandlerDetailedOptions) HandlerResult {
	if model == "" {
		model = translated_request.Model
	}

	wsConn := options.Websocket
	if wsConn == nil && stream && client != nil && account != nil {
		// 编排层未预先建立 WebSocket 的流式调用方在这里兜底。
		if conn, err := DialChatWebsocketWithStateAndProxy(client, account, options.ClientState, options.ProxyURL); err == nil {
			wsConn = conn
		}
	}
	if wsConn != nil {
		defer wsConn.Close()
	}

	reader := newTurnReader(c, client, account, model, stream, options)
	reader.wsConn = wsConn
	return reader.run(response.Body)
}
