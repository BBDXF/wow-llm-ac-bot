// Package levelmgr keeps the random bots' level distribution centred on the
// real players: 60% of bots within ±10 levels of the players' average level,
// 10% below that band, the rest (30%) above it. It rewrites playerbots'
// LevelBrackets section in playerbots.conf and asks worldserver to reload its
// config (playerbots re-reads the brackets on ".reload config"), so no server
// code is touched. One-click image only (needs the conf path and the console).
package levelmgr

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"sync"
	"time"
)

// Range is one level bracket and the share of bots (percent) that belongs in it.
type Range struct {
	Lower int `json:"lower"`
	Upper int `json:"upper"`
	Pct   int `json:"pct"`
}

const (
	maxLevel = 80
	band     = 10 // the middle bracket is avg-10 .. avg+10
	pctLow   = 10
	pctMid   = 60
	pctHigh  = 30
)

// Plan returns the brackets for a given real-player average level. A bracket
// that would be empty (average near 1 or 80) is dropped and its share goes to
// the middle one, so the shares always add up to 100.
func Plan(avg int) []Range {
	if avg < 1 {
		avg = 1
	}
	if avg > maxLevel {
		avg = maxLevel
	}
	lo, hi := avg-band, avg+band
	if lo < 1 {
		lo = 1
	}
	if hi > maxLevel {
		hi = maxLevel
	}
	mid := pctMid
	var out []Range
	if lo > 1 {
		out = append(out, Range{1, lo - 1, pctLow})
	} else {
		mid += pctLow
	}
	midAt := len(out)
	out = append(out, Range{lo, hi, 0})
	if hi < maxLevel {
		out = append(out, Range{hi + 1, maxLevel, pctHigh})
	} else {
		mid += pctHigh
	}
	out[midAt].Pct = mid
	return out
}

func replaceOne(conf, key string, value int) (string, error) {
	re := regexp.MustCompile(`(?m)^(` + regexp.QuoteMeta(key) + `[ \t]*=[ \t]*)[^\r\n]*$`)
	if !re.MatchString(conf) {
		return conf, fmt.Errorf("playerbots.conf has no %s line", key)
	}
	return re.ReplaceAllString(conf, fmt.Sprintf("${1}%d", value)), nil
}

// Apply rewrites the LevelBrackets lines of a playerbots.conf text: enables
// the feature, turns the built-in dynamic mode off and writes the brackets for
// both factions. It fails (without partial output) if a key is missing.
func Apply(conf string, rs []Range) (string, error) {
	var err error
	set := func(key string, v int) {
		if err == nil {
			conf, err = replaceOne(conf, key, v)
		}
	}
	const p = "Playerbots.LevelBrackets."
	set(p+"Enabled", 1)
	set(p+"Dynamic.UseDynamicDistribution", 0)
	set(p+"NumRanges", len(rs))
	for _, f := range []string{"Alliance", "Horde"} {
		for i, r := range rs {
			k := fmt.Sprintf("%s%s.Range%d.", p, f, i+1)
			set(k+"Lower", r.Lower)
			set(k+"Upper", r.Upper)
			set(k+"Pct", r.Pct)
		}
	}
	return conf, err
}

// Source reports the real players' level: the average over online real
// players, or over all real characters when nobody is online; n == 0 means
// there are no real characters yet.
type Source interface {
	AvgLevel(ctx context.Context) (avg float64, n int, err error)
}

// Files abstracts the config file and the "reload config" console command.
type Files struct {
	Read   func() (string, error)
	Write  func(string) error
	Reload func(ctx context.Context) error
}

// Result describes one computed (and possibly applied) distribution.
type Result struct {
	Avg     int     `json:"avg"`     // real players' average level (1 when none yet)
	Players int     `json:"players"` // characters the average covers
	Plan    []Range `json:"plan"`
	Applied bool    `json:"applied"`
	At      int64   `json:"at,omitempty"` // unix seconds of the last apply
}

// Manager computes the plan and writes it on demand (server start, dashboard
// button). It never runs on a timer: re-levelling bots is disruptive.
type Manager struct {
	Src   Source
	Files Files

	mu   sync.Mutex
	last Result
}

// Preview computes the plan for the current players without changing anything.
func (m *Manager) Preview(ctx context.Context) (Result, error) {
	avg, n, err := m.Src.AvgLevel(ctx)
	if err != nil {
		return Result{}, err
	}
	lvl := 1
	if n > 0 {
		lvl = int(avg + 0.5)
	}
	return Result{Avg: lvl, Players: n, Plan: Plan(lvl)}, nil
}

// Last returns the most recent successful Apply of this process (zero value if none).
func (m *Manager) Last() Result {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// Apply computes the plan, rewrites playerbots.conf and asks worldserver to
// reload its config.
func (m *Manager) Apply(ctx context.Context) (Result, error) {
	r, err := m.Preview(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("reading player levels: %w", err)
	}
	conf, err := m.Files.Read()
	if err != nil {
		return Result{}, fmt.Errorf("reading config: %w", err)
	}
	out, err := Apply(conf, r.Plan)
	if err != nil {
		return Result{}, err
	}
	if err := m.Files.Write(out); err != nil {
		return Result{}, fmt.Errorf("writing config: %w", err)
	}
	if err := m.Files.Reload(ctx); err != nil {
		return Result{}, fmt.Errorf("reload config: %w", err)
	}
	r.Applied, r.At = true, time.Now().Unix()
	m.mu.Lock()
	m.last = r
	m.mu.Unlock()
	log.Printf("levelmgr: real players' average level %d (%d characters) -> bot level brackets %v", r.Avg, r.Players, r.Plan)
	return r, nil
}

// ApplyWhenReady retries Apply (the database may still be starting right after
// a server start) every interval, up to tries times.
func (m *Manager) ApplyWhenReady(ctx context.Context, every time.Duration, tries int) error {
	var err error
	for i := 0; i < tries; i++ {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, err = m.Apply(cctx)
		cancel()
		if err == nil {
			return nil
		}
		log.Printf("levelmgr: %v (retrying)", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(every):
		}
	}
	return err
}
