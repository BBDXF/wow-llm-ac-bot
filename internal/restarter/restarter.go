// Package restarter schedules delayed restarts from the dashboard, in the
// one-click image only (the entrypoint restarts a gateway that exits, and
// restarts worldserver when the restart marker exists).
package restarter

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"time"
)

type Restarter struct {
	console string   // worldserver console FIFO
	marker  string   // "restart worldserver instead of exiting" marker
	extra   []string // files removed when a server restart is cancelled (pending rename SQL)

	mu      sync.Mutex
	gateway *time.Timer
	gwAt    time.Time
	srvAt   time.Time
}

func New(console, marker string, extra ...string) *Restarter {
	return &Restarter{console: console, marker: marker, extra: extra}
}

func seconds(d time.Duration) int {
	s := int(d.Seconds())
	if s < 5 {
		s = 5
	}
	return s
}

// Gateway asks this process to exit after delay (the entrypoint restarts it).
func (r *Restarter) Gateway(delay time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gateway != nil {
		r.gateway.Stop()
	}
	r.gwAt = time.Now().Add(delay)
	r.gateway = time.AfterFunc(delay, func() {
		if p, err := os.FindProcess(os.Getpid()); err == nil {
			_ = p.Signal(syscall.SIGTERM)
		}
	})
}

// Server stops worldserver after delay (players get AzerothCore's own
// countdown); the entrypoint then starts everything again.
func (r *Restarter) Server(delay time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := seconds(delay)
	if err := os.WriteFile(r.marker, []byte(time.Now().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return fmt.Errorf("writing marker: %w", err)
	}
	if err := os.WriteFile(r.console, []byte(fmt.Sprintf("server shutdown %d\n", s)), 0o644); err != nil {
		return fmt.Errorf("writing console: %w", err)
	}
	r.srvAt = time.Now().Add(time.Duration(s) * time.Second)
	return nil
}

// Cancel drops a pending restart ("gateway" or "server").
func (r *Restarter) Cancel(target string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch target {
	case "gateway":
		if r.gateway != nil {
			r.gateway.Stop()
			r.gateway = nil
		}
		r.gwAt = time.Time{}
	case "server":
		_ = os.Remove(r.marker)
		for _, f := range r.extra {
			_ = os.Remove(f)
		}
		r.srvAt = time.Time{}
		return os.WriteFile(r.console, []byte("server shutdown cancel\n"), 0o644)
	default:
		return fmt.Errorf("unknown target %q", target)
	}
	return nil
}

// Pending returns the scheduled restart times (unix seconds, 0 = none).
func (r *Restarter) Pending() map[string]int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]int64{"gateway": 0, "server": 0}
	if !r.gwAt.IsZero() && r.gwAt.After(time.Now()) {
		out["gateway"] = r.gwAt.Unix()
	}
	if !r.srvAt.IsZero() && r.srvAt.After(time.Now()) {
		out["server"] = r.srvAt.Unix()
	}
	return out
}
