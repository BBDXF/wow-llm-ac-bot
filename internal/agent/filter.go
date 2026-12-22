package agent

import (
	"regexp"
	"strings"
	"unicode"
)

// Game hyperlinks look like |cffffffff|Hitem:3087:0:...|h[Name]|h|r.
var hyperlinkRe = regexp.MustCompile(`(?s)\|c[0-9a-fA-F]{8}\|H.*?\|h.*?\|h\|r|\|H.*?\|h.*?\|h`)

// ShouldForwardToModel decides whether a player's line is conversation worth
// showing to the model. It only gates what reaches the LLM: the game
// (playerbots) still handles the same line natively, untouched.
//
// With requireCJK, after removing hyperlinks the first non-space character
// must be a Chinese character. That drops item-link-only lines and playerbot
// commands ("stats", "cast 45927", "c", "+tank") without a command list.
func ShouldForwardToModel(text string, requireCJK bool) (ok bool, reason string) {
	if !requireCJK {
		return true, ""
	}
	rest := strings.TrimSpace(hyperlinkRe.ReplaceAllString(text, ""))
	if rest == "" {
		return false, "only a hyperlink / empty"
	}
	first := []rune(rest)[0]
	if !unicode.Is(unicode.Han, first) {
		return false, "first character is not Chinese (likely a game command)"
	}
	return true, ""
}
