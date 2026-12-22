package llm

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type gateClient struct {
	gate     chan struct{}
	inFlight int32
	maxSeen  int32
	order    []string
	mu       sync.Mutex
	errs     []error // consumed one per call
}

func (g *gateClient) ChooseTool(ctx context.Context, sys, user string, tools []Tool) (ToolCall, error) {
	n := atomic.AddInt32(&g.inFlight, 1)
	for {
		m := atomic.LoadInt32(&g.maxSeen)
		if n <= m || atomic.CompareAndSwapInt32(&g.maxSeen, m, n) {
			break
		}
	}
	g.mu.Lock()
	g.order = append(g.order, user)
	var err error
	if len(g.errs) > 0 {
		err, g.errs = g.errs[0], g.errs[1:]
	}
	g.mu.Unlock()
	if g.gate != nil {
		<-g.gate
	}
	atomic.AddInt32(&g.inFlight, -1)
	return ToolCall{Name: "no_action"}, err
}

func TestConcurrencyCapAndPriorityOrder(t *testing.T) {
	g := &gateClient{gate: make(chan struct{})}
	l := NewLimited(g, LimitOptions{MaxConcurrency: 1, MaxQueue: 10})

	var wg sync.WaitGroup
	call := func(user string, p Priority) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = l.ChooseTool(WithPriority(context.Background(), p), "", user, nil)
		}()
	}
	call("first", PriorityWhisper)
	time.Sleep(50 * time.Millisecond) // "first" holds the only slot
	call("ambient", PriorityAmbient)
	time.Sleep(20 * time.Millisecond)
	call("whisper", PriorityWhisper)
	time.Sleep(20 * time.Millisecond)
	call("party", PriorityPartyAddressed)
	time.Sleep(50 * time.Millisecond)

	for i := 0; i < 4; i++ {
		g.gate <- struct{}{}
		time.Sleep(30 * time.Millisecond)
	}
	wg.Wait()

	want := []string{"first", "whisper", "party", "ambient"}
	for i, w := range want {
		if g.order[i] != w {
			t.Fatalf("expected order %v, got %v", want, g.order)
		}
	}
	if g.maxSeen != 1 {
		t.Fatalf("concurrency cap violated: saw %d in flight", g.maxSeen)
	}
}

func TestQueueFullShedsLowestPriority(t *testing.T) {
	g := &gateClient{gate: make(chan struct{})}
	l := NewLimited(g, LimitOptions{MaxConcurrency: 1, MaxQueue: 1})

	go l.ChooseTool(context.Background(), "", "holder", nil)
	time.Sleep(50 * time.Millisecond)

	ambientErr := make(chan error, 1)
	go func() {
		_, err := l.ChooseTool(WithPriority(context.Background(), PriorityAmbient), "", "ambient", nil)
		ambientErr <- err
	}()
	time.Sleep(30 * time.Millisecond)

	// Queue (size 1) is full of an ambient request; a whisper must evict it.
	go l.ChooseTool(WithPriority(context.Background(), PriorityWhisper), "", "whisper", nil)
	select {
	case err := <-ambientErr:
		if !errors.Is(err, ErrQueueFull) {
			t.Fatalf("expected ambient to be shed with ErrQueueFull, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("ambient request was not shed")
	}

	// An ambient newcomer against a queued whisper is itself rejected.
	_, err := l.ChooseTool(WithPriority(context.Background(), PriorityAmbient), "", "late-ambient", nil)
	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected newcomer rejected, got %v", err)
	}
	close(g.gate)
}

func TestWaitingRequestExpiresWithContext(t *testing.T) {
	g := &gateClient{gate: make(chan struct{})}
	l := NewLimited(g, LimitOptions{MaxConcurrency: 1})
	go l.ChooseTool(context.Background(), "", "holder", nil)
	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := l.ChooseTool(ctx, "", "stale", nil); err == nil {
		t.Fatal("expected stale request to give up")
	}
	close(g.gate)
}

func TestRetriesOn429ThenSucceeds(t *testing.T) {
	g := &gateClient{errs: []error{&StatusError{Code: 429}, &StatusError{Code: 503}}}
	l := NewLimited(g, LimitOptions{MaxRetries: 2, BaseBackoff: time.Millisecond})
	if _, err := l.ChooseTool(context.Background(), "", "x", nil); err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if len(g.order) != 3 {
		t.Fatalf("expected 3 attempts, got %d", len(g.order))
	}
}

func TestNoRetryOn400AndRetriesExhausted(t *testing.T) {
	g := &gateClient{errs: []error{&StatusError{Code: 400}}}
	l := NewLimited(g, LimitOptions{MaxRetries: 2, BaseBackoff: time.Millisecond})
	if _, err := l.ChooseTool(context.Background(), "", "x", nil); err == nil || len(g.order) != 1 {
		t.Fatalf("400 must not be retried: err=%v attempts=%d", err, len(g.order))
	}

	g2 := &gateClient{errs: []error{&StatusError{Code: 429}, &StatusError{Code: 429}, &StatusError{Code: 429}}}
	l2 := NewLimited(g2, LimitOptions{MaxRetries: 2, BaseBackoff: time.Millisecond})
	if _, err := l2.ChooseTool(context.Background(), "", "x", nil); err == nil || len(g2.order) != 3 {
		t.Fatalf("expected failure after 3 attempts, err=%v attempts=%d", err, len(g2.order))
	}
}

func TestContextFromModelFields(t *testing.T) {
	cases := []map[string]any{
		{"max_model_len": float64(32768)},
		{"context_length": float64(32768)},
		{"meta": map[string]any{"n_ctx": float64(32768)}},
	}
	for _, c := range cases {
		if contextFromModel(c) != 32768 {
			t.Fatalf("not detected from %v", c)
		}
	}
	if contextFromModel(map[string]any{"id": "x"}) != 0 {
		t.Fatal("expected 0 when no context field")
	}
}
