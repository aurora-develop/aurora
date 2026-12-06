package platform

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

func (a *App) upstream(ctx context.Context, p ProviderConfig, method, path, ctype string, body io.Reader) (*http.Response, error) {
	base, err := url.Parse(p.URL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || base.Path != "" && base.Path != "/" {
		return nil, errors.New("invalid configured provider endpoint")
	}
	if base.Scheme != "https" && base.Scheme != "http" {
		return nil, errors.New("invalid provider scheme")
	}
	endpoint := strings.TrimRight(base.String(), "/") + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.ServiceKey)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("Accept", "application/json,text/event-stream,audio/mpeg,image/png,application/octet-stream")
	if base.Host == "engine.internal" {
		if a.engine == nil {
			return nil, errors.New("internal engine is not initialized")
		}
		// Direct in-process dispatch on the original Go engine router.
		// A pipe keeps server-sent events streaming instead of buffering the whole response.
		req.URL.Scheme = ""
		req.URL.Host = ""
		req.Host = "engine.internal"
		reader, writer := io.Pipe()
		rw := &embeddedWriter{header: make(http.Header), pipe: writer, ready: make(chan struct{}), context: req.Context()}
		go func() {
			defer writer.Close()
			defer rw.ensureHeader()
			a.engine.ServeHTTP(rw, req)
		}()
		select {
		case <-rw.ready:
			return &http.Response{StatusCode: rw.status, Status: http.StatusText(rw.status), Header: rw.header.Clone(), Body: reader, Request: req}, nil
		case <-ctx.Done():
			_ = reader.CloseWithError(ctx.Err())
			return nil, ctx.Err()
		}
	}
	return a.http.Do(req)
}
func (a *App) proxyModelList(w http.ResponseWriter, r *http.Request, p ProviderConfig) {
	res, err := a.upstream(r.Context(), p, "GET", "/v1/models", "", nil)
	if err != nil {
		bad(w, 502, "ارتباط با سرویس مدل برقرار نشد.")
		return
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		bad(w, 502, fmt.Sprintf("سرویس مدل پاسخ HTTP %d داد.", res.StatusCode))
		return
	}
	var decoded Resp
	if err = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&decoded); err != nil {
		bad(w, 502, "فهرست مدل‌ها معتبر نیست.")
		return
	}
	if _, ok := decoded["data"].([]any); !ok {
		bad(w, 502, "فهرست مدل‌ها در پاسخ نیست.")
		return
	}
	send(w, 200, decoded)
}
func parseOutput(raw []byte) (string, string, error) {
	var body struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error any `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", "", err
	}
	if body.Error != nil {
		return "", "", errors.New("model returned an error")
	}
	if len(body.Choices) == 0 {
		return "", "", errors.New("empty completion")
	}
	msg, ok := body.Choices[0].Message.Content.(string)
	if !ok {
		return "", "", errors.New("non-text response")
	}
	return msg, body.Model, nil
}
func (a *App) generate(ctx context.Context, p ProviderConfig, history []Resp, model, effort string, onDelta func(string)) (string, string, error) {
	if p.URL == "" {
		last := ""
		if len(history) > 0 {
			last = stringVal(history[len(history)-1]["content"])
		}
		answer := "پیام شما دریافت شد: «" + last + "»\n\nاین حساب نمایشی است؛ برای پاسخ واقعی یک سرویس مدل متصل کنید."
		if onDelta != nil {
			onDelta(answer)
		}
		return answer, "demo", nil
	}
	payload := Resp{"model": model, "messages": history, "stream": onDelta != nil}
	if effort != "" && effort != "instant" {
		payload["reasoning_effort"] = effort
	}
	raw, _ := json.Marshal(payload)
	res, err := a.upstream(ctx, p, "POST", "/v1/chat/completions", "application/json", bytes.NewReader(raw))
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", "", fmt.Errorf("model HTTP %d", res.StatusCode)
	}
	if !strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
		raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
		if err != nil {
			return "", "", err
		}
		answer, resolved, err := parseOutput(raw)
		if err == nil && onDelta != nil {
			onDelta(answer)
		}
		return answer, resolved, err
	}
	scanner := bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2<<20)
	var result strings.Builder
	resolved := model
	complete := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if raw == "[DONE]" {
			complete = true
			break
		}
		var event struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content any `json:"content"`
				} `json:"delta"`
				FinishReason any `json:"finish_reason"`
			} `json:"choices"`
			Error any `json:"error"`
		}
		if json.Unmarshal([]byte(raw), &event) != nil {
			continue
		}
		if event.Error != nil {
			return "", "", errors.New("provider streaming error")
		}
		if event.Model != "" {
			resolved = event.Model
		}
		for _, choice := range event.Choices {
			if text, ok := choice.Delta.Content.(string); ok && text != "" {
				result.WriteString(text)
				if result.Len() > 1000000 {
					return "", "", errors.New("model output too long")
				}
				onDelta(text)
			}
			if choice.FinishReason != nil {
				complete = true
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", "", err
	}
	if !complete && result.Len() == 0 {
		return "", "", errors.New("empty model stream")
	}
	return result.String(), resolved, nil
}
func (a *App) toolRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("account")
	op := r.PathValue("operation")
	routes := map[string]string{"chat": "/v1/chat/completions", "responses": "/v1/responses", "image": "/v1/images/generations", "edit": "/v1/images/edits", "variation": "/v1/images/edits", "speech": "/v1/audio/speech", "transcriptions": "/v1/audio/transcriptions", "translations": "/v1/audio/translations", "files": "/v1/files"}
	if op == "websocket" {
		send(w, 200, Resp{"available": false, "connectionEstablished": false, "message": "پروتکل WebSocket عمومی و قابل اتکا برای این اتصال پیکربندی نشده است."})
		return
	}
	path, ok := routes[op]
	if !ok {
		bad(w, 404, "عملیات شناخته نشده است.")
		return
	}
	if id == "demo" {
		if op == "chat" {
			var body Resp
			if !readJSON(w, r, 2<<20, &body) {
				return
			}
			send(w, 200, Resp{"object": "chat.completion", "model": "demo", "choices": []Resp{{"message": Resp{"role": "assistant", "content": "این یک حساب نمایشی است. برای پاسخ واقعی حساب مدل وصل کنید."}}}})
			return
		}
		bad(w, 501, "این ابزار در حساب نمایشی فعال نیست.")
		return
	}
	p, connected := a.ownedProvider(r.Context(), owner(r), id)
	if !connected {
		bad(w, 404, "حساب متصل در دسترس نیست.")
		return
	}
	multipart := strIn(op, "edit", "variation", "transcriptions", "translations", "files")
	contentType := "application/json"
	limit := int64(2 << 20)
	if multipart {
		contentType = r.Header.Get("Content-Type")
		if !strings.HasPrefix(contentType, "multipart/form-data;") {
			bad(w, 400, "multipart/form-data لازم است.")
			return
		}
		limit = 55 << 20
	}
	reader := http.MaxBytesReader(w, r.Body, limit)
	res, err := a.upstream(r.Context(), p, "POST", path, contentType, reader)
	if err != nil {
		bad(w, 502, "ارتباط با سرویس مدل برقرار نشد.")
		return
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		bad(w, 502, fmt.Sprintf("درخواست توسط سرویس با HTTP %d رد شد.", res.StatusCode))
		return
	}
	ctype := res.Header.Get("Content-Type")
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	if !strIn(strings.Split(ctype, ";")[0], "application/json", "audio/mpeg", "audio/wav", "audio/ogg", "audio/mp3", "audio/opus", "image/png", "image/jpeg", "text/plain", "application/octet-stream") {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, 65<<20))
}

// embeddedWriter adapts the already-initialized engine into the platform's streaming HTTP client.
// This is an in-process Go interface, not a local reverse proxy or an additional backend.
type embeddedWriter struct {
	header  http.Header
	pipe    *io.PipeWriter
	context context.Context
	status  int
	ready   chan struct{}
	once    sync.Once
}

func (w *embeddedWriter) Header() http.Header { return w.header }
func (w *embeddedWriter) ensureHeader()       { w.WriteHeader(http.StatusOK) }
func (w *embeddedWriter) WriteHeader(status int) {
	w.once.Do(func() { w.status = status; close(w.ready) })
}
func (w *embeddedWriter) Write(p []byte) (int, error) { w.ensureHeader(); return w.pipe.Write(p) }
func (w *embeddedWriter) Flush()                      { w.ensureHeader() }
func (w *embeddedWriter) CloseNotify() <-chan bool {
	ch := make(chan bool, 1)
	go func() { <-w.context.Done(); ch <- true }()
	return ch
}
