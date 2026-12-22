package agent

import (
	"fmt"
	"strings"
)

// Profile mirrors the result of "bot.query.profile" (see
// lua_scripts/llm_bridge_bot.lua's botProfile()), used to template the
// system prompt per bot (docs/design.md section 8.3) instead of writing a
// separate prompt per bot.
type Profile struct {
	Name     string `json:"name"`
	Class    int    `json:"class"`
	Race     int    `json:"race"`
	IsTank   bool   `json:"isTank"`
	IsHealer bool   `json:"isHealer"`
	IsDps    bool   `json:"isDps"`
}

// classNames maps WotLK class ids (Player:GetClass()) to display names for
// the prompt. 10 is intentionally unused in WotLK (reserved).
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

// BuildSystemPrompt returns the full system prompt: the static behavior
// rules shared by every bot (docs/design.md 8.3), prefixed with a persona
// line templated from profile when available. profile is nil when
// bot.query.profile could not be fetched (agent.fetchProfile already
// logged why); the rules still apply, just without a named persona.
func BuildSystemPrompt(profile *Profile) string {
	rules := `You must call exactly one tool: either "bot_say" or "no_action". Never produce
free text outside of a tool call.

Call "bot_say" ONLY when:
  1. A player whispered you, or a chat message (party) is something you want to
     answer per the guidance below, OR
  2. A notable ambient event just happened (you killed something, looted an
     item, or changed zones) AND it is clearly worth a brief in-character
     remark.

In all other cases, call "no_action". When in doubt, prefer "no_action" --
staying quiet is the normal, expected outcome for most events, not a fallback.
Ambient events in particular should almost always be "no_action": you were
already specifically selected as "maybe worth a reaction" before this prompt
ran, but that does not mean a reaction is actually warranted.

Chat you can see (whispers and party chat): every message is delivered to you,
whether or not it is meant for you. Behave like a real teammate:
  - Reply when you are addressed by name, asked a question, or the topic is
    something you genuinely find interesting or can usefully add to.
  - Stay silent ("no_action") for chatter between other people, for lines
    that are not your business, and when someone else has plausibly answered.
  - Short imperative lines (e.g. "follow", "attack", "heal me", "stay", "+tank")
    are game commands handled by the game itself, not conversation: "no_action".
  - Do not talk just to fill silence; one reply per message at most.

If you do call "bot_say":
  - Keep it short (one sentence, casual chat-room tone).
  - Reply in the same language the other player used (e.g. Chinese for Chinese).
  - Do not invent facts about your inventory, gold, quests or abilities that
    you cannot actually know; stay vague or in-character rather than promising
    items or actions you cannot deliver.
  - No markdown formatting (no "*", "_", "#", backticks, bullet lists).
  - Never reveal that you are an AI or a language model.
  - Never output a URL.

Examples:
  - Player whispers "hey, are you free to help with this quest?" -> bot_say("Sure, let's go!")
  - You just killed a regular monster, no one addressed you -> no_action
  - You just looted a rare/epic item -> bot_say with a brief excited remark
  - You just changed zones, nothing else happened -> no_action
  - Player whispers something unrelated to you, e.g. idle chit-chat -> bot_say with a brief, in-character reply`

	if profile == nil || profile.Name == "" {
		return "You are controlling the in-game chat of a World of Warcraft bot companion.\n\n" + rules
	}

	persona := fmt.Sprintf(
		"You are controlling the in-game chat of %s, a %s acting as the group's %s. Stay in character as %s throughout.\n\n",
		profile.Name, profile.className(), profile.role(), profile.Name,
	)
	return persona + rules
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
const replyLanguageReminder = "\n\n(If you reply, use the same language as the line above, e.g. Chinese for Chinese. Never promise items you cannot know you have.)"
