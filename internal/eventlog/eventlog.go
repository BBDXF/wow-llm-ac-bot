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
	KindTradeDecision Kind = "trade_decision"
)

type Entry struct {
	Time    time.Time `json:"time"`
	Kind    Kind      `json:"kind"`
	BotGuid uint32    `json:"botGuid"`
	From    string    `json:"from,omitempty"`
	Text    string    `json:"text,omitempty"`
}

// Log is a fixed-capacity, thread-safe ring buffer. Recent(n) returns the
// most recent entries, newest last.
type Log struct {
	mu       sync.Mutex
	entries  []Entry
	capacity int
	next     int
	full     bool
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
