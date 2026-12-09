package webapp

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRootServesIndexWithoutRedirect(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET / status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "" {
		t.Fatalf("GET / unexpectedly redirected to %q", got)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("unexpected content type: %q", rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "<div id=\"root\">") {
		t.Fatal("index.html was not served")
	}
}

func TestHandlerIndexHTMLDoesNotRedirect(t *testing.T) {
	req := httptest.NewRequest("GET", "/index.html", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Location") != "" {
		t.Fatalf("GET /index.html status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestHandlerDeepLinkServesIndex(t *testing.T) {
	req := httptest.NewRequest("GET", "/conversations/example", nil)
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<div id=\"root\">") {
		t.Fatalf("SPA fallback failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
