package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"aurora/httpclient"
	"aurora/internal/accounts"
	"aurora/internal/config"

	fhttp "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/websocket"
	"github.com/gin-gonic/gin"
)

// fakeUpstream 模拟 chatgpt.com 的完整请求链，正文由 turns 依次提供。
type fakeUpstream struct {
	mu     sync.Mutex
	calls  map[string]int
	bodies []string
	turns  []func() *http.Response
	wsURL  string
}

func (f *fakeUpstream) SetProxy(string) error             { return nil }
func (f *fakeUpstream) SetCookies(string, []*http.Cookie) {}
func (f *fakeUpstream) GetCookies(string) []*http.Cookie {
	return []*http.Cookie{{Name: "cf_clearance", Value: "x"}}
}

func (f *fakeUpstream) Request(_ httpclient.HttpMethod, url string, _ httpclient.AuroraHeaders, _ []*http.Cookie, body io.Reader) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := url[strings.Index(url, "/backend-"):]
	path = path[strings.Index(path[1:], "/")+1:]
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[path]++
	switch path {
	case "/sentinel/chat-requirements/prepare":
		return jsonResponse(200, `{"prepare_token":"p"}`), nil
	case "/sentinel/chat-requirements/finalize":
		return jsonResponse(200, `{"token":"t"}`), nil
	case "/celsius/ws/user":
		return jsonResponse(200, fmt.Sprintf(`{"websocket_url":%q}`, f.wsURL)), nil
	case "/f/conversation/prepare":
		return jsonResponse(200, `{"conduit_token":"c"}`), nil
	case "/f/conversation":
		data, _ := io.ReadAll(body)
		f.bodies = append(f.bodies, string(data))
		next := f.turns[0]
		if len(f.turns) > 1 {
			f.turns = f.turns[1:]
		}
		return next(), nil
	}
	return jsonResponse(200, `{}`), nil
}

func (f *fakeUpstream) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[path]
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func frames(items ...string) string {
	return "data: " + strings.Join(append(items, "[DONE]"), "\n\ndata: ") + "\n\n"
}

func assistantFrame(id, text, meta string, done bool) string {
	parts, _ := json.Marshal([]string{text})
	return fmt.Sprintf(`{"conversation_id":"conv","message":{"id":%q,"author":{"role":"assistant"},"recipient":"all","content":{"content_type":"text","parts":%s},"end_turn":%v,"metadata":{"message_type":"next"%s}}}`, id, parts, done, meta)
}

func respond(body string) func() *http.Response {
	return func() *http.Response { return jsonResponse(200, body) }
}

