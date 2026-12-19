package chatgpt

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"aurora/httpclient"

	"github.com/gin-gonic/gin"
)

// countingClient 对每个请求返回固定响应，可并发使用。
type countingClient struct {
	fakeAuroraClient
	status int
	body   string
	calls  atomic.Int32
}

func (c *countingClient) Request(httpclient.HttpMethod, string, httpclient.AuroraHeaders, []*http.Cookie, io.Reader) (*http.Response, error) {
	c.calls.Add(1)
	return &http.Response{StatusCode: c.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(c.body))}, nil
}

func readTurn(client httpclient.AuroraHttpClient, body string) HandlerResult {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	response := &http.Response{Body: io.NopCloser(strings.NewReader(body))}
	return HandlerDetailedWithOptions(c, response, client, nil, "req", chatGPTRequestForTest(), false, "m", HandlerDetailedOptions{})
}

func citedFrame(text, url string, start, end string, endTurn string) string {
	return fullFrame("m1", "", text, endTurn, `,"citations":[{"start_ix":`+start+`,"end_ix":`+end+`,"metadata":{"url":"`+url+`","title":"T"}}]`)
}

func TestCitationsExpandAndLookUpSourceOnce(t *testing.T) {
	const url = "https://cite-once.test/a"
	client := &countingClient{status: 200, body: `{"attribution":"Site"}`}
	result := readTurn(client, sse(
		citedFrame("你好【1】", url, "2", "5", "null"),
		citedFrame("你好【1】 end", url, "2", "5", "true"), `[DONE]`))
	if want := `你好 ([Site](` + url + ` "T")) end`; result.Text != want {
		t.Fatalf("text = %q, want %q", result.Text, want)
	}
	if n := client.calls.Load(); n != 1 {
		t.Fatalf("attribution lookups = %d, want 1", n)
	}
}

func TestCitationFailuresAreNotRetriedPerFrame(t *testing.T) {
	client := &countingClient{status: 500, body: `oops`}
	readTurn(client, sse(
		citedFrame("a【1】", "https://cite-fail.test/a", "1", "4", "null"),
		citedFrame("a【1】b", "https://cite-fail.test/a", "1", "4", "null"),
		citedFrame("a【1】bc", "https://cite-fail.test/a", "1", "4", "true"), `[DONE]`))
	if n := client.calls.Load(); n != 1 {
		t.Fatalf("attribution lookups = %d, want 1", n)
	}
}

func TestMalformedFramesDoNotPanic(t *testing.T) {
	for name, frame := range map[string]string{
		"citation out of range": citedFrame("ab", "https://x.test", "1", "99", "true"),
		"citation bad url":      citedFrame("ab", "%zz://", "0", "1", "true"),
		"empty parts patch":     `{"v":{"message":{"id":"m1","author":{"role":"assistant"},"content":{"content_type":"text","parts":[]}}}}` + "\n\ndata: " + `{"v":"x"}`,
		"multimodal text part":  `{"conversation_id":"c","message":{"id":"m1","author":{"role":"assistant"},"recipient":"all","content":{"content_type":"multimodal_text","parts":["plain",{"asset_pointer":"no-scheme"}]},"end_turn":true,"metadata":{"message_type":"next"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			readTurn(&countingClient{status: 200, body: `{}`}, sse(frame, `[DONE]`))
		})
	}
}

func TestAttributionCacheIsConcurrencySafe(t *testing.T) {
	client := &countingClient{status: 200, body: `{"attribution":"Site"}`}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			url := "https://concurrent.test/" + string(rune('a'+i))
			readTurn(client, sse(citedFrame("a【1】", url, "1", "4", "true"), `[DONE]`))
		})
	}
	wg.Wait()
}

func TestCookieBootstrapRunsOncePerClient(t *testing.T) {
	client := &countingClient{status: 200, body: "ok"}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { ensureBootstrapped(client, nil) })
	}
	wg.Wait()
	if n := client.calls.Load(); n != 3 {
		t.Fatalf("bootstrap requests = %d, want 3 (one pass)", n)
	}
}
