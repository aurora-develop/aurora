package util

import (
	"strings"
	"testing"
)

func BenchmarkCountTokenShort(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		CountToken("hello world, how are you?")
	}
}

func BenchmarkCountToken4KB(b *testing.B) {
	text := strings.Repeat("The quick brown fox jumps. ", 150)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		CountToken(text)
	}
}
