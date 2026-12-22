package mcpserver

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxWowChatBytes is WoW's hard limit on a single chat message
// (docs/design.md section 8.2 point 3).
const maxWowChatBytes = 255

var markdownChars = regexp.MustCompile("[*_`#]+")
var whitespaceRun = regexp.MustCompile(`\s+`)

// SanitizeOutboundText applies the minimum server-side validation described
// in docs/design.md section 8.2 point 3 to any text headed for bot_say,
// regardless of what produced it: strip markdown formatting characters that
// would render as garbage in the WoW chat box, collapse whitespace, trim,
// and truncate to the client's hard byte limit. This treats model output as
// untrusted input, the same way user input would be treated.
func SanitizeOutboundText(text string) string {
	text = markdownChars.ReplaceAllString(text, "")
	text = whitespaceRun.ReplaceAllString(text, " ")
	text = strings.TrimSpace(text)
	return truncateToBytes(text, maxWowChatBytes)
}

// truncateToBytes shortens s to at most n bytes without splitting a UTF-8
// rune in the middle.
func truncateToBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	b := s[:n]
	for len(b) > 0 && !utf8.ValidString(b) {
		b = b[:len(b)-1]
	}
	return b
}
