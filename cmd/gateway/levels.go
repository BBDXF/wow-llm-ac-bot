package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/BBDXF/wow-llm-ac-bot/internal/botctl"
	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/levelmgr"
	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

// newLevelMgr builds the bot-level manager of the one-click image, or nil when
// its files are not configured (WOW_PLAYERBOTS_CONF, WOW_AC_CONSOLE).
func newLevelMgr(db *worlddb.DB) *levelmgr.Manager {
	confPath, console := os.Getenv("WOW_PLAYERBOTS_CONF"), os.Getenv("WOW_AC_CONSOLE")
	if db == nil || confPath == "" || console == "" {
		return nil
	}
	return &levelmgr.Manager{
		Src: levelSource{db},
		Files: levelmgr.Files{
			Read:   func() (string, error) { b, err := os.ReadFile(confPath); return string(b), err },
			Write:  func(s string) error { return os.WriteFile(confPath, []byte(s), 0o644) },
			Reload: func(ctx context.Context) error { return botctl.Console{Path: console}.Run(ctx, "reload config") },
		},
	}
}

// runLevels implements "gateway levels": the entrypoint calls it after every
// worldserver start to centre the bots' levels on the real players once. It
// waits for the database to come up and exits when done.
func runLevels() int {
	cfg := config.Default()
	config.ApplyEnv(&cfg)
	dsn := cfg.Database.ResolvedDSN()
	if dsn == "" {
		log.Println("levels: no database DSN")
		return 1
	}
	db, err := worlddb.Open(dsn)
	if err != nil {
		log.Printf("levels: %v", err)
		return 1
	}
	defer db.Close()
	m := newLevelMgr(db)
	if m == nil {
		log.Println("levels: WOW_PLAYERBOTS_CONF / WOW_AC_CONSOLE not set")
		return 1
	}
	if err := m.ApplyWhenReady(context.Background(), 15*time.Second, 80); err != nil {
		log.Printf("levels: giving up: %v", err)
		return 1
	}
	return 0
}

// levelSource adapts worlddb to levelmgr.Source.
type levelSource struct{ db *worlddb.DB }

func (l levelSource) AvgLevel(ctx context.Context) (float64, int, error) {
	return l.db.RealAvgLevel(ctx)
}
