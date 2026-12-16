package codexhooks

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
)

func counterFixture(t *testing.T) (string, string) {
	t.Helper()
	root, state := t.TempDir(), t.TempDir()
	t.Setenv("EDIKT_ROOT", state)
	t.Setenv("EDIKT_HOME", state)
	dir := filepath.Join(state, "state", "protected-denies")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(dir, contentHash([]byte("session")))
}

func counterGuard(root, session string) GuardResult {
	return Guard(root, adapter.Payload{ToolName: "apply_patch", SessionID: session, Command: "*** Begin Patch\n*** Delete File: .codex/hooks.json\n*** End Patch"})
}

func TestDenyCounterCorruptStateIsTypedFailure(t *testing.T) {
	for _, fixture := range []string{"", `{}`, `{"schema":1}`, `{"schema":1,"denies":null}`, `{"schema":1,"denies":-1}`, `{"schema":1,"denies":6}`, `{"schema":1,"denies":2,"extra":1}`, `{"schema":1,"denies":2} {}`} {
		t.Run(fixture, func(t *testing.T) {
			root, key := counterFixture(t)
			if err := os.WriteFile(key+".json", []byte(fixture), 0600); err != nil {
				t.Fatal(err)
			}
			result := counterGuard(root, "session")
			if result.Reason != GuardStateUnavailable || result.Denied() || result.ReportOnly {
				t.Fatalf("state silently treated as healthy: %+v", result)
			}
		})
	}
}

func TestDenyCounterCannotBlockOnLockOrFIFO(t *testing.T) {
	for _, kind := range []string{"lock", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			root, key := counterFixture(t)
			if kind == "fifo" {
				if err := syscall.Mkfifo(key+".json", 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				lock, err := os.OpenFile(key+".lock", os.O_CREATE|os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
					t.Fatal(err)
				}
				defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
			}
			start := time.Now()
			result := counterGuard(root, "session")
			if result.Reason != GuardStateUnavailable || time.Since(start) > time.Second {
				t.Fatalf("unavailable state stalled or passed: %+v", result)
			}
		})
	}
}

func TestDenyCounterRefusesRepositoryState(t *testing.T) {
	root := t.TempDir()
	t.Setenv("EDIKT_ROOT", root)
	result := counterGuard(root, "session")
	if result.Reason != GuardStateUnavailable {
		t.Fatalf("repo state accepted: %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "state")); !os.IsNotExist(err) {
		t.Fatalf("repo state was touched: %v", err)
	}
	outside := t.TempDir()
	t.Setenv("EDIKT_ROOT", outside)
	if err := os.Symlink(root, filepath.Join(outside, "state")); err != nil {
		t.Fatal(err)
	}
	if result := counterGuard(root, "session"); result.Reason != GuardStateUnavailable {
		t.Fatalf("linked repo state accepted: %+v", result)
	}
}

func TestDenyCounterMissingSessionIsNotHealthy(t *testing.T) {
	root, _ := counterFixture(t)
	for _, session := range []string{"", "../escape", "id\n"} {
		if result := counterGuard(root, session); result.Reason != GuardStateUnavailable {
			t.Fatalf("invalid session accepted: %+v", result)
		}
	}
	state, err := hookmatch.StateDirOutsideProject(root)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(state, "protected-denies"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid session wrote state: %d entries", len(entries))
	}
}
