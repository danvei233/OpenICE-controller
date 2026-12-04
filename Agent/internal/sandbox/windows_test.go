//go:build windows

package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRejectWindowsJunction(t *testing.T) {
	cfg, root, _ := fixture(t)
	if err := os.Mkdir(filepath.Join(root, "target"), 0700); err != nil {
		t.Fatal(err)
	}
	// mklink /J needs no symlink privilege. Use only fixed names as command
	// arguments; user/test paths never enter the command interpreter.
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", "data", "target")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create test junction: %v: %s", err, output)
	}
	if child, err := Start(context.Background(), cfg); err == nil {
		child.Close()
		t.Fatal("accepted Windows data junction")
	}
}
