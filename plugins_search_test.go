package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipUTF8Bytes(t *testing.T) {
	// 每个中文占 3 字节，从 4000 字节处截断会落在第 1334 个字符中间。
	s := strings.Repeat("中", 2000)
	got := clipUTF8Bytes(s, 4000)
	if !utf8.ValidString(got) {
		t.Fatalf("clipUTF8Bytes produced invalid UTF-8")
	}
	if len(got) != 3999 {
		t.Fatalf("expected 3999 bytes (1333 runes), got %d", len(got))
	}

	// 短于上限但含非法 UTF-8 字节时也应兜底清洗。
	bad := "abc\xe4\xb8xyz"
	if cleaned := clipUTF8Bytes(bad, 100); !utf8.ValidString(cleaned) {
		t.Fatalf("clipUTF8Bytes did not sanitize invalid UTF-8: %q", cleaned)
	}
}
