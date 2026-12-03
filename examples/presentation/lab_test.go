package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestLabPowerPersistsAndRejectsInvalidActions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lab.sqlite")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	lab, err := openLab(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const id = "backup-node"
	if err = lab.power(ctx, id, "shutdown"); err == nil {
		t.Fatal("shutting down a powered-off VM must fail")
	}
	for _, op := range []string{"start", "pause", "resume", "restart", "shutdown", "start"} {
		if err = lab.power(ctx, id, op); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err = sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	reopenedSQL, err := reopened.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopenedSQL.Close() })
	restarted, err := openLab(ctx, reopened)
	if err != nil {
		t.Fatal(err)
	}
	list, err := restarted.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, vm := range list {
		if vm.ID == id {
			if vm.State != "running" || vm.LastAction != "start" {
				t.Fatalf("power state was not restored: %+v", vm)
			}
			return
		}
	}
	t.Fatal("expected seeded VM in the catalog")
}
