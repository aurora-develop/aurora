// Package telemetry 复刻 chatgpt.com (Codex WebView) 前端遥测。
//
// 覆盖 2026-12-18 HAR 里的四类上报:
//
//	1. oai-client-session 请求头        → ClientSession.Header()
//	2. POST /ces/v1/telemetry/intake    → IntakeEvent + IntakeURL
//	3. POST /ces/statsc/flush           → Counter + StatscBody
//	4. POST /awe/api/v2/rum             → RUMEvent + RUMURL
//
// 所有字段名/取值都按抓包原样,时间戳单位毫秒。
package telemetry

import (
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"

	"aurora/internal/browserfp"
	"aurora/util"
)

// DataDog 常量来自抓包 (application id / client token / sdk 版本)。
const (
	DatadogAPIKey       = "pub1f79f8ac903a5872ae5f53026d20a77c"
	DatadogApplication  = "593ecf44-d973-46cd-8609-3d5a15fe4e9e"
	DatadogSDKVersion   = "7.9.0"
	DatadogSDKName      = "rum"
	DatadogFormatVer    = 2
	IntakeLoggerName    = "turn-analytics"
	IntakeServiceName   = browserfp.ServiceName
	StatsigEndpointPath = "/ces/v1/rgstr"
)

// ClientSession 对应前端 localStorage 的 client_session_id + 起始时间戳,
// 序列化后写进 oai-client-session 请求头。
type ClientSession struct {
	ID      string `json:"client_session_id"`
	StartTS int64  `json:"client_session_start_ts"`
}

// NewClientSession 生成一个新会话。
func NewClientSession() *ClientSession {
	return &ClientSession{ID: uuid.NewString(), StartTS: time.Now().UnixMilli()}
}

var defaultSession = NewClientSession()

// Default 返回进程级单例会话 (与浏览器一个页面一个会话等价)。
func Default() *ClientSession { return defaultSession }

// HeaderValue 返回请求头值,形如
// {"client_session_id":"287b4898-...","client_session_start_ts":1797611912412}。
func (s *ClientSession) HeaderValue() string {
	if s == nil {
		return ""
	}
	b, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(b)
}

// SinceStartMS 返回会话已持续毫秒 (对齐 session_start_ts 语义)。
func (s *ClientSession) SinceStartMS() int64 {
	if s == nil {
		return 0
	}
	return time.Now().UnixMilli() - s.StartTS
}

// ─── /ces/v1/telemetry/intake ───────────────────────────────────────────────

// IntakeEvent 是 turn-analytics 的日志行 (NDJSON,一行一个事件)。
type IntakeEvent struct {
	Kind       string         `json:"kind"`
	Phase      string         `json:"phase,omitempty"`
	Permission any            `json:"permission"`
	Reason     any            `json:"reason"`
	ObservedAt int64          `json:"observedAt"`
	Oai        map[string]any `json:"oai"`
	Message    string         `json:"message"`
	Status     string         `json:"status"`
	Date       int64          `json:"date"`
	Logger     map[string]any `json:"logger"`
	Source     string         `json:"source"`
	Service    string         `json:"service"`
	Env        string         `json:"env"`
	Version    string         `json:"version"`
	WebFront   string         `json:"web_frontend"`
	CodexWin   string         `json:"codex_window_type"`
	CodexBuild string         `json:"codex_build_flavor"`
	Track      string         `json:"track"`
	Usr        map[string]any `json:"usr"`
}

// NewIntakeEvent 构造一条日志行。userID 为空时 usr 段省略 auth_method。
func NewIntakeEvent(kind, phase, message, userID string) *IntakeEvent {
	now := time.Now().UnixMilli()
	usr := map[string]any{"auth_method": "chatgpt"}
	if userID == "" {
		usr["auth_method"] = "anonymous"
	} else {
		usr["user_id"] = userID
	}
	return &IntakeEvent{
		Kind:       kind,
		Phase:      phase,
		ObservedAt: now,
		Oai:        map[string]any{"skip_upstream": true},
		Message:    message,
		Status:     "info",
		Date:       now,
		Logger:     map[string]any{"name": IntakeLoggerName},
		Source:     "browser",
		Service:    IntakeServiceName,
		Env:        browserfp.EnvName,
		Version:    browserfp.AppVersion,
		WebFront:   browserfp.WebFrontend,
		CodexWin:   "browser",
		CodexBuild: "prod",
		Track:      browserfp.DeploymentTrack,
		Usr:        usr,
	}
}

// NDJSON 把事件序列化为一行 NDJSON (含结尾换行)。
func (e *IntakeEvent) NDJSON() string {
	b, err := json.Marshal(e)
	if err != nil {
		return ""
	}
	return string(b) + "\n"
}

// IntakeURL 构造 intake 的完整 URL (ddforward 里的 api key 与请求头 x-request-id 一一对应)。
func IntakeURL(baseURL, requestID string) string {
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	if requestID == "" {
		requestID = uuid.NewString()
	}
	forward := fmt.Sprintf(
		"/api/v2/logs?ddsource=browser&dd-api-key=%s&dd-evp-origin=browser&dd-request-id=%s",
		DatadogAPIKey, requestID,
	)
	return baseURL + "/ces/v1/telemetry/intake?ddforward=" + url.QueryEscape(forward)
}

// ─── /ces/statsc/flush ─────────────────────────────────────────────────────

