package worlddb

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func newMock(t *testing.T) (*DB, sqlmock.Sqlmock) {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	t.Cleanup(func() { mockDB.Close() })
	return &DB{sql: mockDB}, mock
}

func TestLookupQuestFound(t *testing.T) {
	d, mock := newMock(t)

	rows := sqlmock.NewRows([]string{"ID", "Title", "Details", "Objectives", "LogDescription"}).
		AddRow(12345, "Wolves at the Door", "Kill wolves.", "Kill 10 wolves.", "Kill wolves near town.")
	mock.ExpectQuery("SELECT ID, Title, Details, Objectives, LogDescription FROM quest_template").
		WithArgs(uint32(12345)).
		WillReturnRows(rows)

	q, err := d.LookupQuest(context.Background(), 12345)
	if err != nil {
		t.Fatalf("LookupQuest: %v", err)
	}
	if q.Title != "Wolves at the Door" {
		t.Fatalf("unexpected quest: %+v", q)
	}
}

func TestLookupQuestNotFound(t *testing.T) {
	d, mock := newMock(t)

	mock.ExpectQuery("SELECT ID, Title, Details, Objectives, LogDescription FROM quest_template").
		WithArgs(uint32(999)).
		WillReturnError(sql.ErrNoRows)

	_, err := d.LookupQuest(context.Background(), 999)
	if err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestLookupItemFound(t *testing.T) {
	d, mock := newMock(t)

	rows := sqlmock.NewRows([]string{"entry", "name", "description"}).
		AddRow(6948, "Hearthstone", "")
	mock.ExpectQuery("SELECT entry, name, description FROM item_template").
		WithArgs(uint32(6948)).
		WillReturnRows(rows)

	it, err := d.LookupItem(context.Background(), 6948)
	if err != nil {
		t.Fatalf("LookupItem: %v", err)
	}
	if it.Name != "Hearthstone" {
		t.Fatalf("unexpected item: %+v", it)
	}
}

func TestOnlinePlayersExcludesBotsAndAHBotByAccount(t *testing.T) {
	d, mock := newMock(t)

	rows := sqlmock.NewRows([]string{"username", "name", "level", "class", "race", "map", "zone"}).
		AddRow("PLAYER1", "Thrall", 80, 1, 2, 1, 12)
	mock.ExpectQuery(`SELECT a\.username, c\.name, c\.level, c\.class, c\.race, c\.map, c\.zone.*WHERE c\.online = 1 AND a\.username NOT LIKE 'RNDBOT%' AND a\.username <> \?`).
		WithArgs(AHBotAccount).
		WillReturnRows(rows)

	ps, err := d.OnlinePlayers(context.Background())
	if err != nil {
		t.Fatalf("OnlinePlayers: %v", err)
	}
	if len(ps) != 1 || ps[0].Name != "Thrall" {
		t.Fatalf("unexpected players: %+v", ps)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestRealAvgLevelExcludesBotsAndAHBotByAccount(t *testing.T) {
	d, mock := newMock(t)

	// Online query returns zero real characters -> falls back to all characters.
	rows := sqlmock.NewRows([]string{"avg", "n"}).AddRow(0.0, 0)
	mock.ExpectQuery(`SELECT COALESCE\(AVG\(c\.level\), 0\), COUNT\(\*\).*a\.username NOT LIKE 'RNDBOT%'.*a\.username <> \? AND c\.online = 1`).
		WithArgs(AHBotAccount).
		WillReturnRows(rows)
	rowsAll := sqlmock.NewRows([]string{"avg", "n"}).AddRow(42.5, 2)
	mock.ExpectQuery(`SELECT COALESCE\(AVG\(c\.level\), 0\), COUNT\(\*\).*a\.username NOT LIKE 'RNDBOT%'.*a\.username <> \? *$`).
		WithArgs(AHBotAccount).
		WillReturnRows(rowsAll)

	avg, n, err := d.RealAvgLevel(context.Background())
	if err != nil {
		t.Fatalf("RealAvgLevel: %v", err)
	}
	if avg != 42.5 || n != 2 {
		t.Fatalf("RealAvgLevel = %v, %d; want 42.5, 2", avg, n)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}
