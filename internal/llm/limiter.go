package llm

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// StatusError is a non-200 response from the LLM API.
type StatusError struct {
	Code       int
	Body       string
	RetryAfter time.Duration
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("llm: unexpected status %d: %s", e.Code, e.Body)
}

func (e *StatusError) retryable() bool { return e.Code == 429 || e.Code >= 500 }

func parseRetryAfter(v string) time.Duration {
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return 0
}

// Priority orders waiting requests when the API's concurrency limit is
// saturated; higher runs first.
type Priority int

const (
	PriorityAmbient Priority = iota
	PriorityPartyUnaddressed
	PriorityPartyAddressed
	PriorityWhisper
)

type priorityKey struct{}

// WithPriority tags ctx so Limited schedules the request accordingly.
func WithPriority(ctx context.Context, p Priority) context.Context {
	return context.WithValue(ctx, priorityKey{}, p)
}

func priorityOf(ctx context.Context) Priority {
	if p, ok := ctx.Value(priorityKey{}).(Priority); ok {
		return p
	}
	return PriorityPartyAddressed
}

// ErrQueueFull is returned when a request is shed because too many are
// already waiting for a free slot.
var ErrQueueFull = errors.New("llm: request queue full, request dropped")

// LimitOptions configures Limited.
type LimitOptions struct {
	MaxConcurrency int // simultaneous in-flight requests (<=0 -> 4)
	MaxQueue       int // waiting requests allowed beyond that (<=0 -> 32)
	MaxRetries     int // retries on 429/5xx (<0 -> 0; default 2 via NewLimited)
	BaseBackoff    time.Duration
}

// Limited wraps a Client with: a global concurrency cap, a bounded
// priority queue (whispers before addressed party lines before unaddressed
// ones before ambient events; when full the lowest-priority, oldest waiter
// is shed), and retry with backoff on 429/5xx honoring Retry-After. Queue
// time counts against the caller's ctx deadline, so stale requests expire
// instead of answering a conversation that moved on.
type Limited struct {
	inner Client
	opts  LimitOptions

	mu      sync.Mutex
	active  int
	waiters *list.List // of *waiter, FIFO per insertion
}

type waiter struct {
	prio  Priority
	ready chan error // receives nil when granted, or an error when shed
}

func NewLimited(inner Client, opts LimitOptions) *Limited {
	if opts.MaxConcurrency <= 0 {
		opts.MaxConcurrency = 4
	}
	if opts.MaxQueue <= 0 {
		opts.MaxQueue = 32
	}
	if opts.MaxRetries < 0 {
		opts.MaxRetries = 0
	}
	if opts.BaseBackoff <= 0 {
		opts.BaseBackoff = time.Second
	}
	return &Limited{inner: inner, opts: opts, waiters: list.New()}
}

func (l *Limited) ChooseTool(ctx context.Context, systemPrompt, userMessage string, tools []Tool) (ToolCall, error) {
	var lastErr error
	for attempt := 0; ; attempt++ {
		if err := l.acquire(ctx); err != nil {
			return ToolCall{}, err
		}
		tc, err := l.inner.ChooseTool(ctx, systemPrompt, userMessage, tools)
		l.release()
		if err == nil {
			return tc, nil
		}
		lastErr = err

		var se *StatusError
		if !errors.As(err, &se) || !se.retryable() || attempt >= l.opts.MaxRetries {
			return ToolCall{}, lastErr
		}
		wait := se.RetryAfter
		if wait <= 0 {
			wait = l.opts.BaseBackoff << attempt
		}
		if wait > 10*time.Second {
			wait = 10 * time.Second
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ToolCall{}, fmt.Errorf("%w (gave up retrying: %v)", lastErr, ctx.Err())
		}
	}
}

func (l *Limited) acquire(ctx context.Context) error {
	l.mu.Lock()
	if l.active < l.opts.MaxConcurrency {
		l.active++
		l.mu.Unlock()
		return nil
	}

	w := &waiter{prio: priorityOf(ctx), ready: make(chan error, 1)}
	if l.waiters.Len() >= l.opts.MaxQueue {
		// Shed the lowest-priority, oldest waiter -- or the newcomer if it
		// is not better than that.
		victim := l.lowestWaiter()
		if victim == nil || victim.Value.(*waiter).prio >= w.prio {
			l.mu.Unlock()
			return ErrQueueFull
		}
		victim.Value.(*waiter).ready <- ErrQueueFull
		l.waiters.Remove(victim)
	}
	elem := l.waiters.PushBack(w)
	l.mu.Unlock()

	select {
	case err := <-w.ready:
		return err
	case <-ctx.Done():
		l.mu.Lock()
		select {
		case err := <-w.ready: // granted/shed concurrently with expiry
			l.mu.Unlock()
			if err == nil {
				l.release() // we won't use the slot
			}
			return ctx.Err()
		default:
		}
		l.waiters.Remove(elem)
		l.mu.Unlock()
		return fmt.Errorf("llm: gave up waiting for a free slot: %w", ctx.Err())
	}
}

func (l *Limited) release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if best := l.highestWaiter(); best != nil {
		w := best.Value.(*waiter)
		l.waiters.Remove(best)
		w.ready <- nil // slot handed over; active count unchanged
		return
	}
	l.active--
}

// highestWaiter: highest priority, earliest among equals.
func (l *Limited) highestWaiter() *list.Element {
	var best *list.Element
	for e := l.waiters.Front(); e != nil; e = e.Next() {
		if best == nil || e.Value.(*waiter).prio > best.Value.(*waiter).prio {
			best = e
		}
	}
	return best
}

// lowestWaiter: lowest priority, earliest among equals.
func (l *Limited) lowestWaiter() *list.Element {
	var worst *list.Element
	for e := l.waiters.Front(); e != nil; e = e.Next() {
		if worst == nil || e.Value.(*waiter).prio < worst.Value.(*waiter).prio {
			worst = e
		}
	}
	return worst
}

// Stats reports how many requests are in flight and how many are waiting.
func (l *Limited) Stats() (active, waiting int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.active, l.waiters.Len()
}
