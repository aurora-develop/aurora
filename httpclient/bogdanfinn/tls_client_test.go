package bogdanfinn

import (
	"aurora/httpclient"
	chatgpt_types "aurora/typings/chatgpt"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/joho/godotenv"
)

var BaseURL string

func init() {
	_ = godotenv.Load(".env")
	BaseURL = os.Getenv("BASE_URL")
	if BaseURL == "" {
		BaseURL = "https://chatgpt.com/backend-api"
	}
}
func TestTlsClient_Request(t *testing.T) {
	client := NewStdClient()
	userAgent := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.0.0 Safari/537.36"
	proxy := "http://127.0.0.1:7990"
	client.SetProxy(proxy)

	apiUrl := BaseURL + "/sentinel/chat-requirements"
	payload := strings.NewReader(`{"conversation_mode_kind":"primary_assistant"}`)
	header := make(httpclient.AuroraHeaders)
	header.Set("Content-Type", "application/json")
	header.Set("User-Agent", userAgent)
	header.Set("Accept", "*/*")
	header.Set("Oai-Language", "en-US")
	header.Set("Origin", "https://chatgpt.com")
	header.Set("Referer", "https://chatgpt.com/")
	header.Set("Oai-Device-Id", "c83b24f0-5a9e-4c43-8915-3f67d4332609")
	response, err := client.Request(http.MethodPost, apiUrl, header, nil, payload)
	if err != nil {
		return
	}
	defer response.Body.Close()
	fmt.Println(response.StatusCode)
	if response.StatusCode != 200 {
		fmt.Println("Error: ", response.StatusCode)
	}
	var result chatgpt_types.RequirementsResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return
	}
	fmt.Println(result.Token)
}

func TestChatGPTModel(t *testing.T) {
	client := NewStdClient()
	userAgent := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.0.0 Safari/537.36"
	apiUrl := "https://chatgpt.com/backend-api/models"

	header := make(httpclient.AuroraHeaders)
	header.Set("Content-Type", "application/json")
	header.Set("User-Agent", userAgent)
	header.Set("Accept", "*/*")
	header.Set("Oai-Language", "en-US")
	header.Set("Origin", "https://chatgpt.com")
	header.Set("Referer", "https://chatgpt.com/")
	header.Set("Oai-Device-Id", "c83b24f0-5a9e-4c43-8915-3f67d4332609")
	response, err := client.Request(http.MethodGet, apiUrl, header, nil, nil)
	if err != nil {
		return
	}
	defer response.Body.Close()
	fmt.Println(response.StatusCode)
	if response.StatusCode != 200 {
		fmt.Println("Error: ", response.StatusCode)
		body, _ := io.ReadAll(response.Body)
		fmt.Println(string(body))
		return
	}

	var result struct {
		Models []struct {
			Slug         string   `json:"slug"`
			MaxTokens    int      `json:"max_tokens"`
			Title        string   `json:"title"`
			Description  string   `json:"description"`
			Tags         []string `json:"tags"`
			Capabilities struct {
			} `json:"capabilities,omitempty"`
			ProductFeatures struct {
			} `json:"product_features,omitempty"`
		} `json:"models"`
		Categories []struct {
			Category             string `json:"category"`
			HumanCategoryName    string `json:"human_category_name"`
			SubscriptionLevel    string `json:"subscription_level"`
			DefaultModel         string `json:"default_model"`
			CodeInterpreterModel string `json:"code_interpreter_model,omitempty"`
		} `json:"categories"`
	}
	json.NewDecoder(response.Body).Decode(&result)
	fmt.Println(result)
}

func TestSetProxyKeepsConnectionPool(t *testing.T) {
	var conns atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	client := NewStdClient()
	for range 4 {
		if err := client.SetProxy(""); err != nil {
			t.Fatal(err)
		}
		resp, err := client.Request(httpclient.GET, server.URL, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if n := conns.Load(); n != 1 {
		t.Fatalf("connections = %d, want 1 (SetProxy must not discard the pool)", n)
	}
}
