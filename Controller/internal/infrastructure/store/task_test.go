package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
	"github.com/danvei233/OpenICE-controller/Controller/internal/infrastructure/store"
)

func TestTaskRecoveryRetainsQueuedWorkWithoutRepeatingInterruptedWrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "queue.sqlite")
	key := bytes.Repeat([]byte{61}, 32)
	db, err := store.Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := application.New(db, localRemote{})
	n, err := s.SaveNode(ctx, "api", "", application.NodeChange{Name: ptr("Node"), Endpoint: ptr("https://node.local"), Secret: ptr(strings.Repeat("ab", 32))})
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"secret":"long-test-value-that-must-not-be-in-the-database"}`
	op := application.Operation{Kind: "plugin.config", Target: "com.example.test", Body: json.RawMessage(payload)}
	first, err := s.Submit(ctx, "api", n.ID, op)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Submit(ctx, "api", n.ID, op)
	if err != nil {
		t.Fatal(err)
	}
	doing, err := db.ClaimTask(ctx)
	if err != nil || doing.ID != first.ID {
		t.Fatalf("claim %v %v", doing.ID, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(payload)) || bytes.Contains(data, []byte(n.Secret)) {
		t.Fatal("database contains plaintext credentials or queued payload")
	}
	db, err = store.Open(path, key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.RecoverTasks(ctx); err != nil {
		t.Fatal(err)
	}
	tasks, err := db.Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, task := range tasks {
		states[task.ID] = task.Status
	}
	if states[first.ID] != domain.Unknown || states[second.ID] != domain.Queued {
		t.Fatal(fmt.Sprint(states))
	}
	doing, err = db.ClaimTask(ctx)
	if err != nil || doing.ID != second.ID || string(doing.Payload) != payload {
		t.Fatalf("queued payload not restored: %s, %v", doing.ID, err)
	}
	doing.Status = domain.Succeeded
	doing.UpdatedAt = time.Now().UTC()
	if err = db.FinishTask(ctx, doing, domain.Audit{ID: "done", Time: doing.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
}
