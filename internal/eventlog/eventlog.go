// Package eventlog is an in-memory ring buffer of recent bot
// interactions (incoming chat/ambient events, the agent's decision, and
// anything it sent back to AC), used by internal/webui's dashboard to show
// "what's actually happening" without needing to tail raw log files.
//
// Deliberately NOT persisted to disk: this is an operational "what just
// happened" view, not an audit log / analytics store. If you need
// long-term history, tail the process's stdout/stderr instead (see
// deploy/deploy.md).
package eventlog

import (
	"strings"
	"sync"
	"time"
)

// Kind classifies an Entry for the dashboard's filtering/coloring.
type Kind string

const (
	KindChatIn        Kind = "chat_in"    // a player whispered a bot
	KindAmbientIn     Kind = "ambient_in" // kill/loot/zone-change, passed the probability gate
	KindSessionReset  Kind = "session_reset"
	KindPartyIn       Kind = "party_in"
	KindBotSay        Kind = "bot_say"   // the agent decided to reply
	KindNoAction      Kind = "no_action" // the agent decided to stay silent
	KindBotAct        Kind = "bot_act"   // the agent changed the bot's behavior (Text=mode)
	KindTradeDecision Kind = "trade_decision"
	// KindDecision is the debugging trace of one model call: the exact
	// prompts sent, the tool chosen, latency. Paired with a bot_say/no_action.
	KindDecision Kind = "decision"
	// KindDelivery: AC report of a bot.say attempt (Text=detail; Error if failed).
	KindDelivery     Kind = "delivery"
	KindCooldownSkip Kind = "cooldown_skip" // ambient remark suppressed by the per-bot cooldown
	KindFiltered     Kind = "filtered"      // player line kept away from the model (see agent/filter.go)
	KindWebFetch     Kind = "web_fetch"     // the model ran http_get (Text=URL; Error if it failed)
	KindError        Kind = "error"         // a decision failed (LLM/RPC error, queue shed, ...)
)

type Entry struct {
	ID      uint64    `json:"id"` // monotonically increasing; use ?since=<id> to poll
	Time    time.Time `json:"time"`
	Kind    Kind      `json:"kind"`
	BotGuid uint32    `json:"botGuid"`
	BotName string    `json:"botName,omitempty"`
	From    string    `json:"from,omitempty"`    // who sent the incoming line
	To      string    `json:"to,omitempty"`      // who a bot_say is addressed to (whisper: the player; party: 队伍; say: 周围)
	Channel string    `json:"channel,omitempty"` // whisper | party | ambient
	Text    string    `json:"text,omitempty"`
	Error   string    `json:"error,omitempty"`

	// Decision-trace fields (Kind == KindDecision only).
	Tool         string `json:"tool,omitempty"`
	LatencyMs    int64  `json:"latencyMs,omitempty"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
	UserMessage  string `json:"userMessage,omitempty"`
}

// Log is a fixed-capacity, thread-safe ring buffer. Recent(n) returns the
// most recent entries, newest last.
type Log struct {
	mu       sync.Mutex
	entries  []Entry
	capacity int
	next     int
	full     bool
	lastID   uint64
}

func New(capacity int) *Log {
	if capacity <= 0 {
		capacity = 200
	}
	return &Log{entries: make([]Entry, capacity), capacity: capacity}
}

func (l *Log) Add(e Entry) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lastID++
	e.ID = l.lastID
	l.entries[l.next] = e
	l.next = (l.next + 1) % l.capacity
	if l.next == 0 {
		l.full = true
	}
}

// Recent returns up to n of the most recent entries, oldest first. n <= 0
// means "all currently held".
func (l *Log) Recent(n int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	var ordered []Entry
	if l.full {
		ordered = append(ordered, l.entries[l.next:]...)
		ordered = append(ordered, l.entries[:l.next]...)
	} else {
		ordered = append(ordered, l.entries[:l.next]...)
	}

	if n > 0 && len(ordered) > n {
		ordered = ordered[len(ordered)-n:]
	}
	// Return a copy so callers can't mutate our backing array.
	out := make([]Entry, len(ordered))
	copy(out, ordered)
	return out
}

// Since returns entries with ID > id (oldest first), at most limit (<=0: all).
// If more than limit match, the NEWEST limit are returned.
func (l *Log) Since(id uint64, limit int) []Entry {
	all := l.Recent(0)
	out := all[:0:0]
	for _, e := range all {
		if e.ID > id {
			out = append(out, e)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// Line is one captured line of the gateway's own log output.
type Line struct {
	ID   uint64    `json:"id"`
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

// Lines is a ring buffer of the process's log lines; it implements
// io.Writer so it can be teed with stdout via io.MultiWriter and handed to
// log.SetOutput. Lets the dashboard show gateway logs without shell access.
type Lines struct {
	mu       sync.Mutex
	lines    []Line
	capacity int
	lastID   uint64
	partial  string
}

func NewLines(capacity int) *Lines {
	if capacity <= 0 {
		capacity = 2000
	}
	return &Lines{capacity: capacity}
}

func (b *Lines) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.partial += string(p)
	for {
		i := strings.IndexByte(b.partial, '\n')
		if i < 0 {
			break
		}
		text := strings.TrimRight(b.partial[:i], "\r")
		b.partial = b.partial[i+1:]
		b.lastID++
		b.lines = append(b.lines, Line{ID: b.lastID, Time: time.Now(), Text: text})
		if len(b.lines) > b.capacity {
			b.lines = b.lines[len(b.lines)-b.capacity:]
		}
	}
	return len(p), nil
}

// Since returns lines with ID > id (oldest first), the newest limit if more.
func (b *Lines) Since(id uint64, limit int) []Line {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Line
	for _, l := range b.lines {
		if l.ID > id {
			out = append(out, l)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}
