package chatgpt

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 这组 golden 锁定「上游 SSE → 下游字节流 + HandlerResult」的完整映射，
// 用于保证流解析层重构时对外行为逐字节不变。
// 有意改变输出时用 go test ./internal/chatgpt -run TestStreamGolden -update 重新生成。
var updateGolden = flag.Bool("update", false, "rewrite stream golden files")

type goldenRecord struct {
	Output          string                   `json:"output"`
	Text            string                   `json:"text"`
	Thinking        string                   `json:"thinking,omitempty"`
	ConversationID  string                   `json:"conversation_id,omitempty"`
	ParentMessageID string                   `json:"parent_message_id,omitempty"`
	StopSent        bool                     `json:"stop_sent"`
	Continue        *ContinueInfo            `json:"continue,omitempty"`
	Sentinel        []map[string]interface{} `json:"sentinel,omitempty"`
	Signals         []string                 `json:"signals,omitempty"`
	Sandbox         []SandboxArtifact        `json:"sandbox,omitempty"`
	PDF             []PDFArtifact            `json:"pdf,omitempty"`
	Images          []string                 `json:"images,omitempty"`
}

func sse(frames ...string) string {
	var b strings.Builder
	for _, f := range frames {
		if strings.HasPrefix(f, "event:") {
			b.WriteString(f + "\n")
			continue
		}
		b.WriteString("data: " + f + "\n\n")
	}
	return b.String()
}

const (
	citeOpen  = "\ue200"
	citeSep   = "\ue202"
	citeClose = "\ue201"
)

func fullFrame(id, channel, text, endTurn, extraMeta string) string {
	parts, _ := json.Marshal([]string{text})
	ch := ""
	if channel != "" {
		ch = fmt.Sprintf(`,"channel":%q`, channel)
	}
	return fmt.Sprintf(`{"conversation_id":"conv-1","message":{"id":%q,"author":{"role":"assistant"},"recipient":"all"%s,"content":{"content_type":"text","parts":%s},"end_turn":%s,"metadata":{"message_type":"next"%s}}}`, id, ch, parts, endTurn, extraMeta)
}

