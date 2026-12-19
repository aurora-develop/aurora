package sseparser

import (
	"encoding/json"
	"strings"
)

const doneMarker = "[DONE]"

// Frame 是一个已解码的 SSE data 载荷。
//
// 流处理的每个阶段（产物识别、handoff 判断、消息解析）都消费同一份 Raw，
// 整条流水线对每个载荷只做一次 JSON 解码。
type Frame struct {
	Payload string                 // 原始载荷文本
	Raw     map[string]interface{} // 载荷不是 JSON 对象时为 nil
	Done    bool                   // [DONE] 终止标记
}

// Line 是一行 SSE 文本的解析结果。
type Line struct {
	Event    string
	HasEvent bool
	Frames   []Frame
}

// ParseLine 解析一行 SSE 文本，同时给出 event 名称与 data 帧。
func ParseLine(line string) Line {
	var out Line
	for part := range strings.SplitSeq(line, "\n") {
		part = strings.TrimSpace(part)
		if payload, ok := strings.CutPrefix(part, "data:"); ok {
			out.Frames = appendFrames(out.Frames, strings.TrimSpace(payload))
		} else if name, ok := strings.CutPrefix(part, "event:"); ok && !out.HasEvent {
			out.Event, out.HasEvent = strings.TrimSpace(name), true
		}
	}
	return out
}

func appendFrames(frames []Frame, payload string) []Frame {
	// 绝大多数 data 行恰好是一个 JSON 对象，直接解码；
	// 只有拼接载荷 / 非对象 / [DONE] 才走逐个切分的慢路径。
	if strings.HasPrefix(payload, "{") {
		if raw, ok := decodeObject(payload); ok {
			return append(frames, Frame{Payload: payload, Raw: raw})
		}
	}
	for _, item := range SplitDataPayloads(payload) {
		if strings.HasPrefix(item, doneMarker) {
			frames = append(frames, Frame{Payload: item, Done: true})
			continue
		}
		raw, _ := decodeObject(item)
		frames = append(frames, Frame{Payload: item, Raw: raw})
	}
	return frames
}

func decodeObject(payload string) (map[string]interface{}, bool) {
	var raw map[string]interface{}
	if err := json.Unmarshal([]byte(payload), &raw); err != nil {
		return nil, false
	}
	return raw, true
}

// HasAnyKey 判断对象是否含有给定键之一。
// 与 encoding/json 的结构体匹配规则一致，忽略大小写。
func HasAnyKey(raw map[string]interface{}, keys ...string) bool {
	for _, key := range keys {
		if _, ok := raw[key]; ok {
			return true
		}
	}
	for name := range raw {
		for _, key := range keys {
			if strings.EqualFold(name, key) {
				return true
			}
		}
	}
	return false
}

// TextBuffer 是追加式文本缓冲，把逐 token 的 s += delta 从 O(n²) 降为均摊 O(n)。
//
// Append 返回的字符串共享底层内存，因此后续对同一文本的相等/前缀比较
// 会命中运行时的指针相等短路，不再逐字节比较全文。
type TextBuffer struct {
	b *strings.Builder
}

// Append 返回 current+delta。current 不是本缓冲上次的产物时（例如上游整段重写）自动重建。
func (t *TextBuffer) Append(current, delta string) string {
	if t.b == nil || t.b.Len() != len(current) || t.b.String() != current {
		t.b = &strings.Builder{}
		t.b.WriteString(current)
	}
	t.b.WriteString(delta)
	return t.b.String()
}
