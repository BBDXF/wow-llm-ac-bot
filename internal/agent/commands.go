package agent

import "strings"

// playerbotCommands are the chat triggers mod-playerbots executes natively
// (Ai/Base/ChatTriggerContext.h, master branch, 2026-12). Playerbots treats a
// line as a command when the whole line, or everything before some space in
// it, equals one of these names ("follow", "co +tank", "rti skull"); anything
// else is ignored by the command parser. The gateway mirrors that rule so
// command lines never reach the model.
//
// The list is not exhaustive for every playerbots version -- extend it with
// bot.extra_commands.
var playerbotCommands = map[string]bool{}

func init() {
	for _, n := range []string{
		"open items",
		"unlock items",
		"unlock traded item",
		"quests",
		"stats",
		"leave",
		"rep",
		"reputation",
		"pvp stats",
		"log",
		"los",
		"rpg status",
		"rpg do quest",
		"aura",
		"drop",
		"share",
		"q",
		"ll",
		"ss",
		"loot all",
		"add all loot",
		"release",
		"teleport",
		"taxi",
		"repair",
		"emblems",
		"u",
		"use",
		"c",
		"items",
		"inventory",
		"inv",
		"e",
		"equip",
		"ue",
		"s",
		"b",
		"r",
		"t",
		"nt",
		"talents",
		"spells",
		"co",
		"nc",
		"de",
		"trainer",
		"maintenance",
		"remove glyph",
		"autogear",
		"autogear bis",
		"equip upgrade",
		"attack",
		"pull",
		"pull back",
		"pull rti",
		"chat",
		"accept",
		"home",
		"reset botAI",
		"destroy",
		"emote",
		"buff",
		"help",
		"gb",
		"gbank",
		"bank",
		"follow",
		"move from group",
		"stay",
		"flee",
		"grind",
		"tank attack",
		"talk",
		"enter vehicle",
		"leave vehicle",
		"cast",
		"castnc",
		"invite",
		"lfg",
		"spell",
		"rti",
		"revive",
		"runaway",
		"warning",
		"position",
		"summon",
		"who",
		"max dps",
		"attackers",
		"target",
		"target me",
		"formation",
		"cancel tree form",
		"cancel travel form",
		"cancel bear form",
		"cancel dire bear form",
		"cancel cat form",
		"cancel moonkin form",
		"cancel aquatic form",
		"sendmail",
		"mail",
		"outfit",
		"go",
		"ready",
		"rebuff",
		"debug",
		"cdebug",
		"cs",
		"wts",
		"hire",
		"craft",
		"flag",
		"range",
		"ra",
		"give leader",
		"cheat",
		"ginvite",
		"guild promote",
		"guild demote",
		"guild remove",
		"guild leave",
		"rtsc",
		"drink",
		"eat",
		"dps",
		"disperse",
		"calc",
		"qi",
		"wipe",
		"tame",
		"glyphs",
		"glyph equip",
		"pet",
		"pet attack",
		"roll",
		"wait for attack time",
		"focus heal",
		// handled specially in PlayerbotAI::HandleCommand
		"d", "do", "queue", "join", "guard", "dead ?", "react ?",
	} {
		playerbotCommands[n] = true
	}
}

// IsPlayerbotCommand reports whether text would be parsed by playerbots as a
// command: the trimmed line, or its leading words up to any space, equals a
// known command name (case-insensitive). Playerbots' own command separator
// ("\\" by default) splits one line into several; a line counts if any part
// is a command.
func IsPlayerbotCommand(text string, extra []string) bool {
	known := func(s string) bool {
		if playerbotCommands[s] {
			return true
		}
		for _, e := range extra {
			if strings.ToLower(strings.TrimSpace(e)) == s {
				return true
			}
		}
		return false
	}
	for _, part := range strings.Split(text, "\\") {
		s := strings.ToLower(strings.TrimSpace(part))
		if s == "" {
			continue
		}
		if known(s) {
			return true
		}
		for i := len(s) - 1; i > 0; i-- {
			if s[i] == ' ' && known(strings.TrimSpace(s[:i])) {
				return true
			}
		}
	}
	return false
}
