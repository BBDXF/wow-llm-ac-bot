package mcpserver

import (
	"strings"
	"testing"
)

func TestSanitizeStripsMarkdownAndWhitespace(t *testing.T) {
	in := "**Hello**   there,\n\nfriend! #excited"
	out := SanitizeOutboundText(in)
	if strings.ContainsAny(out, "*#") {
		t.Fatalf("expected markdown chars stripped, got %q", out)
	}
	if strings.Contains(out, "  ") {
		t.Fatalf("expected collapsed whitespace, got %q", out)
	}
}

func TestSanitizeTruncatesToWowLimit(t *testing.T) {
	in := strings.Repeat("a", 500)
	out := SanitizeOutboundText(in)
	if len(out) > maxWowChatBytes {
		t.Fatalf("expected truncation to %d bytes, got %d", maxWowChatBytes, len(out))
	}
}

func TestSanitizeTruncationDoesNotSplitMultibyteRune(t *testing.T) {
	// repeat a 3-byte UTF-8 rune enough times to cross the 255-byte
	// boundary somewhere other than a rune boundary if truncation were
	// naive.
	in := strings.Repeat("收", 200) // each is 3 bytes in UTF-8
	out := SanitizeOutboundText(in)
	if !isValidUTF8(out) {
		t.Fatalf("truncated string is not valid UTF-8: %q", out)
	}
}

func isValidUTF8(s string) bool {
	for _, r := range s {
		if r == '\uFFFD' {
			return false
		}
	}
	return true
}