// Counter 是 statsc 计数器条目。
type Counter struct {
	Namespace string            `json:"namespace"`
	Metric    string            `json:"metric"`
	Tags      map[string]string `json:"tags"`
	Value     int               `json:"value"`
}

// StatscTags 返回抓包里出现的那一组公共 tag。
func StatscTags(extra map[string]string) map[string]string {
	tags := map[string]string{
		"web_frontend":          browserfp.WebFrontend,
		"codex_window_type":     "browser",
		"codex_build_flavor":    "prod",
		"user_agent_app_version": browserfp.AppVersion,
		"system_name":           "web",
		"deployment_track":      browserfp.DeploymentTrack,
	}
	for k, v := range extra {
		tags[k] = v
	}
	return tags
}

// StatscBody 构造 /ces/statsc/flush 请求体。
func StatscBody(counters []Counter) []byte {
	payload := map[string]any{"counters": counters}
	b, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"counters":[]}`)
	}
	return b
}

// ─── /awe/api/v2/rum ───────────────────────────────────────────────────────

// RUMEvent 是 Datadog RUM 事件 (最小可用形态,字段对齐抓包)。
type RUMEvent struct {
	Type        string         `json:"type"`
	DD          map[string]any `json:"_dd"`
	Application map[string]any `json:"application"`
	Date        int64          `json:"date"`
	Source      string         `json:"source"`
	View        map[string]any `json:"view"`
	Session     map[string]any `json:"session"`
	Connectivity map[string]any `json:"connectivity"`
	Tab         map[string]any `json:"tab"`
	Context     map[string]any `json:"context"`
	Usr         map[string]any `json:"usr,omitempty"`
	Service     string         `json:"service"`
	Version     string         `json:"version"`
	DDTags      string         `json:"ddtags"`
	Error       map[string]any `json:"error,omitempty"`
}

// NewRUMEvent 构造一条 RUM 事件。
// eventType 取 "action" / "error" / "view" / "resource" 等。
// sessionID/tabID/viewID 建议由调用方复用 ClientSession.ID 派生,保持同一页面一致。
func NewRUMEvent(eventType, sessionID, tabID, viewID, pageLoadID, anonymousID, userAgent string) *RUMEvent {
	if sessionID == "" {
		sessionID = uuid.NewString()
	}
	if tabID == "" {
		tabID = uuid.NewString()
	}
	if viewID == "" {
		viewID = uuid.NewString()
	}
	if pageLoadID == "" {
		pageLoadID = uuid.NewString()
	}
	now := time.Now().UnixMilli()
	return &RUMEvent{
		Type: eventType,
		DD: map[string]any{
			"format_version": DatadogFormatVer,
			"drift":          0,
			"configuration": map[string]any{
				"session_sample_rate":        1,
				"session_replay_sample_rate": 0,
				"profiling_sample_rate":      0,
				"trace_sample_rate":          100,
			},
			"sdk_name": DatadogSDKName,
		},
		Application: map[string]any{"id": DatadogApplication},
		Date:        now,
		Source:      "browser",
		View: map[string]any{
			"in_foreground": true,
			"url":           "https://chatgpt.com/",
			"referrer":      "",
			"id":            viewID,
		},
		Session: map[string]any{"id": sessionID, "type": "user"},
		Connectivity: map[string]any{"status": "connected", "effective_type": "4g"},
		Tab:          map[string]any{"id": tabID},
		Context: map[string]any{
			"deployment":      "public",
			"web_deployment":  browserfp.WebDeployment,
			"client_version":  browserfp.DefaultBuildID,
			"track":           browserfp.DeploymentTrack,
			"page_load_id":    pageLoadID,
			"locale":          "zh-CN",
			"user_agent":      userAgent,
		},
		Usr:     map[string]any{"anonymous_id": anonymousID},
		Service: browserfp.ServiceName,
		Version: browserfp.DefaultBuildID,
		DDTags: fmt.Sprintf("sdk_version:%s,env:%s,service:%s,version:%s",
			DatadogSDKVersion, browserfp.EnvName, browserfp.ServiceName, browserfp.DefaultBuildID),
	}
}

// RUMURL 构造 RUM 上报地址 (dd-request-id 每次请求一个)。
func RUMURL(baseURL, requestID string) string {
	if baseURL == "" {
		baseURL = "https://chatgpt.com"
	}
	if requestID == "" {
		requestID = uuid.NewString()
	}
	q := url.Values{}
	q.Set("ddsource", "browser")
	q.Set("dd-api-key", DatadogAPIKey)
	q.Set("dd-evp-origin-version", DatadogSDKVersion)
	q.Set("dd-evp-origin", "browser")
	q.Set("dd-request-id", requestID)
	q.Set("batch_time", fmt.Sprintf("%d", time.Now().UnixMilli()))
	q.Set("_dd.api", "fetch")
	return baseURL + "/awe/api/v2/rum?" + q.Encode()
}

// RUMBody 把事件列表编码成 NDJSON (抓包里是逐行 JSON)。
func RUMBody(events []*RUMEvent) []byte {
	out := make([]byte, 0, 1024*len(events))
	for _, e := range events {
		b, err := json.Marshal(e)
		if err != nil {
			continue
		}
		out = append(out, b...)
		out = append(out, '\n')
	}
	return out
}

// DefaultUserAgent 方便调用方拿到 UA (RUM context 用)。
func DefaultUserAgent() string { return util.FixedUserAgent }
