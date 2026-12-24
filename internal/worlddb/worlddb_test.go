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

	rows := sqlmock.NewRows([]string{"entry", "name", "description", "stackable", "maxcount"}).
		AddRow(6948, "Hearthstone", "", 1, 0)
	mock.ExpectQuery(`SELECT entry, name, description, COALESCE\(stackable, 1\), COALESCE\(maxcount, 0\) FROM item_template`).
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

func TestSearchPlayerCharacters(t *testing.T) {
	d, mock := newMock(t)

	rows := sqlmock.NewRows([]string{"guid", "name", "username", "level", "money", "online", "class", "race"}).
		AddRow(2000001, "小德之神", "PLAYER2", 6, 1057, 1, 3, 10).
		AddRow(1004, "Hello", "PLAYER1", 3, 201, 0, 1, 1)
	mock.ExpectQuery(`SELECT c\.guid, c\.name, a\.username, c\.level, c\.money, c\.online, c\.class, c\.race.*WHERE a\.username NOT LIKE 'RNDBOT%' AND a\.username <> \? AND \(c\.name LIKE \? OR a\.username LIKE \?\).*LIMIT 20`).
		WithArgs(AHBotAccount, "%小德%", "%小德%").
		WillReturnRows(rows)

	list, err := d.SearchPlayerCharacters(context.Background(), "小德")
	if err != nil {
		t.Fatalf("SearchPlayerCharacters: %v", err)
	}
	if len(list) != 2 || list[0].Name != "小德之神" || !list[0].Online || list[0].Money != 1057 || list[1].Online {
		t.Fatalf("unexpected characters: %+v", list)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestSearchPlayerCharactersEmpty(t *testing.T) {
	d, mock := newMock(t)

	mock.ExpectQuery(`SELECT c\.guid, c\.name, a\.username`).
		WithArgs(AHBotAccount, "%x%", "%x%").
		WillReturnRows(sqlmock.NewRows([]string{"guid", "name", "username", "level", "money", "online", "class", "race"}))

	list, err := d.SearchPlayerCharacters(context.Background(), "x")
	if err != nil {
		t.Fatalf("SearchPlayerCharacters: %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", list)
	}
}

func TestFindPlayerCharacter(t *testing.T) {
	d, mock := newMock(t)

	rows := sqlmock.NewRows([]string{"guid", "name", "username", "level", "money", "online", "class", "race"}).
		AddRow(2000001, "小德之神", "PLAYER2", 6, 1057, 1, 3, 10)
	mock.ExpectQuery(`SELECT c\.guid, c\.name, a\.username.*WHERE c\.name = \? AND a\.username NOT LIKE 'RNDBOT%' AND a\.username <> \? LIMIT 1`).
		WithArgs("小德之神", AHBotAccount).
		WillReturnRows(rows)

	ch, err := d.FindPlayerCharacter(context.Background(), "小德之神")
	if err != nil {
		t.Fatalf("FindPlayerCharacter: %v", err)
	}
	if ch.Guid != 2000001 || ch.Account != "PLAYER2" || !ch.Online {
		t.Fatalf("unexpected character: %+v", ch)
	}
}

func TestFindPlayerCharacterNotFound(t *testing.T) {
	d, mock := newMock(t)

	mock.ExpectQuery(`SELECT c\.guid, c\.name, a\.username`).
		WithArgs("Nobody", AHBotAccount).
		WillReturnRows(sqlmock.NewRows([]string{"guid", "name", "username", "level", "money", "online", "class", "race"}))

	_, err := d.FindPlayerCharacter(context.Background(), "Nobody")
	if err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}
