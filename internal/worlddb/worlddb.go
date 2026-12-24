// Package worlddb provides read-only lookups against AzerothCore's
// acore_world database (quest_template, item_template, ...) and the
// acore_characters/acore_auth databases (online players, character search
// for the GM tool page). This is a direct DB connection, NOT routed through
// mod-llm-bridge/WebSocket -- see docs/design.md section 6.2 gap 2 for why
// static game knowledge queries are deliberately kept off the AC bridge.
// The connection is SELECT-only: game state changes go through the
// worldserver console (internal/botctl), never through this package.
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
	Stackable   int    `json:"stackable"`
	MaxCount    int    `json:"maxcount"`
}

// LookupItem returns the item with the given entry id, or sql.ErrNoRows if
// it doesn't exist. Stackable defaults to 1 and MaxCount to 0 (unlimited)
// when the columns are NULL, matching how the core treats them.
func (d *DB) LookupItem(ctx context.Context, entry uint32) (Item, error) {
	row := d.sql.QueryRowContext(ctx,
		`SELECT entry, name, description, COALESCE(stackable, 1), COALESCE(maxcount, 0) FROM item_template WHERE entry = ?`,
		entry,
	)
	var it Item
	if err := row.Scan(&it.Entry, &it.Name, &it.Description, &it.Stackable, &it.MaxCount); err != nil {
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

// AHBotAccount is the dedicated account of the auction-house bot character
// (created by docker/allinone-entrypoint.sh's ensure_ahbot). Its character is
// not a human player and must be ignored by player/level statistics. Filtering
// by account name (not character guid) keeps this independent of which guid
// AUTO_INCREMENT assigns the Ahbot character.
const AHBotAccount = "AHBOT"

// OnlinePlayers lists online characters whose account is neither a playerbots
// random-bot account (username RNDBOT*) nor the auction-house bot account.
// Uses the standard AzerothCore schemas acore_characters / acore_auth on the
// same MySQL server.
func (d *DB) OnlinePlayers(ctx context.Context) ([]Player, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT a.username, c.name, c.level, c.class, c.race, c.map, c.zone
		 FROM acore_characters.characters c
		 JOIN acore_auth.account a ON a.id = c.account
		 WHERE c.online = 1 AND a.username NOT LIKE 'RNDBOT%' AND a.username <> ?
		 ORDER BY c.name LIMIT 200`, AHBotAccount)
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

// RealAvgLevel is the average level of real (non-RNDBOT, non-AHBOT)
// characters: online ones when anybody is online, otherwise all of them. n is
// how many characters the average covers (0 = none yet).
func (d *DB) RealAvgLevel(ctx context.Context) (avg float64, n int, err error) {
	const q = `SELECT COALESCE(AVG(c.level), 0), COUNT(*)
		 FROM acore_characters.characters c JOIN acore_auth.account a ON a.id = c.account
		 WHERE a.username NOT LIKE 'RNDBOT%%' AND a.username <> ? %s`
	if err = d.sql.QueryRowContext(ctx, fmt.Sprintf(q, "AND c.online = 1"), AHBotAccount).Scan(&avg, &n); err != nil || n > 0 {
		return avg, n, err
	}
	err = d.sql.QueryRowContext(ctx, fmt.Sprintf(q, ""), AHBotAccount).Scan(&avg, &n)
	return avg, n, err
}

// BotChar is one playerbots random-bot character (dashboard rename page).
type BotChar struct {
	Guid  uint32 `json:"guid"`
	Name  string `json:"name"`
	Class int    `json:"class"`
	Race  int    `json:"race"`
	Level int    `json:"level"`
}

// BotChars lists random-bot characters (accounts RNDBOT*), up to 2000.
func (d *DB) BotChars(ctx context.Context) ([]BotChar, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT c.guid, c.name, c.class, c.race, c.level
		 FROM acore_characters.characters c JOIN acore_auth.account a ON a.id = c.account
		 WHERE a.username LIKE 'RNDBOT%' ORDER BY c.guid LIMIT 2000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BotChar{}
	for rows.Next() {
		var b BotChar
		if err := rows.Scan(&b.Guid, &b.Name, &b.Class, &b.Race, &b.Level); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// NameTaken reports which of names already belong to a character whose guid
// is not in except (used to refuse duplicate names before a rename).
func (d *DB) NameTaken(ctx context.Context, name string, guid uint32) (bool, error) {
	var n int
	err := d.sql.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM acore_characters.characters WHERE name = ? AND guid <> ?`, name, guid).Scan(&n)
	return n > 0, err
}

// PlayerCharacter is one real (non-bot) character shown in the GM tool page.
// Money is in copper (1 gold = 10000 copper).
type PlayerCharacter struct {
	Guid    uint32 `json:"guid"`
	Name    string `json:"name"`
	Account string `json:"account"`
	Level   int    `json:"level"`
	Money   uint32 `json:"money"`
	Online  bool   `json:"online"`
	Class   int    `json:"class"`
	Race    int    `json:"race"`
}

const playerCharacterCols = `SELECT c.guid, c.name, a.username, c.level, c.money, c.online, c.class, c.race
		 FROM acore_characters.characters c
		 JOIN acore_auth.account a ON a.id = c.account`

func scanPlayerCharacter(sc interface{ Scan(...any) error }) (PlayerCharacter, error) {
	var p PlayerCharacter
	var online int
	if err := sc.Scan(&p.Guid, &p.Name, &p.Account, &p.Level, &p.Money, &online, &p.Class, &p.Race); err != nil {
		return PlayerCharacter{}, err
	}
	p.Online = online != 0
	return p, nil
}

// SearchPlayerCharacters finds up to 20 real characters whose name or
// account contains q (online first, then highest level). Accounts RNDBOT*
// (random bots) and AHBOT (auction house bot) are excluded.
func (d *DB) SearchPlayerCharacters(ctx context.Context, q string) ([]PlayerCharacter, error) {
	rows, err := d.sql.QueryContext(ctx,
		playerCharacterCols+`
		 WHERE a.username NOT LIKE 'RNDBOT%' AND a.username <> ? AND (c.name LIKE ? OR a.username LIKE ?)
		 ORDER BY c.online DESC, c.level DESC, c.name LIMIT 20`,
		AHBotAccount, "%"+q+"%", "%"+q+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlayerCharacter{}
	for rows.Next() {
		p, err := scanPlayerCharacter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// FindPlayerCharacter returns the real character with exactly the given
// name, or sql.ErrNoRows if it does not exist (or is a bot).
func (d *DB) FindPlayerCharacter(ctx context.Context, name string) (PlayerCharacter, error) {
	row := d.sql.QueryRowContext(ctx,
		playerCharacterCols+`
		 WHERE c.name = ? AND a.username NOT LIKE 'RNDBOT%' AND a.username <> ? LIMIT 1`,
		name, AHBotAccount)
	return scanPlayerCharacter(row)
}
