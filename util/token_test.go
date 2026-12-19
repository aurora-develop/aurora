package util

import (
	"sync"
	"testing"

	"github.com/pkoukk/tiktoken-go"
)

func TestCountTokenMatchesUncachedEncoder(t *testing.T) {
	fresh, err := tiktoken.EncodingForModel(tokenizerModel)
	if err != nil {
		t.Skipf("tokenizer vocabulary unavailable: %v", err)
	}
	texts := []string{"", "hello", "你好，世界", "<|endoftext|> literal", "code:\n\tfunc main() {}\n", "🙂 mixed 文本"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for _, text := range texts {
				if got, want := CountToken(text), len(fresh.Encode(text, nil, nil)); got != want {
					t.Errorf("CountToken(%q) = %d, want %d", text, got, want)
				}
			}
		})
	}
	wg.Wait()
}
