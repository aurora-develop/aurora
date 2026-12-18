package turnstile

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

// TestSolveCapturedChallenge 用 2026-12-18 chatgpt.com HAR 里真实的
// requirements token + turnstile dx 跑一遍 VM,确保新版 dx 程序仍然可解析执行。
//
// 注意: 最终 token 字节长度取决于真实浏览器的 window/navigator 快照,
// 这里只断言"能解出结构合法的 base64 结果",不比对字节。
func TestSolveCapturedChallenge(t *testing.T) {
	dx, err := os.ReadFile("testdata/har_dx_20261218.b64")
	if err != nil {
		t.Fatalf("read dx fixture: %v", err)
	}
	key, err := os.ReadFile("testdata/har_reqtoken_20261218.b64")
	if err != nil {
		t.Fatalf("read requirements token fixture: %v", err)
	}

	token, err := SolveDX(strings.TrimSpace(string(key)), strings.TrimSpace(string(dx)))
	if err != nil {
		t.Fatalf("SolveDX returned error: %v", err)
	}
	if token == "" {
		t.Fatal("SolveDX returned empty token")
	}
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("token is not valid base64: %v", err)
	}
	if len(raw) < 400 {
		t.Fatalf("token payload too short: %d bytes", len(raw))
	}
}
