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
