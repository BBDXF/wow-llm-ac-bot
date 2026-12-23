// Package worlddb provides read-only lookups against AzerothCore's
// acore_world database (quest_template, item_template, ...). This is a
// direct DB connection, NOT routed through mod-llm-bridge/WebSocket -- see
// docs/design.md section 6.2 gap 2 for why static game knowledge queries
// are deliberately kept off the AC bridge.
package worlddb

import (
	"context"
	"database/sql"
	"fmt"

	_ "github.com/go-sql-driver/mysql"
)

type DB struct {
	sql *sql.DB
}

// Open opens a connection pool using a go-sql-driver/mysql DSN. The
// supplied account should be read-only; this package never writes.
func Open(dsn string) (*DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("worlddb: opening connection: %w", err)
	}
	return &DB{sql: db}, nil
}

func (d *DB) Close() error { return d.sql.Close() }

type Quest struct {
	ID         uint32 `json:"id"`
	Title      string `json:"title"`
	Details    string `json:"details"`
	Objectives string `json:"objectives"`
	LogDesc    string `json:"logDescription"`
}

// LookupQuest returns the quest with the given entry id, or sql.ErrNoRows
// if it doesn't exist.
func (d *DB) LookupQuest(ctx context.Context, questID uint32) (Quest, error) {
	row := d.sql.QueryRowContext(ctx,
		`SELECT ID, Title, Details, Objectives, LogDescription FROM quest_template WHERE ID = ?`,
		questID,
	)
	var q Quest
	if err := row.Scan(&q.ID, &q.Title, &q.Details, &q.Objectives, &q.LogDesc); err != nil {
		return Quest{}, err
	}
	return q, nil
}

type Item struct {
	Entry       uint32 `json:"entry"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// LookupItem returns the item with the given entry id, or sql.ErrNoRows if
// it doesn't exist.
func (d *DB) LookupItem(ctx context.Context, entry uint32) (Item, error) {
	row := d.sql.QueryRowContext(ctx,
		`SELECT entry, name, description FROM item_template WHERE entry = ?`,
		entry,
	)
	var it Item
	if err := row.Scan(&it.Entry, &it.Name, &it.Description); err != nil {
		return Item{}, err
	}
	return it, nil
}

// Player is one online human character (dashboard only).
type Player struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Level   int    `json:"level"`
	Class   int    `json:"class"`
	Race    int    `json:"race"`
	Map     int    `json:"map"`
	Zone    int    `json:"zone"`
}

// OnlinePlayers lists online characters whose account is not a playerbots
// random-bot account (username RNDBOT*). Uses the standard AzerothCore
// schemas acore_characters / acore_auth on the same MySQL server.
func (d *DB) OnlinePlayers(ctx context.Context) ([]Player, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT a.username, c.name, c.level, c.class, c.race, c.map, c.zone
		 FROM acore_characters.characters c
		 JOIN acore_auth.account a ON a.id = c.account
		 WHERE c.online = 1 AND a.username NOT LIKE 'RNDBOT%'
		 ORDER BY c.name LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Player{}
	for rows.Next() {
		var p Player
		if err := rows.Scan(&p.Account, &p.Name, &p.Level, &p.Class, &p.Race, &p.Map, &p.Zone); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