func goldenFixtures() map[string]string {
	marker := citeOpen + "cite" + citeSep + "turn0search0" + citeClose
	markerJSON, _ := json.Marshal(marker)
	return map[string]string{
		"delta_encoding": sse(
			`{"type":"resume_conversation_token","token":"t"}`,
			`event: delta_encoding`, `"v1"`,
			`event: delta`, `{"p":"","o":"add","v":`+fullFrame("m1", "final", "", "null", "")+`,"c":1}`,
			`event: delta`, `{"p":"/message/content/parts/0","o":"append","v":"你好"}`,
			`{"v":", wor"}`, `{"v":"ld"}`,
			`{"p":"","o":"patch","v":[{"p":"/message/content/parts/0","o":"append","v":"!"},{"p":"/message/end_turn","o":"replace","v":true},{"p":"/message/metadata/finish_details","o":"replace","v":{"type":"stop"}}]}`,
			`{"type":"message_stream_complete","conversation_id":"conv-1"}`, `[DONE]`),
		"cumulative_full": sse(
			fullFrame("m1", "", "a", "null", ""), fullFrame("m1", "", "ab", "null", ""),
			fullFrame("m1", "", "abc", "null", ""), fullFrame("m1", "", "rewritten", "null", ""),
			fullFrame("m1", "", "rewritten end", "true", `,"finish_details":{"type":"stop"}`), `[DONE]`),
		"user_and_system_echo": sse(
			`{"conversation_id":"conv-1","message":{"id":"s","author":{"role":"system"},"recipient":"all","content":{"content_type":"text","parts":[""]},"end_turn":true,"metadata":{}}}`,
			`{"conversation_id":"conv-1","message":{"id":"u","author":{"role":"user"},"recipient":"all","content":{"content_type":"text","parts":["question"]},"end_turn":null,"metadata":{}}}`,
			fullFrame("m1", "", "answer", "true", ""), `[DONE]`),
		"thinking_then_final": sse(
			`{"v":`+fullFrame("t1", "analysis", "think", "null", "")+`}`, `{"v":"ing hard"}`,
			`{"v":`+fullFrame("c1", "commentary", "preamble", "null", "")+`}`, `{"v":" more preamble"}`,
			`{"v":`+fullFrame("m1", "final", "done", "null", "")+`}`, `{"v":" deal"}`,
			`{"p":"/message/end_turn","o":"replace","v":true}`, `[DONE]`),
		"cite_split": sse(
			`{"v":`+fullFrame("m1", "final", "See ", "null", "")+`}`,
			`{"v":"`+citeOpen+`cite`+citeSep+`turn0"}`, `{"v":"search0`+citeClose+` tail"}`,
			`{"p":"/message/metadata/content_references","o":"append","v":[{"matched_text":`+string(markerJSON)+`,"alt":""}]}`,
			`{"p":"/message/metadata/content_references/0/alt","o":"replace","v":"([x](https://x.test))"}`,
			`{"v":" end"}`, `{"p":"/message/end_turn","o":"replace","v":true}`, `[DONE]`),
		"cite_unresolved": sse(
			`{"v":`+fullFrame("m1", "final", "See ", "null", "")+`}`,
			`{"v":"`+marker+`"}`, `{"v":" end"}`, `{"p":"/message/end_turn","o":"replace","v":true}`, `[DONE]`),
		"openai_chunks": sse(
			`{"id":"x","object":"chat.completion.chunk","created":7,"model":"up","conversation_id":"conv-1","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
			`{"id":"x","choices":[{"index":0,"delta":{"content":"he"},"finish_reason":null}],"sentinel":{"event":"artifact","kind":"k"}}`,
			`{"id":"x","choices":[{"index":0,"delta":{"content":"llo"},"finish_reason":null}]}`,
			`{"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, `[DONE]`),
		"openai_chunks_analysis": sse(
			`{"conversation_id":"conv-1","choices":[{"index":0,"channel":"analysis","delta":{"content":"hmm"},"finish_reason":null}]}`,
			`{"choices":[{"index":0,"channel":"final","delta":{"content":"ok"},"finish_reason":null}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, `[DONE]`),
		"openai_chunks_length": sse(
			`{"conversation_id":"conv-1","message":{"id":"m9","author":{"role":"assistant"}},"choices":[{"index":0,"delta":{"content":"part"},"finish_reason":null}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`, `[DONE]`),
		"max_tokens": sse(
			fullFrame("m1", "", "partial", "null", `,"finish_details":{"type":"max_tokens"}`), `[DONE]`),
		"tool_and_signals": sse(
			`{"type":"server_ste_metadata","metadata":{"tool_invoked":true,"tool_name":"python","turn_use_case":"code","turn_exchange_id":"abc"}}`,
			`{"conversation_id":"conv-1","message":{"id":"tool1","author":{"role":"tool","name":"python"},"recipient":"all","content":{"content_type":"execution_output","text":"saved"},"metadata":{"aggregate_result":{"code":"open('x')"}}}}`,
			`{"conversation_id":"conv-1","message":{"id":"ci","author":{"role":"assistant"},"recipient":"code_interpreter","content":{"content_type":"code","text":"1"},"metadata":{}}}`,
			fullFrame("m1", "final", "no file", "true", ""), `[DONE]`),
		"message_sentinel": sse(
			`{"conversation_id":"conv-1","message":{"id":"m1","author":{"role":"assistant","metadata":{"nested":{"event":"custom","n":1}}},"recipient":"all","content":{"content_type":"text","parts":["hi"]},"end_turn":true,"metadata":{"message_type":"next"}}}`, `[DONE]`),
		"concatenated_and_noise": "\r\n: comment\n" +
			"data: " + fullFrame("m1", "", "x", "null", "") + "data: " + fullFrame("m1", "", "xy", "null", "") + "\r\n\r\n" +
			"data: not json\n\ndata: 42\n\ndata: {\"unrelated\":true}\n\n" + sse(fullFrame("m1", "", "xyz", "true", ""), `[DONE]`),
		"eof_without_done": "data: " + fullFrame("m1", "", "cut", "null", ""),
		"upstream_error":   sse(`{"message":null,"error":"boom"}`, `[DONE]`),
		"source_marker": sse(
			fullFrame("m1", "", "a", "null", ""), fullFrame("m1", "", "a【", "null", ""),
			fullFrame("m1", "", "a【1】", "null", ""), fullFrame("m1", "", "a【1】b", "true", ""), `[DONE]`),
		"other_conversation": sse(
			fullFrame("m1", "", "mine", "null", ""),
			strings.Replace(fullFrame("m2", "", "theirs", "null", ""), "conv-1", "conv-2", 1),
			fullFrame("m1", "", "mine!", "true", ""), `[DONE]`),
	}
}

func runGolden(body string, stream, suppress bool) goldenRecord {
	response := &http.Response{Body: io.NopCloser(strings.NewReader(body))}
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	r := HandlerDetailedWithOptions(c, response, nil, nil, "req", chatGPTRequestForTest(), stream, "test-model", HandlerDetailedOptions{SuppressOutput: suppress})
	rec := goldenRecord{
		Output: writer.Body.String(), Text: r.Text, Thinking: r.ThinkingText,
		ConversationID: r.ConversationID, ParentMessageID: r.ParentMessageID,
		StopSent: r.StopSent, Continue: r.Continue, Sentinel: r.Sentinel,
		Sandbox: r.SandboxArtifacts, PDF: r.PDFArtifacts, Images: r.GeneratedImageIDs,
	}
	for _, s := range r.ArtifactSignals { // 信号顺序依赖 map 遍历，排序后比较
		rec.Signals = append(rec.Signals, string(s.Type)+"="+s.Value+"@"+s.Source)
	}
	sort.Strings(rec.Signals)
	return rec
}

func TestStreamGolden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	modes := map[string][2]bool{"stream": {true, false}, "nonstream": {false, false}, "suppressed": {true, true}}
	for name, body := range goldenFixtures() {
		for mode, flags := range modes {
			t.Run(name+"/"+mode, func(t *testing.T) {
				got, err := json.MarshalIndent(runGolden(body, flags[0], flags[1]), "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join("testdata", "stream", name+"."+mode+".golden")
				if *updateGolden {
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
						t.Fatal(err)
					}
					return
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				// 兼容 Windows checkout 的 CRLF
				if strings.ReplaceAll(string(want), "\r\n", "\n") != string(got)+"\n" {
					t.Fatalf("golden mismatch\n got: %s\nwant: %s", got, want)
				}
			})
		}
	}
}

func deltaStream(n int) string {
	var b strings.Builder
	b.WriteString(sse(`{"v":` + fullFrame("m1", "final", "", "null", "") + `}`))
	for i := 0; i < n; i++ {
		b.WriteString(`data: {"v":" token"}` + "\n\n")
	}
	b.WriteString(sse(`{"p":"/message/end_turn","o":"replace","v":true}`, `[DONE]`))
	return b.String()
}

func benchStream(b *testing.B, body string, suppress bool) {
	gin.SetMode(gin.TestMode)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		runGolden(body, true, suppress)
	}
}

func BenchmarkStreamDeltas500(b *testing.B)  { benchStream(b, deltaStream(500), false) }
func BenchmarkStreamDeltas4000(b *testing.B) { benchStream(b, deltaStream(4000), false) }
