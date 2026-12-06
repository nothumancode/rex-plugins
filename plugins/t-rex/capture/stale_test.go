package capture

import (
	"os"
	"testing"
	"time"
)

func TestHasHookDropsAStaleFile(t *testing.T) {
	t.Setenv("T_REX_HOOK_DIR", t.TempDir())
	if err := os.MkdirAll(HookDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	pid := os.Getpid()
	f := hookFile(pid, "pid")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !HasHook(pid) {
		t.Fatal("a file written after the process started is the hook")
	}
	// Written long before this process started: an earlier one's.
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(f, old, old); err != nil {
		t.Fatal(err)
	}
	if HasHook(pid) {
		t.Fatal("a file older than the process was taken as the hook")
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("the stale file was kept")
	}
}
