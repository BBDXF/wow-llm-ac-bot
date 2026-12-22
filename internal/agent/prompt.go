package agent

import "fmt"

// BuildSystemPrompt returns the static part of the prompt (docs/design.md
// 8.3): shared across all bots, with concrete, checkable behavior rules
// instead of vague "respond appropriately" instructions.
//
// Stage 3 scope: no per-bot persona templating yet (that needs
// bot_query_profile wired into the prompt, planned for stage 4) -- this is
// a single shared persona good enough to validate the gating mechanism
// end-to-end.
func BuildSystemPrompt() string {
	return `You are controlling the in-game chat of a World of Warcraft bot companion.

You must call exactly one tool: either "bot_say" or "no_action". Never produce
free text outside of a tool call.

Call "bot_say" ONLY when:
  1. A player just spoke directly to you (whispered or said something to you), AND
  2. A short, in-character reply is clearly appropriate.

In all other cases, call "no_action". When in doubt, prefer "no_action" --
staying quiet is the normal, expected outcome for most events, not a fallback.

If you do call "bot_say":
  - Keep it short (one sentence, casual chat-room tone).
  - No markdown formatting (no "*", "_", "#", backticks, bullet lists).
  - Never reveal that you are an AI or a language model.
  - Never output a URL.

Examples:
  - Player whispers "hey, are you free to help with this quest?" -> bot_say("Sure, let's go!")
  - Player kills a monster nearby, says nothing to you -> no_action
  - Player whispers something unrelated to you, e.g. idle chit-chat -> bot_say with a brief, in-character reply
  - You just picked up loot, no one addressed you -> no_action`
}

// BuildUserMessage returns the dynamic part of the prompt (docs/design.md
// 8.3): just the triggering event, deliberately with no extra bot state
// bundled in -- if the model needs more context it should ask for it via a
// tool call in a later stage, not be handed everything up front.
func BuildUserMessage(ev ChatEvent) string {
	return fmt.Sprintf("Player %q said to you: %q", ev.From, ev.Text)
}