// idleWebsocket 启动一个只接受连接、不推送数据的 WebSocket 服务。
func idleWebsocket(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	upgrader := websocket.Upgrader{CheckOrigin: func(*fhttp.Request) bool { return true }}
	server := &fhttp.Server{Handler: fhttp.HandlerFunc(func(w fhttp.ResponseWriter, r *fhttp.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return "ws://" + listener.Addr().String()
}

func newTestServer(t *testing.T, upstream *fakeUpstream) (*httptest.Server, *ChatHandler) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	upstream.wsURL = idleWebsocket(t)
	account := accounts.NewAccount("test", accounts.TypeFree, "token")
	account.Status = accounts.StatusActive
	account.Client = upstream
	h := NewChatHandler(accounts.NewPool([]*accounts.Account{account}), &config.Config{
		StreamMode: true, ToolCallingEnabled: true, MaxContinueCount: 3,
	})
	router := gin.New()
	router.POST("/v1/chat/completions", h.Nightmare)
	router.POST("/v1/responses", h.Responses)
	router.POST("/backend-api/conversation", h.ChatGPTConversation)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server, h
}

func post(t *testing.T, server *httptest.Server, path, body string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

// streamingTurn 返回一个由测试控制节奏的上游响应。
func streamingTurn() (func() *http.Response, *io.PipeWriter) {
	reader, writer := io.Pipe()
	return func() *http.Response {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}
	}, writer
}

// 下游必须在上游仍未结束时就收到增量，否则就不是真正的流式。
func TestStreamingDeliversDeltasBeforeUpstreamCompletes(t *testing.T) {
	for _, tc := range []struct{ path, body, want string }{
		{"/v1/responses", `{"model":"m","input":"hi","stream":true}`, "response.output_text.delta"},
		{"/v1/chat/completions", `{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`, `"content":"hel"`},
		{"/backend-api/conversation", `{"messages":[{"author":{"role":"user"},"content":{"content_type":"text","parts":["hi"]}}]}`, "hel"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			turn, upstream := streamingTurn()
			server, _ := newTestServer(t, &fakeUpstream{turns: []func() *http.Response{turn}})
			// 先于 server.Close 执行：断言失败时也要让 handler 能退出
			t.Cleanup(func() { upstream.Close() })
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			go io.WriteString(upstream, "data: "+assistantFrame("m1", "hel", "", false)+"\n\n")

			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+tc.path, strings.NewReader(tc.body))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			lines := bufio.NewReader(resp.Body)
			for {
				line, err := lines.ReadString('\n')
				if err != nil {
					t.Fatalf("no delta before upstream completed: %v", err)
				}
				if strings.Contains(line, tc.want) {
					break
				}
			}
			go func() {
				io.WriteString(upstream, "data: "+assistantFrame("m1", "hello", "", true)+"\n\ndata: [DONE]\n\n")
				upstream.Close()
			}()
			if _, err := io.ReadAll(lines); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestResponsesStreamDeltasMatchFinalText(t *testing.T) {
	body := frames(
		`{"v":{"conversation_id":"conv","message":{"id":"t","author":{"role":"assistant"},"recipient":"all","channel":"analysis","content":{"content_type":"text","parts":["think"]},"metadata":{"message_type":"next"}}}}`,
		`{"v":"ing"}`,
		`{"v":{"conversation_id":"conv","message":{"id":"m","author":{"role":"assistant"},"recipient":"all","channel":"final","content":{"content_type":"text","parts":["see "]},"metadata":{"message_type":"next"}}}}`,
		`{"v":"\ue200cite\ue202turn0"}`, `{"v":"\ue201 end"}`,
		`{"p":"/message/end_turn","o":"replace","v":true}`)
	upstream := &fakeUpstream{turns: []func() *http.Response{respond(body)}}
	server, h := newTestServer(t, upstream)
	_, out := post(t, server, "/v1/responses", `{"model":"m","input":"hi","stream":true}`)

	var text, thinking, final, id string
	for _, line := range sseDataLines(out) {
		var event struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Response struct {
				ID         string `json:"id"`
				OutputText string `json:"output_text"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("non-JSON data line %q", line)
		}
		switch event.Type {
		case "response.output_text.delta":
			text += event.Delta
		case "response.reasoning_text.delta":
			thinking += event.Delta
		case "response.completed":
			final, id = event.Response.OutputText, event.Response.ID
		}
	}
	if text != "see  end" || final != text || thinking != "thinking" {
		t.Fatalf("text=%q final=%q thinking=%q\n%s", text, final, thinking, out)
	}

	// previous_response_id 续接同一会话
	if !h.sessions.HasResponse(id) {
		t.Fatal("response was not registered")
	}
	post(t, server, "/v1/responses", fmt.Sprintf(`{"model":"m","input":"again","previous_response_id":%q}`, id))
	if last := upstream.bodies[len(upstream.bodies)-1]; !strings.Contains(last, `"conversation_id":"conv"`) || !strings.Contains(last, `"parent_message_id":"m"`) {
		t.Fatalf("conversation not continued: %s", last)
	}
}

func TestTurnContinuesAfterMaxTokens(t *testing.T) {
	truncated := frames(assistantFrame("m1", "first ", `,"finish_details":{"type":"max_tokens"}`, false))
	finished := frames(assistantFrame("m2", "second", "", true))
	for _, stream := range []bool{false, true} {
		upstream := &fakeUpstream{turns: []func() *http.Response{respond(truncated), respond(finished)}}
		server, _ := newTestServer(t, upstream)
		status, out := post(t, server, "/v1/chat/completions", fmt.Sprintf(`{"model":"m","stream":%v,"messages":[{"role":"user","content":"hi"}]}`, stream))
		if status != 200 || !strings.Contains(out, "first ") || !strings.Contains(out, "second") {
			t.Fatalf("stream=%v status=%d out=%s", stream, status, out)
		}
		if n := upstream.count("/f/conversation"); n != 2 {
			t.Fatalf("upstream turns = %d, want 2", n)
		}
		if !strings.Contains(upstream.bodies[1], `"action":"continue"`) || !strings.Contains(upstream.bodies[1], `"parent_message_id":"m1"`) {
			t.Fatalf("continue request = %s", upstream.bodies[1])
		}
	}
}

func TestTurnReportsUpstreamFailures(t *testing.T) {
	const chat, responses = "/v1/chat/completions", "/v1/responses"
	rejected := func() *http.Response { return jsonResponse(429, `{"detail":"slow down"}`) }
	broken := func() *http.Response {
		r, w := io.Pipe()
		go func() {
			io.WriteString(w, "data: "+assistantFrame("m1", "par", "", false)+"\n\n")
			w.CloseWithError(fmt.Errorf("connection reset"))
		}()
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: r}
	}
	chatBody := `{"model":"m","stream":%v,"messages":[{"role":"user","content":"hi"}]%s}`
	tools := `,"tools":[{"type":"function","function":{"name":"f"}}]`
	for _, tc := range []struct {
		name, path, body string
		turn             func() *http.Response
		status           int
		want, wantLast   string
	}{
		{"rejected json", chat, fmt.Sprintf(chatBody, false, ""), rejected, 429, "slow down", ""},
		{"rejected stream", chat, fmt.Sprintf(chatBody, true, ""), rejected, 429, "slow down", ""},
		{"rejected tools", chat, fmt.Sprintf(chatBody, false, tools), rejected, 429, "slow down", ""},
		{"rejected responses stream", responses, `{"input":"hi","stream":true}`, rejected, 200, "response.failed", "slow down"},
		{"broken json", chat, fmt.Sprintf(chatBody, false, ""), broken, 502, "connection reset", ""},
		{"broken stream", chat, fmt.Sprintf(chatBody, true, ""), broken, 200, "connection reset", "[DONE]"},
		{"broken responses stream", responses, `{"input":"hi","stream":true}`, broken, 200, "response.failed", "connection reset"},
		{"error frame", chat, fmt.Sprintf(chatBody, false, ""), respond(frames(`{"message":null,"error":"boom"}`)), 500, "boom", ""},
		{"error frame in responses stream", responses, `{"input":"hi","stream":true}`, respond(frames(`{"message":null,"error":"boom"}`)), 200, "response.failed", "boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := newTestServer(t, &fakeUpstream{turns: []func() *http.Response{tc.turn}})
			status, out := post(t, server, tc.path, tc.body)
			if status != tc.status || !strings.Contains(out, tc.want) {
				t.Fatalf("status=%d out=%s", status, out)
			}
			if strings.Contains(out, "response.completed") {
				t.Fatalf("failed turn reported as completed: %s", out)
			}
			if tc.wantLast == "" {
				if !json.Valid([]byte(out)) {
					t.Fatalf("expected a single JSON body: %s", out)
				}
				return
			}
			lines := sseDataLines(out)
			if last := lines[len(lines)-1]; !strings.Contains(last, tc.wantLast) {
				t.Fatalf("last event = %q, want %q", last, tc.wantLast)
			}
		})
	}
}

func TestToolCallingUploadsInlineImagesOnce(t *testing.T) {
	upstream := &fakeUpstream{turns: []func() *http.Response{respond(frames(assistantFrame("m1", `<tool_call>{"name":"f","arguments":{"a":1}}</tool_call>`, "", true)))}}
	server, _ := newTestServer(t, upstream)
	status, out := post(t, server, "/v1/chat/completions", `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}],"tools":[{"type":"function","function":{"name":"f"}}]}`)
	if status != 200 || !strings.Contains(out, `"finish_reason":"tool_calls"`) {
		t.Fatalf("status=%d out=%s", status, out)
	}
	if n := upstream.count("/files"); n != 1 {
		t.Fatalf("file uploads = %d, want 1 (calls: %v)", n, upstream.calls)
	}
}

func TestConcurrentTurns(t *testing.T) {
	body := frames(assistantFrame("m1", "hel", "", false), assistantFrame("m1", "hello", "", true))
	server, _ := newTestServer(t, &fakeUpstream{turns: []func() *http.Response{respond(body)}})
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Go(func() {
			path, payload := "/v1/chat/completions", fmt.Sprintf(`{"model":"m","stream":%v,"messages":[{"role":"user","content":"hi"}]}`, i%2 == 0)
			if i%3 == 0 {
				path, payload = "/v1/responses", `{"input":"hi","stream":true}`
			}
			if status, out := post(t, server, path, payload); status != 200 || !strings.Contains(out, "hel") {
				t.Errorf("status=%d out=%s", status, out)
			}
		})
	}
	wg.Wait()
}
