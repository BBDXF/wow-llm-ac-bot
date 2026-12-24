package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/eventlog"
	"github.com/BBDXF/wow-llm-ac-bot/internal/llm"
)

// behaviorModes maps what the model may ask for to fixed playerbots commands
// (docs/playerbots-commands.md). The model never supplies command text.
var behaviorModes = map[string][]string{
	"follow": {"nc +follow,-new rpg,-grind", "follow"},
	"stay":   {"stay"},
	"roam":   {"nc +new rpg,+grind,-follow"},
}

const behaviorCooldown = 5 * time.Second

var botActTool = llm.Tool{
	Name: "bot_act",
	Description: "Change what this bot is doing AND optionally answer in character. Use it only when a player clearly asks: " +
		"follow = come along / follow me; stay = wait here / stop; roam = go quest or grind on your own. " +
		"Otherwise use bot_say or no_action.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"mode": {"type": "string", "enum": ["follow", "stay", "roam"]},
			"text": {"type": "string", "description": "optional short in-character reply"}
		},
		"required": ["mode"]
	}`),
}

const behaviorRule = "\n\n# Changing behavior\nIf a player asks you to follow them, wait/stay, or go off to quest/grind on your own, call bot_act with that mode (plus a short in-character reply). Never change behavior unless asked."

// runBehavior executes a bot_act call. It returns the reply text to say next
// ("" = nothing to say). Failures are logged to the event stream, never fatal.
func (a *Agent) runBehavior(ctx context.Context, botGuid uint32, channel, botName string, tc llm.ToolCall) string {
	var args struct {
		Mode string `json:"mode"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(tc.Arguments, &args); err != nil {
		a.logEvent(eventlog.Entry{Kind: eventlog.KindError, Channel: channel, BotGuid: botGuid, Error: "bad bot_act arguments: " + err.Error()})
		return ""
	}
	cmds, ok := behaviorModes[args.Mode]
	if !ok || a.Behavior == nil || botName == "" {
		a.logEvent(eventlog.Entry{Kind: eventlog.KindError, Channel: channel, BotGuid: botGuid, Error: fmt.Sprintf("bot_act mode %q not runnable (name %q)", args.Mode, botName)})
		return args.Text
	}
	a.mu.Lock()
	last := a.lastAct[botGuid]
	if time.Since(last) < behaviorCooldown {
		a.mu.Unlock()
		a.logEvent(eventlog.Entry{Kind: eventlog.KindError, Channel: channel, BotGuid: botGuid, Error: "bot_act ignored: changed behavior less than 5s ago"})
		return args.Text
	}
	a.lastAct[botGuid] = time.Now()
	a.mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, c := range cmds {
		if err := a.Behavior.Exec(cctx, botName, c); err != nil {
			log.Printf("agent: bot %d bot_act %s: %v", botGuid, args.Mode, err)
			a.logEvent(eventlog.Entry{Kind: eventlog.KindError, Channel: channel, BotGuid: botGuid, Error: "bot_act " + args.Mode + ": " + err.Error()})
			return args.Text
		}
	}
	a.logEvent(eventlog.Entry{Kind: eventlog.KindBotAct, Channel: channel, BotGuid: botGuid, Text: args.Mode})
	return args.Text
}
