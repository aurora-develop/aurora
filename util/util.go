package util

import (
	"log/slog"
	"math/rand"
	"sync"
	"time"

	"github.com/pkoukk/tiktoken-go"
)

// RandomLanguage 返回一个随机但偏好英文的 navigator.language(全英文环境,避免风控)。
// 已剔除 zh-Hans/zh-Hant 等中文 locale,只保留 en-US/en-GB/en 等英文及常见欧洲语种作为多样性来源。
func RandomLanguage() string {
	languages := []string{"en-US", "en-GB", "en", "en-AU", "en-CA", "en-NZ", "en-IE", "en-ZA"}
	return languages[rand.Intn(len(languages))]
}

func RandomHexadecimalString() string {
	const charset = "0123456789abcdef"
	const length = 16 // The length of the string you want to generate
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	return string(b)
}

const (
	tokenizerModel      = "gpt-3.5-turbo"
	tokenizerRetryAfter = time.Minute
)

// tokenizer 缓存编码器。tiktoken.EncodingForModel 每次调用都会重建反向词表并
// 重新编译正则(约 40ms / 7MB)，而编码器本身可以并发复用。
var tokenizer struct {
	sync.Mutex
	encoder  *tiktoken.Tiktoken
	failedAt time.Time
}

func loadTokenizer() *tiktoken.Tiktoken {
	tokenizer.Lock()
	defer tokenizer.Unlock()
	if tokenizer.encoder != nil {
		return tokenizer.encoder
	}
	// 首次加载需要联网下载词表；失败后冷却一段时间，避免每个请求都卡在下载上。
	if !tokenizer.failedAt.IsZero() && time.Since(tokenizer.failedAt) < tokenizerRetryAfter {
		return nil
	}
	encoder, err := tiktoken.EncodingForModel(tokenizerModel)
	if err != nil {
		slog.Warn("tiktoken.EncodingForModel error", "error", err)
		tokenizer.failedAt = time.Now()
		return nil
	}
	tokenizer.encoder = encoder
	return encoder
}

// WarmTokenizer 预加载编码器，供启动阶段在后台调用，避免首个请求承担加载耗时。
func WarmTokenizer() { loadTokenizer() }

// CountToken 统计文本的 token 数；编码器不可用时返回 0。
func CountToken(input string) int {
	if input == "" {
		return 0
	}
	encoder := loadTokenizer()
	if encoder == nil {
		return 0
	}
	return len(encoder.EncodeOrdinary(input))
}
