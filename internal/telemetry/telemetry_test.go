package telemetry

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClientSessionHeaderShape(t *testing.T) {
	s := NewClientSession()
	value := s.HeaderValue()
	if value == "" {
		t.Fatal("empty client session header")
	}
	var decoded struct {
		ID      string `json:"client_session_id"`
		StartTS int64  `json:"client_session_start_ts"`
	}
	if err := json.Unmarshal([]byte(value), &decoded); err != nil {
		t.Fatalf("header is not valid json: %v", err)
	}
	if decoded.ID != s.ID || decoded.StartTS != s.StartTS {
		t.Fatalf("header mismatch: %+v vs %+v", decoded, s)
	}
	if !strings.HasPrefix(value, `{"client_session_id":"`) {
		t.Fatalf("unexpected key order: %s", value)
	}
}

func TestIntakeEventFields(t *testing.T) {
	e := NewIntakeEvent("permission_query", "start", "Precise location diagnostics", "user-abc")
	line := e.NDJSON()
	if !strings.HasSuffix(line, "\n") {
		t.Fatal("intake line must end with newline")
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &raw); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if raw["version"] != "26.1217.91730" {
		t.Fatalf("version = %#v", raw["version"])
	}
	if raw["web_frontend"] != "codex_webview" || raw["codex_build_flavor"] != "prod" {
		t.Fatalf("codex fields wrong: %#v", raw)
	}
	usr, _ := raw["usr"].(map[string]any)
	if usr["user_id"] != "user-abc" || usr["auth_method"] != "chatgpt" {
		t.Fatalf("usr = %#v", usr)
	}
}

func TestIntakeAndRUMURLs(t *testing.T) {
	intake := IntakeURL("https://chatgpt.com", "req-1")
	if !strings.HasPrefix(intake, "https://chatgpt.com/ces/v1/telemetry/intake?ddforward=") {
		t.Fatalf("intake url = %s", intake)
	}
	if !strings.Contains(intake, "dd-api-key") {
		t.Fatalf("intake url missing api key: %s", intake)
	}
	rum := RUMURL("https://chatgpt.com", "req-2")
	if !strings.HasPrefix(rum, "https://chatgpt.com/awe/api/v2/rum?") {
		t.Fatalf("rum url = %s", rum)
	}
	if !strings.Contains(rum, "ddsource=browser") || !strings.Contains(rum, "dd-request-id=req-2") {
		t.Fatalf("rum url params wrong: %s", rum)
	}
}

func TestStatscBody(t *testing.T) {
	body := StatscBody([]Counter{{
		Namespace: "default",
		Metric:    "conversation.milestone.finished",
		Tags:      StatscTags(map[string]string{"model_slug": "auto"}),
		Value:     1,
	}})
	var raw struct {
		Counters []map[string]any `json:"counters"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("invalid statsc body: %v", err)
	}
	if len(raw.Counters) != 1 {
		t.Fatalf("counters = %#v", raw.Counters)
	}
	tags, _ := raw.Counters[0]["tags"].(map[string]any)
	if tags["web_frontend"] != "codex_webview" || tags["model_slug"] != "auto" {
		t.Fatalf("tags = %#v", tags)
	}
}
