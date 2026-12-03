package storage_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	rt "openice/internal/runtime"
	"openice/internal/storage"
)

func TestExistingRecordsAndTransactionRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sqlite")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	// Seed the schema created by the original runtime.Open.
	for _, stmt := range []string{
		"CREATE TABLE records (id integer PRIMARY KEY AUTOINCREMENT, package text, enabled numeric, config text, switches text, approved_archive text)",
		"CREATE UNIQUE INDEX idx_records_package ON records(package)",
		`INSERT INTO records VALUES (27, 'test.plugin', 1, '{"value":3}', '{"GET /info":true}', 'old-digest')`,
	} {
		if _, err := old.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	ctx := context.Background()
	want := rt.Record{ID: 27, Package: "test.plugin", Enabled: true, Config: `{"value":3}`, Switches: `{"GET /info":true}`, ApprovedArchive: "old-digest"}
	defaults := rt.Record{Package: want.Package, Config: "{}", Switches: "{}"}
	s, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.LoadOrCreate(ctx, defaults); err != nil || got != want {
		t.Fatalf("existing record = %+v, %v; want %+v", got, err, want)
	}
	other, err := s.LoadOrCreate(ctx, rt.Record{Package: "test.other", Config: "{}", Switches: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	fail := errors.New("abort batch")
	err = s.Transaction(ctx, func(tx rt.StateTx) error {
		if err := tx.Disable(want.ID); err != nil {
			return err
		}
		if err := tx.Enable(other.ID, "new-digest"); err != nil {
			return err
		}
		return fail
	})
	if !errors.Is(err, fail) {
		t.Fatalf("transaction error = %v; want %v", err, fail)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for _, state := range []rt.Record{want, other} {
		if got, err := reopened.LoadOrCreate(ctx, rt.Record{Package: state.Package}); err != nil || got != state {
			t.Fatalf("state after rollback = %+v, %v; want %+v", got, err, state)
		}
	}
}
