package accounts

import (
	"testing"
)

func TestAccountTypeStrings(t *testing.T) {
	if TypeNoAuth.String() != "noauth" {
		t.Errorf("TypeNoAuth = %q, want %q", TypeNoAuth.String(), "noauth")
	}
	if TypeFree.String() != "free" {
		t.Errorf("TypeFree = %q, want %q", TypeFree.String(), "free")
	}
	if TypePUID.String() != "puid" {
		t.Errorf("TypePUID = %q, want %q", TypePUID.String(), "puid")
	}
}

func TestAccountStatusStrings(t *testing.T) {
	if StatusActive.String() != "active" {
		t.Errorf("StatusActive = %q, want %q", StatusActive.String(), "active")
	}
}

// TestResolveTLSProfileUsesLatestChrome 保证默认通道用 tls-client v1.18.1
// 内置的最新 Chrome 画像 (chrome_154),旧画像名自动升级。
func TestResolveTLSProfileUsesLatestChrome(t *testing.T) {
	cases := map[string]string{
		"":               "154",
		"chrome":         "154",
		"chrome_latest":  "154",
		"chrome_150":     "154", // 旧画像名 → 升级
		"chrome_154":     "154",
		"chrome_152":     "152",
		"unknown_brand":  "154",
		"CHROME_154":     "154", // 大小写无关
	}
	for name, want := range cases {
		got := resolveTLSProfile(name)
		if version := got.GetClientHelloId().Version; version != want {
			t.Errorf("resolveTLSProfile(%q) = chrome_%s, want chrome_%s", name, version, want)
		}
	}
	if version := resolveTLSProfile("safari_16_0").GetClientHelloId().Version; version != "16.0" {
		t.Errorf("safari_16_0 profile version = %q, want 16.0", version)
	}
}
