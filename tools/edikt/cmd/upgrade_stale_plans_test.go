package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/phasea"
)

func writeStalePlanFixture(t *testing.T, root, planID string, schemaVersion int) {
	t.Helper()
	dir := filepath.Join(root, ".edikt", "state", "phasea")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"schema_version": schemaVersion, "plan_id": planID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, planID+".plan.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Exercise the CLI flag as well as the shared removal predicate. Every file,
// including receipts and pin snapshots, must survive the preview byte-for-byte.
func TestPhaseAPruneStaleDryRun(t *testing.T) {
	for _, tt := range []struct {
		name     string
		schema   int
		receipt  string
		wantCode int
	}{
		{"stale open", phasea.SchemaVersionPlan - 1, "", 10},
		{"stale unconsumed", phasea.SchemaVersionPlan - 1, `{"consumed":false}`, 10},
		{"stale consumed", phasea.SchemaVersionPlan - 1, `{"consumed":true}`, 0},
		{"current open", phasea.SchemaVersionPlan, "", 0},
		{"current FAILED", phasea.SchemaVersionPlan, `{"consumed":false,"status":"FAILED"}`, 0},
		{"current consumed", phasea.SchemaVersionPlan, `{"consumed":true}`, 0},
		{"empty directory", 0, "", 0},
		{"absent directory", 0, "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, ".edikt", "config.yaml"), []byte("edikt_version: 0.9.2\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			const id = "pap-aaaaaaaaaaaa"
			dir := filepath.Join(root, ".edikt", "state", "phasea")
			if tt.schema != 0 {
				writeStalePlanFixture(t, root, id, tt.schema)
				if tt.receipt != "" {
					if err := os.WriteFile(phasea.ReceiptFilePath(root, id), []byte(tt.receipt), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.MkdirAll(filepath.Join(dir, id+".pins"), 0o755); err != nil {
					t.Fatal(err)
				}
				for _, path := range []string{phasea.RestoreReceiptPath(root, id)} {
					if err := os.WriteFile(path, []byte("retained state\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				// A mapped, byte-identical pin is safe to remove with the plan.
				data, err := json.Marshal(map[string]any{
					"schema_version": tt.schema, "plan_id": id,
					"items": []any{map[string]any{"item_id": "ADR-001", "expected_output": map[string]any{"path": "ADR-001.edikt.yaml"}}},
				})
				if err != nil {
					t.Fatal(err)
				}
				writePruneFile(t, phasea.PlanFilePath(root, id), data)
				writePruneFile(t, phasea.PinSnapshotPath(root, id, "ADR-001"), []byte("retained state\n"))
				writePruneFile(t, filepath.Join(root, "ADR-001.edikt.yaml"), []byte("retained state\n"))
			} else if tt.name == "empty directory" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(root)
			before := stalePlanTreeSnapshot(t, root)
			var preview bytes.Buffer
			cmd := newPhaseAPruneStaleCmd()
			cmd.SetOut(&preview)
			cmd.SetErr(&preview)
			cmd.SetArgs([]string{"--dry-run"})
			if got := codeOf(t, cmd.Execute()); got != tt.wantCode {
				t.Fatalf("dry-run exit = %d, want %d: %s", got, tt.wantCode, &preview)
			}
			if !reflect.DeepEqual(before, stalePlanTreeSnapshot(t, root)) {
				t.Fatal("dry-run changed project files or directories")
			}
			var applied bytes.Buffer
			cmd = newPhaseAPruneStaleCmd()
			cmd.SetOut(&applied)
			cmd.SetArgs([]string{})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if tt.wantCode == 0 {
				if !reflect.DeepEqual(before, stalePlanTreeSnapshot(t, root)) {
					t.Fatal("non-dry run removed state the preview did not announce")
				}
			} else {
				if !strings.Contains(preview.String(), "would remove stale plan "+id) || !strings.Contains(applied.String(), "removed stale plan "+id) {
					t.Fatalf("preview and removal disagree: %s / %s", &preview, &applied)
				}
				for _, path := range []string{phasea.PlanFilePath(root, id), phasea.ReceiptFilePath(root, id), phasea.RestoreReceiptPath(root, id), filepath.Join(dir, id+".pins")} {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatalf("announced stale state remains: %s (%v)", path, err)
					}
				}
			}
		})
	}
}

func stalePlanTreeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snapshot := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		value := info.ModTime().String() + info.Mode().String()
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += target
		} else if !entry.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += string(data)
		}
		snapshot[path] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestPhaseAPruneStaleDryRunErrors(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	cmd := newPhaseAPruneStaleCmd()
	cmd.SetArgs([]string{"--dry-run"})
	if got := codeOf(t, cmd.Execute()); got != 2 {
		t.Fatalf("missing project exit = %d, want 2", got)
	}
	if err := os.MkdirAll(filepath.Join(root, ".edikt", "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, ".edikt", "config.yaml"), filepath.Join(root, ".edikt", "state", "phasea")} {
		if err := os.WriteFile(path, []byte("edikt_version: 0.9.2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd = newPhaseAPruneStaleCmd()
	cmd.SetArgs([]string{"--dry-run"})
	if got := codeOf(t, cmd.Execute()); got != 1 {
		t.Fatalf("unreadable directory exit = %d, want 1", got)
	}
}

func writeStaleReceiptFixture(t *testing.T, root, planID string, consumed bool) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"consumed": consumed})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(phasea.ReceiptFilePath(root, planID), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A rejected extraction leaves only this snapshot of the approved sidecar.
// Exercise the public verb so preview's exit code and its lack of writes are
// checked alongside recovery, retention, and cleanup.
func TestPhaseAPruneStalePreservesLastCopy(t *testing.T) {
	for _, state := range []string{"absent", "different", "identical", "unmapped"} {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dry-run=%t", state, dryRun), func(t *testing.T) {
				root := t.TempDir()
				const id = "pap-aaaaaaaaaaaa"
				const live = "docs/decisions/ADR-001.edikt.yaml"
				pin := phasea.PinSnapshotPath(root, id, "ADR-001")
				quarantine := phasea.QuarantinePath(root, id, "ADR-001")
				pinned := []byte("# approved, uncommitted sidecar\r\nmanual_directives: [Keep me]\r\n")
				writeStalePlanFixture(t, root, id, phasea.SchemaVersionPlan-1)
				if state != "unmapped" {
					data, err := json.Marshal(map[string]any{
						"schema_version": phasea.SchemaVersionPlan - 1, "plan_id": id,
						"items": []any{map[string]any{"item_id": "ADR-001", "expected_output": map[string]any{"path": live}}},
					})
					if err != nil {
						t.Fatal(err)
					}
					writePruneFile(t, phasea.PlanFilePath(root, id), data)
				}
				writePruneFile(t, pin, pinned)
				writePruneFile(t, quarantine, []byte("rejected extraction\n"))
				writeStaleReceiptFixture(t, root, id, false)
				writePruneFile(t, phasea.RestoreReceiptPath(root, id), []byte(`{"quarantined":["ADR-001"]}`))
				writePruneFile(t, filepath.Join(root, ".edikt/config.yaml"), []byte("edikt_version: 0.9.2\n"))
				var liveBytes []byte
				if state == "identical" {
					liveBytes = pinned
				}
				if state == "different" {
					liveBytes = []byte("new live sidecar\n")
				}
				if liveBytes != nil {
					writePruneFile(t, filepath.Join(root, live), liveBytes)
				}
				t.Chdir(root)
				before := stalePlanTreeSnapshot(t, root)
				var out bytes.Buffer
				cmd := newPhaseAPruneStaleCmd()
				cmd.SilenceUsage = true
				cmd.SilenceErrors = true
				cmd.SetOut(&out)
				if dryRun {
					cmd.SetArgs([]string{"--dry-run"})
				}
				wantCode := 0
				if dryRun {
					wantCode = 10
				}
				if got := codeOf(t, cmd.Execute()); got != wantCode {
					t.Fatalf("exit = %d, want %d: %s", got, wantCode, &out)
				}
				verb := "removed"
				if dryRun {
					verb = "would remove"
				}
				if !strings.Contains(out.String(), verb+" stale plan "+id) {
					t.Fatalf("missing plan report: %s", &out)
				}
				action := "kept"
				if state == "absent" {
					action = "restored"
				}
				if state == "identical" {
					action = "removed pin"
				}
				if dryRun {
					action = "would keep"
					if state == "absent" {
						action = "would restore"
					}
					if state == "identical" {
						action = "would remove pin"
					}
				}
				if !strings.Contains(out.String(), action) {
					t.Errorf("missing decision %q: %s", action, &out)
				}
				for _, path := range []string{live, filepath.ToSlash(strings.TrimPrefix(pin, root+string(filepath.Separator)))} {
					if state != "unmapped" && !strings.Contains(out.String(), path) {
						t.Errorf("report omits %s: %s", path, &out)
					}
				}
				if state == "unmapped" && !strings.Contains(out.String(), id+".pins") {
					t.Errorf("report omits retained pins: %s", &out)
				}
				if state == "identical" && !strings.Contains(out.String(), "identical") {
					t.Errorf("comparison not reported: %s", &out)
				}
				if dryRun {
					if !reflect.DeepEqual(before, stalePlanTreeSnapshot(t, root)) {
						t.Fatal("dry-run changed files or directories")
					}
					return
				}
				if state == "absent" {
					liveBytes = pinned
				}
				if liveBytes != nil {
					assertPruneBytes(t, filepath.Join(root, live), liveBytes)
				}
				if state == "different" || state == "unmapped" {
					assertPruneBytes(t, pin, pinned)
					assertPruneBytes(t, quarantine, []byte("rejected extraction\n"))
				} else if _, err := os.Stat(filepath.Dir(pin)); !os.IsNotExist(err) {
					t.Errorf("pins remain: %v", err)
				}
				for _, path := range []string{phasea.PlanFilePath(root, id), phasea.ReceiptFilePath(root, id), phasea.RestoreReceiptPath(root, id)} {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Errorf("stale state remains at %s: %v", path, err)
					}
				}
			})
		}
	}
}

func writePruneFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertPruneBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func TestPhaseAPruneStaleUnsafeOrUnreadableMapping(t *testing.T) {
	for _, scenario := range []string{
		"older shape", "missing path", "malformed items", "unreadable plan", "duplicate item",
		"unmapped pin", "traversal", "absolute", "metacharacters", "unicode", "symlink ancestor", "symlink live", "symlink pin",
	} {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dry-run=%t", scenario, dryRun), func(t *testing.T) {
				root, outside := t.TempDir(), t.TempDir()
				const id = "pap-aaaaaaaaaaaa"
				const pinned = "only approved copy\n"
				pin := phasea.PinSnapshotPath(root, id, "ADR-001")
				live := "docs/ADR-001.edikt.yaml"
				writeStalePlanFixture(t, root, id, phasea.SchemaVersionPlan-1)
				writePruneFile(t, pin, []byte(pinned))
				writePruneFile(t, phasea.QuarantinePath(root, id, "ADR-001"), []byte("rejected output\n"))
				writePruneFile(t, filepath.Join(outside, "sentinel"), []byte("outside untouched\n"))
				switch scenario {
				case "traversal":
					live = "../escaped.edikt.yaml"
				case "absolute":
					live = filepath.Join(outside, "escaped.edikt.yaml")
				case "metacharacters":
					live = "docs/$(touch sentinel).edikt.yaml"
				case "unicode":
					live = "docs/АDR-001.edikt.yaml" // Cyrillic A
				case "symlink ancestor":
					if err := os.Symlink(outside, filepath.Join(root, "docs")); err != nil {
						t.Fatal(err)
					}
				case "symlink live":
					if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
						t.Fatal(err)
					}
					// A dangling link must not be mistaken for an absent sidecar.
					if err := os.Symlink(filepath.Join(outside, "escaped.edikt.yaml"), filepath.Join(root, live)); err != nil {
						t.Fatal(err)
					}
				case "symlink pin":
					if err := os.Remove(pin); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(filepath.Join(outside, "sentinel"), pin); err != nil {
						t.Fatal(err)
					}
				case "unmapped pin":
					writePruneFile(t, filepath.Join(filepath.Dir(pin), "INV-002.yaml"), []byte("also retain me\n"))
				}
				item := map[string]any{"item_id": "ADR-001", "expected_output": map[string]any{"path": live}}
				var items any = []any{item}
				switch scenario {
				case "older shape":
					items = []any{map[string]any{"artifact_id": "ADR-001"}}
				case "missing path":
					delete(item, "expected_output")
				case "malformed items":
					items = "not an array"
				case "duplicate item":
					items = []any{item, item}
				}
				data, err := json.Marshal(map[string]any{"schema_version": phasea.SchemaVersionPlan - 1, "plan_id": id, "items": items})
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "unreadable plan" {
					data = []byte("{")
				}
				writePruneFile(t, phasea.PlanFilePath(root, id), data)
				before, outsideBefore := stalePlanTreeSnapshot(t, root), stalePlanTreeSnapshot(t, outside)
				var out bytes.Buffer
				n, err := pruneStalePlans(root, &out, dryRun)
				if scenario == "symlink ancestor" {
					if err == nil {
						t.Error("symlink escape must fail closed")
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if scenario != "symlink ancestor" && !strings.Contains(out.String(), id+".pins") {
					t.Errorf("retention unreported: %s", &out)
				}
				if dryRun || scenario == "unreadable plan" || scenario == "symlink ancestor" {
					if !reflect.DeepEqual(before, stalePlanTreeSnapshot(t, root)) {
						t.Error("preview or unreadable plan changed project state")
					}
				} else {
					if n != 1 {
						t.Errorf("removed = %d, want 1", n)
					}
					// Compare the whole retained directory, not just the known pin.
					for path, value := range before {
						if strings.HasPrefix(path, filepath.Dir(pin)) || strings.Contains(path, id+".quarantine") {
							if stalePlanTreeSnapshot(t, root)[path] != value {
								t.Errorf("retained state changed at %s", path)
							}
						}
					}
					if _, err := os.Lstat(filepath.Join(root, "docs/ADR-001.edikt.yaml")); scenario != "symlink live" && !os.IsNotExist(err) {
						t.Errorf("unmapped path was guessed or written: %v", err)
					}
				}
				if !reflect.DeepEqual(outsideBefore, stalePlanTreeSnapshot(t, outside)) {
					t.Error("prune escaped the project root")
				}
			})
		}
	}
}

