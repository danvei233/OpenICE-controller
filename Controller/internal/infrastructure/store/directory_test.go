package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/store"
)

type localRemote struct{}

func (localRemote) Validate(domain.Node) error { return nil }
func (localRemote) Request(context.Context, domain.Node, string, string, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"version":"1.0.0","platform":"windows/amd64"}`), nil
}

func TestGroupAndAgentSurviveRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	key := bytes.Repeat([]byte{42}, 32)
	db, err := store.Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	svc := application.New(db, localRemote{})
	a, err := svc.SaveGroup(ctx, "test", "", application.GroupChange{Name: ptr("华东")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.SaveGroup(ctx, "test", "", application.GroupChange{Name: ptr("上海"), ParentID: &a.ID})
	if err != nil {
		t.Fatal(err)
	}
	n, err := svc.SaveNode(ctx, "test", "", application.NodeChange{Name: ptr("Agent one"), Endpoint: ptr("https://node.local"), Secret: ptr(strings.Repeat("ab", 32)), GroupID: &a.ID, Tags: &[]string{"生产", "nvme", "生产"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveGroup(ctx, "test", a.ID, application.GroupChange{ParentID: &b.ID}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("group cycle: %v", err)
	}
	if err := svc.DeleteGroup(ctx, "test", a.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("occupied group: %v", err)
	}
	if _, err := svc.SaveNode(ctx, "test", n.ID, application.NodeChange{GroupID: &b.ID}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc = application.New(db, localRemote{})
	got, err := svc.Node(ctx, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.GroupID != b.ID || len(got.Tags) != 2 || got.Secret != n.Secret {
		t.Fatalf("unexpected persisted node %+v", got)
	}
	public, _ := json.Marshal(got)
	if bytes.Contains(public, []byte(n.Secret)) {
		t.Fatal("serialized node leaked agent key")
	}
}

func ptr(value string) *string { return &value }
