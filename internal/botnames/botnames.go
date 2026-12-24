// Package botnames holds the Chinese random-bot name pool that the one-click
// image ships (the same list is baked into the base image's playerbots_names
// table; this copy lets the dashboard reapply it to an existing database).
// The class prefix ("战士" + name) is added by the playerbots patch.
package botnames

import (
	_ "embed"
	"regexp"
	"strings"
	"unicode/utf8"
)

//go:embed names_cn.txt
var raw string

// Pool returns the names, one per entry.
func Pool() []string {
	var out []string
	for _, l := range strings.Split(raw, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Name rules mirror AzerothCore's login-time name check:
// Player::LoadFromDB -> ObjectMgr::CheckPlayerName ->
// isValidString(wname, strictMask, numericOrSpace=false, create=false)
// (src/common/Utilities/Util.h). With the default StrictPlayerNames = 0 the
// whole name must be ONE of: extended-Latin letters, Cyrillic letters, or
// East Asian characters (the ranges below, copied from isEastAsianCharacter:
// CJK ideographs, kana, hangul and the fullwidth forms U+FF01–U+FFEE).
// Digits and ASCII punctuation ('-', '_', '.', '·', '•' ...) belong to none of
// them. A character with such a name fails LoadFromDB, which stamps it with
// AT_LOGIN_RENAME and refuses it on every later login too; bots have no
// client rename dialog to clear the flag, so they stay offline forever.
const (
	eastAsianClass = `\x{1100}-\x{11F9}\x{3041}-\x{30FF}\x{3131}-\x{318E}` +
		`\x{31F0}-\x{31FF}\x{3400}-\x{4DB5}\x{4E00}-\x{9FC3}` +
		`\x{AC00}-\x{D7A3}\x{F900}-\x{FAFF}\x{FF01}-\x{FFEE}`
	minNameLen = 2  // MinPlayerName default
	maxNameLen = 12 // MAX_PLAYER_NAME
)

var (
	eastAsianNameRe = regexp.MustCompile(`^[` + eastAsianClass + `]+$`)
	latinNameRe     = regexp.MustCompile(`^[A-Za-z]+$`)
)

// separators lists the separator choices the rename page offers between the
// class prefix and the name. All are East Asian characters accepted by the
// login name check (fullwidth U+FF0D, U+FF3F, U+FF0E are inside U+FF01–U+FFEE;
// 丶 is U+4E36, a CJK ideograph) and all are GBK-encodable. The ASCII '-' or
// '·' (U+00B7) / '•' (U+2022) the page used to offer are rejected by the
// server.
var separators = []string{"－", "＿", "．", "丶"}

// Valid reports whether name is a legal character name: 2–12 characters,
// either all East Asian (Han + the separators above) or all Latin letters,
// and no character repeated three times in a row (CheckPlayerName's
// CHAR_NAME_THREE_CONSECUTIVE).
func Valid(name string) bool {
	if n := utf8.RuneCountInString(name); n < minNameLen || n > maxNameLen {
		return false
	}
	if !eastAsianNameRe.MatchString(name) && !latinNameRe.MatchString(name) {
		return false
	}
	r := []rune(strings.ToLower(name))
	for i := 2; i < len(r); i++ {
		if r[i] == r[i-1] && r[i] == r[i-2] {
			return false
		}
	}
	return true
}
