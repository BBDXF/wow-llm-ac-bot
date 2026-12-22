package eventlog

import "testing"

func TestRecentReturnsNewestLast(t *testing.T) {
	l := New(3)
	l.Add(Entry{Kind: KindChatIn, Text: "a"})
	l.Add(Entry{Kind: KindChatIn, Text: "b"})
	l.Add(Entry{Kind: KindChatIn, Text: "c"})

	entries := l.Recent(0)
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if entries[0].Text != "a" || entries[2].Text != "c" {
		t.Fatalf("unexpected order: %+v", entries)
	}
}

func TestRingBufferWrapsAtCapacity(t *testing.T) {
	l := New(2)
	l.Add(Entry{Text: "a"})
	l.Add(Entry{Text: "b"})
	l.Add(Entry{Text: "c"}) // overwrites "a"

	entries := l.Recent(0)
	if len(entries) != 2 {
		t.Fatalf("expected capacity-bounded 2 entries, got %d: %+v", len(entries), entries)
	}
	if entries[0].Text != "b" || entries[1].Text != "c" {
		t.Fatalf("unexpected order after wrap: %+v", entries)
	}
}

func TestRecentNLimitsToMostRecent(t *testing.T) {
	l := New(10)
	for _, s := range []string{"a", "b", "c", "d"} {
		l.Add(Entry{Text: s})
	}
	entries := l.Recent(2)
	if len(entries) != 2 || entries[0].Text != "c" || entries[1].Text != "d" {
		t.Fatalf("unexpected result: %+v", entries)
	}
}

func TestDefaultCapacityWhenNonPositive(t *testing.T) {
	l := New(0)
	if l.capacity != 200 {
		t.Fatalf("expected default capacity 200, got %d", l.capacity)
	}
}

func TestIDsAndSince(t *testing.T) {
	l := New(10)
	for _, s := range []string{"a", "b", "c", "d"} {
		l.Add(Entry{Text: s})
	}
	got := l.Since(2, 0)
	if len(got) != 2 || got[0].ID != 3 || got[1].Text != "d" {
		t.Fatalf("unexpected Since(2): %+v", got)
	}
	if got := l.Since(0, 2); len(got) != 2 || got[0].Text != "c" {
		t.Fatalf("limit must keep the newest: %+v", got)
	}
}

func TestLinesCapturesCompleteLinesOnly(t *testing.T) {
	b := NewLines(2)
	b.Write([]byte("one\ntw"))
	b.Write([]byte("o\nthree\npartial"))
	got := b.Since(0, 0)
	if len(got) != 2 || got[0].Text != "two" || got[1].Text != "three" {
		t.Fatalf("expected last 2 complete lines, got %+v", got)
	}
}
