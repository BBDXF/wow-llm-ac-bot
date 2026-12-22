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