func TestPhaseAPruneStaleMixedPins(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry-run=%t", dryRun), func(t *testing.T) {
			root := t.TempDir()
			const id = "pap-aaaaaaaaaaaa"
			writeStalePlanFixture(t, root, id, phasea.SchemaVersionPlan-1)
			var items []any
			for _, item := range []string{"ADR-001", "INV-002", "GL-003"} {
				items = append(items, map[string]any{"item_id": item, "expected_output": map[string]any{"path": "docs/" + item + ".edikt.yaml"}})
				writePruneFile(t, phasea.PinSnapshotPath(root, id, item), []byte("pin "+item))
			}
			writePruneFile(t, filepath.Join(root, "docs/INV-002.edikt.yaml"), []byte("pin INV-002"))
			writePruneFile(t, filepath.Join(root, "docs/GL-003.edikt.yaml"), []byte("new sidecar"))
			data, err := json.Marshal(map[string]any{"schema_version": phasea.SchemaVersionPlan - 1, "plan_id": id, "items": items})
			if err != nil {
				t.Fatal(err)
			}
			writePruneFile(t, phasea.PlanFilePath(root, id), data)
			before := stalePlanTreeSnapshot(t, root)
			var out bytes.Buffer
			if n, err := pruneStalePlans(root, &out, dryRun); err != nil || n != 1 {
				t.Fatalf("removed=%d err=%v", n, err)
			}
			if dryRun {
				if !reflect.DeepEqual(before, stalePlanTreeSnapshot(t, root)) {
					t.Fatal("dry-run mutated mixed pins")
				}
			} else {
				assertPruneBytes(t, filepath.Join(root, "docs/ADR-001.edikt.yaml"), []byte("pin ADR-001"))
				assertPruneBytes(t, filepath.Join(root, "docs/INV-002.edikt.yaml"), []byte("pin INV-002"))
				assertPruneBytes(t, filepath.Join(root, "docs/GL-003.edikt.yaml"), []byte("new sidecar"))
				assertPruneBytes(t, phasea.PinSnapshotPath(root, id, "GL-003"), []byte("pin GL-003"))
				for _, item := range []string{"ADR-001", "INV-002"} {
					if _, err := os.Stat(phasea.PinSnapshotPath(root, id, item)); !os.IsNotExist(err) {
						t.Errorf("redundant pin %s retained: %v", item, err)
					}
				}
			}
			for _, item := range []string{"ADR-001", "INV-002", "GL-003"} {
				if !strings.Contains(out.String(), "docs/"+item+".edikt.yaml") {
					t.Errorf("report omits %s: %s", item, &out)
				}
			}
		})
	}
}

