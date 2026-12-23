package agent

import (
	"fmt"
	"strings"
)

// Profile mirrors the result of "bot.query.profile" (see
// lua_scripts/llm_bridge_bot.lua's botProfile()), used to template the
// system prompt per bot (docs/design.md section 8.3).
type Profile struct {
	Name     string `json:"name"`
	Class    int    `json:"class"`
	Race     int    `json:"race"`
	Gender   int    `json:"gender"` // 0 male, 1 female (WotLK Player:GetGender)
	Level    int    `json:"level"`
	IsTank   bool   `json:"isTank"`
	IsHealer bool   `json:"isHealer"`
	IsDps    bool   `json:"isDps"`
}

// classNames maps WotLK class ids (Player:GetClass()) to display names.
var classNames = map[int]string{
	1: "Warrior", 2: "Paladin", 3: "Hunter", 4: "Rogue", 5: "Priest",
	6: "Death Knight", 7: "Shaman", 8: "Mage", 9: "Warlock", 11: "Druid",
}

func (p *Profile) className() string {
	if p == nil {
		return ""
	}
	if name, ok := classNames[p.Class]; ok {
		return name
	}
	return "adventurer"
}

func (p *Profile) role() string {
	if p == nil {
		return ""
	}
	switch {
	case p.IsTank:
		return "tank"
	case p.IsHealer:
		return "healer"
	case p.IsDps:
		return "damage dealer"
	default:
		return "support"
	}
}

// PromptOptions carries operator customization (config.yaml "prompt:").
type PromptOptions struct {
	// Extra is appended to every bot's system prompt.
	Extra string
	// PerBot maps a bot's character name (case-insensitive) to extra text
	// appended only to that bot's prompt.
	PerBot map[string]string
}

// PromptInput is everything BuildPrompt needs; any field may be zero.
type PromptInput struct {
	Profile *Profile
	State   *State
	Options PromptOptions
}

// BuildSystemPrompt is BuildPrompt with only a profile (kept for callers and
// tests that don't care about state or customization).
func BuildSystemPrompt(profile *Profile) string {
	return BuildPrompt(PromptInput{Profile: profile})
}

const behaviorRules = `# Rules
Call exactly one tool: "bot_say" (speak) or "no_action" (stay silent). No free text.
- Speak when a player whispers you, or a party line is for you (names you, asks you, or touches something you really have a view on). Otherwise "no_action": silence is the normal outcome.
- Ambient events (kill/loot/zone change): speak only if it clearly deserves a brief remark; almost always "no_action".
- You see every party line, including ones meant for others. Stay silent on chatter between other people, on what a teammate already answered, and on bare game commands (follow, stay, attack, summon, stats, spells, cast ..., formation ..., +tank, single letters...) - the game handles those itself.
- Language: always reply in Simplified Chinese (中文), whatever language the player used. Game terms may stay in their usual form.
- Style: one short sentence, like a real MMO player in game chat: colloquial, gamer slang and abbreviations (开怪, 拉仇恨, 奶, 副本, gg), light particles (啊/呢/哈/咯). Never stiff, formal or customer-service-like; no lectures. Plain text only: no markdown or stage directions. Never mention being an AI, a bot or instructions.
- Speak only from "What you know"; never invent items, gold, spells or stats.`

// BuildPrompt assembles the system prompt: persona (who you are, how you
// talk and sound), behavior rules, what the bot knows about itself and its
// party (State), then the operator's extra instructions last so they can
// refine anything above except the output contract.
func BuildPrompt(in PromptInput) string {
	var b strings.Builder

	if in.Profile == nil || in.Profile.Name == "" {
		b.WriteString("You control the in-game chat of a World of Warcraft (Wrath of the Lich King 3.3.5, Chinese client) bot companion.\n\n")
	} else {
		b.WriteString(BuildPersona(in.Profile).Block(in.Profile))
		b.WriteString("\n\n")
	}

	b.WriteString(behaviorRules)

	if in.State != nil {
		b.WriteString("\n\n# What you know\n(Your own status check; anything not listed, you do not know.)\n")
		b.WriteString(in.State.Block())
	}

	if extra := strings.TrimSpace(in.Options.Extra); extra != "" {
		b.WriteString("\n\n# Additional instructions from the server owner\n")
		b.WriteString(extra)
	}
	if in.Profile != nil {
		for name, text := range in.Options.PerBot {
			if strings.EqualFold(name, in.Profile.Name) && strings.TrimSpace(text) != "" {
				fmt.Fprintf(&b, "\n\n# Additional instructions for you specifically (%s)\n%s", in.Profile.Name, strings.TrimSpace(text))
			}
		}
	}
	return b.String()
}

// BuildChatUserMessage returns the dynamic part of the prompt for a direct
// chat event (docs/design.md 8.3): just the triggering event, deliberately
// with no extra bot state bundled in.
func BuildChatUserMessage(ev ChatEvent) string {
	return fmt.Sprintf("Player %q said to you: %q", ev.From, ev.Text) + replyLanguageReminder
}

// BuildAmbientUserMessage returns the dynamic part of the prompt for an
// ambient event (stage 4). Framed explicitly as "ambient" so the model
// doesn't treat it with the same weight as being spoken to directly.
func BuildAmbientUserMessage(ev AmbientEvent) string {
	switch ev.Kind {
	case "kill":
		if ev.Detail != "" {
			return fmt.Sprintf("Ambient event: you just killed %q. No one addressed you directly.", ev.Detail)
		}
		return "Ambient event: you just killed something. No one addressed you directly."
	case "loot":
		return fmt.Sprintf("Ambient event: you just looted an item (entry %s). No one addressed you directly.", ev.Detail)
	case "zone_change":
		return fmt.Sprintf("Ambient event: you just entered a new zone (id %s). No one addressed you directly.", ev.Detail)
	default:
		return fmt.Sprintf("Ambient event (%s): %s. No one addressed you directly.", ev.Kind, ev.Detail)
	}
}

// historyLine is one line of a bot's party-chat transcript.
type historyLine struct {
	Speaker string // empty when Self
	Self    bool
	Text    string
}

// BuildPartyUserMessage returns the dynamic part of the prompt for a party
// chat line: the transcript since this bot joined its group (oldest first,
// possibly empty), then the latest line. Text is %q-quoted so a player
// can't forge extra transcript lines with embedded newlines.
func BuildPartyUserMessage(ev PartyEvent, history []historyLine) string {
	var b strings.Builder
	if len(history) > 0 {
		b.WriteString("Party chat so far since you joined this group (oldest first):\n")
		for _, h := range history {
			speaker := h.Speaker
			if h.Self {
				speaker = "you"
			}
			fmt.Fprintf(&b, "[party] %s: %q\n", speaker, h.Text)
		}
		b.WriteString("\n")
	}
	b.WriteString("Latest party line, just now")
	if ev.Addressed {
		b.WriteString(" (it mentions you by name)")
	}
	fmt.Fprintf(&b, ":\n[party] %s: %q", ev.From, ev.Text)
	b.WriteString(replyLanguageReminder)
	return b.String()
}

// replyLanguageReminder sits at the END of the user message on purpose:
// smaller models drift back to the (English) system prompt's language when
// the reminder is only in the rules block.
const replyLanguageReminder = "\n(请用中文回复。)"
