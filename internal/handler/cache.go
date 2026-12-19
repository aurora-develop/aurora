package handler

import (
	"crypto/sha256"
	"io"
	"strings"
	"sync"
	"time"
)

// cacheTracker simulates prompt-caching metrics per conversation. ChatGPT
// Web does not expose real caching, so we fingerprint text blocks and report
// "cache_write" on first sight and "cached" on reuse. Design ported from
// D:/Go/claude2api/handlers/cache.go.
type cacheTracker struct {
	mu     sync.Mutex
	seen   map[string]time.Time // fingerprint -> first seen
	ttl    time.Duration
	lastGC time.Time
}

var globalCacheTracker = &cacheTracker{
	seen: make(map[string]time.Time),
	ttl:  5 * time.Minute,
}

// estTokens returns a rough token count (~4 chars/token).
func estTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	n := len(text) / 4
	if n < 1 {
		n = 1
	}
	return n
}

// cacheFP derives a fixed-size key for a content block, so the tracker never
// retains the conversation text itself.
func cacheFP(kind, part string) string {
	h := sha256.New()
	io.WriteString(h, kind)
	io.WriteString(h, part)
	return string(h.Sum(nil))
}

// record processes the request text blocks and returns (cacheWriteTokens, cachedTokens).
// Return order is creation-first so the public RecordCache matches the
// test expectations: first sight yields cache_write > 0, reuse yields cached > 0.
func (t *cacheTracker) record(conversationID, instructions, input string) (cacheWriteTokens, cachedTokens int) {
	type block struct {
		fp     string
		tokens int
	}
	blocks := make([]block, 0, 2)
	if tokens := estTokens(instructions); tokens > 0 {
		blocks = append(blocks, block{cacheFP("instructions:", instructions), tokens})
	}
	if tokens := estTokens(input); tokens > 0 {
		blocks = append(blocks, block{cacheFP("input:", input), tokens})
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	t.gc(now)
	for _, b := range blocks {
		if seen, ok := t.seen[b.fp]; ok && now.Sub(seen) <= t.ttl {
			cachedTokens += b.tokens
		} else {
			cacheWriteTokens += b.tokens
			t.seen[b.fp] = now
		}
	}
	return
}

// gc evicts expired fingerprints, at most once per ttl. Expiry itself is
// enforced on lookup.
func (t *cacheTracker) gc(now time.Time) {
	if now.Sub(t.lastGC) < t.ttl {
		return
	}
	t.lastGC = now
	for fp, seen := range t.seen {
		if now.Sub(seen) > t.ttl {
			delete(t.seen, fp)
		}
	}
}

// RecordCache is the package-level entry point.
// Returns (cacheWriteTokens, cachedTokens) — creation first, matching the
// claude2api convention and the cacheTracker.record implementation.
func RecordCache(conversationID, instructions, input string) (cacheWriteTokens, cachedTokens int) {
	return globalCacheTracker.record(conversationID, instructions, input)
}