// AC-7.9 / D57 (4) — an unconsumed plan written by an older schema is
// removed, named on one line; a consumed plan (finished business) and a
// current-schema plan (possibly mid-fan-out) are both left alone.
func TestUpgradeRemovesStalePlans(t *testing.T) {
	t.Run("removes an unconsumed stale plan and names it", func(t *testing.T) {
		root := t.TempDir()
		writeStalePlanFixture(t, root, "pap-aaaaaaaaaaaa", phasea.SchemaVersionPlan-1)

		var out bytes.Buffer
		n, err := removeStalePlans(root, &out)
		if err != nil {
			t.Fatalf("removeStalePlans: %v", err)
		}
		if n != 1 {
			t.Fatalf("removed = %d, want 1", n)
		}
		if !strings.Contains(out.String(), "pap-aaaaaaaaaaaa") {
			t.Fatalf("report must name the removed plan, got:\n%s", out.String())
		}
		if _, err := os.Stat(phasea.PlanFilePath(root, "pap-aaaaaaaaaaaa")); !os.IsNotExist(err) {
			t.Fatal("the stale plan file must be gone")
		}
	})

	t.Run("leaves a consumed stale plan alone", func(t *testing.T) {
		root := t.TempDir()
		writeStalePlanFixture(t, root, "pap-bbbbbbbbbbbb", phasea.SchemaVersionPlan-1)
		writeStaleReceiptFixture(t, root, "pap-bbbbbbbbbbbb", true)

		var out bytes.Buffer
		n, err := removeStalePlans(root, &out)
		if err != nil {
			t.Fatalf("removeStalePlans: %v", err)
		}
		if n != 0 {
			t.Fatalf("removed = %d, want 0 — a consumed plan is finished business, not stale", n)
		}
		if _, err := os.Stat(phasea.PlanFilePath(root, "pap-bbbbbbbbbbbb")); err != nil {
			t.Fatalf("a consumed plan's file must survive: %v", err)
		}
	})

	t.Run("leaves a current-schema plan alone", func(t *testing.T) {
		root := t.TempDir()
		writeStalePlanFixture(t, root, "pap-cccccccccccc", phasea.SchemaVersionPlan)

		var out bytes.Buffer
		n, err := removeStalePlans(root, &out)
		if err != nil {
			t.Fatalf("removeStalePlans: %v", err)
		}
		if n != 0 {
			t.Fatalf("removed = %d, want 0 — a current-schema plan may still be mid-fan-out", n)
		}
	})

	t.Run("cleans up the sibling receipt for a removed stale plan", func(t *testing.T) {
		root := t.TempDir()
		writeStalePlanFixture(t, root, "pap-dddddddddddd", phasea.SchemaVersionPlan-1)
		writeStaleReceiptFixture(t, root, "pap-dddddddddddd", false)

		var out bytes.Buffer
		if _, err := removeStalePlans(root, &out); err != nil {
			t.Fatalf("removeStalePlans: %v", err)
		}
		if _, err := os.Stat(phasea.ReceiptFilePath(root, "pap-dddddddddddd")); !os.IsNotExist(err) {
			t.Fatal("the orphaned receipt must be removed alongside its plan")
		}
	})

	t.Run("no phasea state directory is a no-op, not an error", func(t *testing.T) {
		root := t.TempDir()
		var out bytes.Buffer
		n, err := removeStalePlans(root, &out)
		if err != nil || n != 0 {
			t.Fatalf("n=%d err=%v, want 0, nil", n, err)
		}
	})
}
