package platform

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestInProcessEngineDispatch(t *testing.T) {
	app := &App{engine: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer example-key" {
			t.Errorf("authorization: %q", got)
		}
		if r.URL.Path != "/v1/models" {
			t.Errorf("path: %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"demo-model"}]}`)
	})}
	res, err := app.upstream(context.Background(), ProviderConfig{URL: "http://engine.internal", ServiceKey: "example-key"}, "GET", "/v1/models", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || !strings.Contains(string(body), "demo-model") {
		t.Fatalf("status=%d body=%s", res.StatusCode, body)
	}
}

func TestInProcessEngineError(t *testing.T) {
	app := &App{engine: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no account", http.StatusUnauthorized) })}
	res, err := app.upstream(context.Background(), ProviderConfig{URL: "http://engine.internal", ServiceKey: "example-key"}, "GET", "/v1/models", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("status: %d", res.StatusCode)
	}
}

func TestInProcessEngineStreamsBeforeCompletion(t *testing.T) {
	started := make(chan struct{})
	finish := make(chan struct{})
	app := &App{engine: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		close(started)
		_, _ = io.WriteString(w, "data: first\\n\\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-finish
		_, _ = io.WriteString(w, "data: [DONE]\\n\\n")
	})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	response, err := app.upstream(ctx, ProviderConfig{URL: "http://engine.internal", ServiceKey: "example-key"}, "POST", "/v1/chat/completions", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	<-started
	prefix := make([]byte, len("data: first\\n\\n"))
	if _, err := io.ReadFull(response.Body, prefix); err != nil {
		t.Fatal(err)
	}
	if string(prefix) != "data: first\\n\\n" {
		t.Fatalf("received %q", prefix)
	}
	close(finish)
	remainder, _ := io.ReadAll(response.Body)
	if string(remainder) != "data: [DONE]\\n\\n" {
		t.Fatalf("remainder %q", remainder)
	}
}
