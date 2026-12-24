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
	"time"
)

// Range is one level bracket and the share of bots (percent) that belongs in it.
type Range struct{ Lower, Upper, Pct int }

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

// Threshold is how far (in levels) the average must move before the brackets
// are rewritten again, so bots are not re-levelled every time a player levels up.
const Threshold = 3

// Run checks every interval until ctx ends and applies a new plan when the
// average moved by at least Threshold levels (the first successful check
// always applies).
func Run(ctx context.Context, src Source, f Files, every time.Duration) {
	applied := -1000
	check := func() time.Duration {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		avg, n, err := src.AvgLevel(cctx)
		if err != nil {
			log.Printf("levelmgr: reading player levels: %v (will retry)", err)
			return 30 * time.Second // database not up yet right after a start
		}
		lvl := 1
		if n > 0 {
			lvl = int(avg + 0.5)
		}
		if d := lvl - applied; d < Threshold && d > -Threshold {
			return every
		}
		conf, err := f.Read()
		if err != nil {
			log.Printf("levelmgr: reading config: %v", err)
			return every
		}
		plan := Plan(lvl)
		out, err := Apply(conf, plan)
		if err != nil {
			log.Printf("levelmgr: %v", err)
			applied = lvl // do not retry every tick; the file will not change
			return every
		}
		if err := f.Write(out); err != nil {
			log.Printf("levelmgr: writing config: %v", err)
			return every
		}
		if err := f.Reload(cctx); err != nil {
			log.Printf("levelmgr: reload config: %v", err)
		}
		applied = lvl
		log.Printf("levelmgr: real players' average level %d (%d characters) -> bot level brackets %v", lvl, n, plan)
		return every
	}
	next := check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
			next = check()
		}
	}
}
