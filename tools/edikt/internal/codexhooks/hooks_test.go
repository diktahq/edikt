package codexhooks_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
)

const hooksPath = ".codex/hooks.json"
const markerPath = ".codex/hooks.json.edikt"

// This expectation uses only the field shape captured in the accepted probe.
const expected = `{
  "hooks": {
    "SessionStart": [{"matcher":".*","hooks":[{"type":"command","command":"edikt hook run session-start --host codex","timeout":10}]}],
    "PreToolUse": [{"matcher":"^(apply_patch|Edit|Write)$","hooks":[{"type":"command","command":"edikt hook run pre-tool-use --host codex","timeout":10}]}]
  }
}`

type command struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}
type group struct {
	Matcher string    `json:"matcher"`
	Hooks   []command `json:"hooks"`
}

func rendered(t *testing.T) []byte {
	t.Helper()
	b, err := codexhooks.Render()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func events(t *testing.T, data []byte) map[string][]group {
	t.Helper()
	var file struct {
		Hooks map[string][]group `json:"hooks"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&file); err != nil {
		t.Fatal(err)
	}
	return file.Hooks
}

func write(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func compile(t *testing.T, root string, enabled bool) {
	t.Helper()
	if err := codexhooks.Compile(root, enabled); err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, root string, enabled, want bool) {
	t.Helper()
	got, err := codexhooks.Check(root, enabled)
	if err != nil || got != want {
		t.Fatalf("Check(%t) = %t, %v; want drift %t", enabled, got, err, want)
	}
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		value := fmt.Sprintf("%v:%v", info.Mode(), info.ModTime())
		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			value += ":" + target
		} else if !d.IsDir() {
			value += ":" + string(read(t, root, rel))
		}
		out[rel] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func requireOwnershipError(t *testing.T, err error) {
	t.Helper()
	var ownership *codexhooks.OwnershipError
	if !errors.As(err, &ownership) || !strings.Contains(err.Error(), hooksPath) {
		t.Fatalf("want named ownership error identifying hooks file, got %T: %v", err, err)
	}
}

func installOwned(t *testing.T, root string, body []byte) {
	t.Helper()
	write(t, root, hooksPath, body)
	marker, err := json.Marshal(struct {
		Owner  string `json:"owner"`
		SHA256 string `json:"sha256"`
	}{"edikt", fmt.Sprintf("%x", sha256.Sum256(body))})
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, markerPath, append(marker, '\n'))
}

func TestHooksFileHasTwoFixedCommands(t *testing.T) {
	root := t.TempDir()
	compile(t, root, true)
	var got, want any
	if err := json.Unmarshal(read(t, root, hooksPath), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("unexpected hook definition:\n%s", gotJSON)
	}
	if !bytes.Equal(read(t, root, hooksPath), rendered(t)) {
		t.Fatal("compile differs from Render")
	}
}

func TestRegisteredCommandIsFixed(t *testing.T) {
	want := map[string]string{
		"SessionStart": "edikt hook run session-start --host codex",
		"PreToolUse":   "edikt hook run pre-tool-use --host codex",
	}
	for range 2 {
		root := t.TempDir()
		compile(t, root, true)
		got := events(t, read(t, root, hooksPath))
		if len(got) != 2 {
			t.Fatalf("got %d events", len(got))
		}
		for event, groups := range got {
			if len(groups) != 1 || len(groups[0].Hooks) != 1 {
				t.Fatalf("extra commands for %s: %v", event, groups)
			}
			if groups[0].Hooks[0].Command != want[event] {
				t.Fatalf("non-fixed command: %+v", groups)
			}
		}
	}
}

func TestEventsMatcherAndTimeouts(t *testing.T) {
	got := events(t, rendered(t))
	if len(got) != 2 {
		t.Fatalf("got %d events", len(got))
	}
	for event, matcher := range map[string]string{"SessionStart": ".*", "PreToolUse": "^(apply_patch|Edit|Write)$"} {
		groups := got[event]
		if len(groups) != 1 || groups[0].Matcher != matcher || len(groups[0].Hooks) != 1 {
			t.Fatalf("wrong %s: %+v", event, groups)
		}
		if h := groups[0].Hooks[0]; h.Type != "command" || h.Timeout != 10 {
			t.Fatalf("wrong metadata: %+v", h)
		}
	}
}

func TestRefusesUnmarkedFileAndRemovesMarkedOnly(t *testing.T) {
	t.Run("disabled-unmarked-symlink", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		write(t, outside, "hooks.json", rendered(t))
		if err := os.Mkdir(filepath.Join(root, ".codex"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "hooks.json"), filepath.Join(root, hooksPath)); err != nil {
			t.Fatal(err)
		}
		before, beforeOutside := snapshot(t, root), snapshot(t, outside)
		check(t, root, false, false)
		compile(t, root, false)
		check(t, root, false, false)
		if !maps.Equal(before, snapshot(t, root)) || !maps.Equal(beforeOutside, snapshot(t, outside)) {
			t.Fatal("disabled unmarked symlink changed files")
		}
		// A regular marker still requires verification of the hooks file.
		owned := t.TempDir()
		compile(t, owned, true)
		write(t, root, markerPath, read(t, owned, markerPath))
		before = snapshot(t, root)
		requireOwnershipError(t, codexhooks.Compile(root, false))
		_, err := codexhooks.Check(root, false)
		requireOwnershipError(t, err)
		if !maps.Equal(before, snapshot(t, root)) || !maps.Equal(beforeOutside, snapshot(t, outside)) {
			t.Fatal("marked symlink refusal changed files")
		}
	})
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			root := t.TempDir()
			// Even bytes equal to a fresh render are not proof of ownership.
			write(t, root, hooksPath, rendered(t))
			before := snapshot(t, root)
			if enabled {
				requireOwnershipError(t, codexhooks.Compile(root, enabled))
				_, err := codexhooks.Check(root, enabled)
				requireOwnershipError(t, err)
			} else {
				check(t, root, false, false)
				compile(t, root, false)
				check(t, root, false, false)
			}
			if !maps.Equal(before, snapshot(t, root)) {
				t.Fatal("unowned file changed")
			}
		})
	}
	root := t.TempDir()
	compile(t, root, true)
	write(t, root, ".codex/user.txt", []byte("keep"))
	compile(t, root, false)
	for _, rel := range []string{hooksPath, markerPath} {
		if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s remains: %v", rel, err)
		}
	}
	if string(read(t, root, ".codex/user.txt")) != "keep" {
		t.Fatal("user file changed")
	}
	compile(t, root, false)
}

func TestByteDeterministicDoubleCompile(t *testing.T) {
	root := t.TempDir()
	compile(t, root, true)
	for _, rel := range []string{hooksPath, markerPath} {
		if err := os.Chtimes(filepath.Join(root, rel), time.Unix(1000, 0), time.Unix(1000, 0)); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, root)
	compile(t, root, true)
	if !maps.Equal(before, snapshot(t, root)) {
		t.Fatal("no-op compile rewrote output")
	}
	other := t.TempDir()
	compile(t, other, true)
	for _, rel := range []string{hooksPath, markerPath} {
		if !bytes.Equal(read(t, root, rel), read(t, other, rel)) {
			t.Fatalf("%s depends on checkout", rel)
		}
	}
}

func TestCheckExitsNonZeroOnStale(t *testing.T) {
	root := t.TempDir()
	check(t, root, false, false)
	before := snapshot(t, root)
	check(t, root, true, true)
	if !maps.Equal(before, snapshot(t, root)) {
		t.Fatal("check created output")
	}
	compile(t, root, true)
	check(t, root, true, false)
	// A valid old owned definition can be replaced; edited bytes with an old
	// marker cannot. Check compares actual disk bytes with a fresh render.
	installOwned(t, root, []byte(`{"hooks":{}}`))
	before = snapshot(t, root)
	check(t, root, true, true)
	check(t, root, false, true)
	if !maps.Equal(before, snapshot(t, root)) {
		t.Fatal("check wrote stale output")
	}
	compile(t, root, true)
	check(t, root, true, false)
	if !bytes.Equal(read(t, root, hooksPath), rendered(t)) {
		t.Fatal("stale output was not replaced")
	}
	check(t, root, false, true)
	compile(t, root, false)
	check(t, root, false, false)
}

func TestNoWriteUnderCodexHome(t *testing.T) {
	for _, shared := range []bool{true, false} {
		t.Run(fmt.Sprint(shared), func(t *testing.T) {
			home, codexHome := t.TempDir(), t.TempDir()
			if shared {
				codexHome = filepath.Join(home, ".codex")
			}
			write(t, home, "user.txt", []byte("home"))
			write(t, codexHome, "config.toml", []byte("trust state\n"))
			t.Setenv("HOME", home)
			t.Setenv("CODEX_HOME", codexHome)
			beforeHome, beforeCodex := snapshot(t, home), snapshot(t, codexHome)
			root := t.TempDir()
			check(t, root, true, true)
			compile(t, root, true)
			check(t, root, true, false)
			compile(t, root, false)
			if !maps.Equal(beforeHome, snapshot(t, home)) || !maps.Equal(beforeCodex, snapshot(t, codexHome)) {
				t.Fatal("home or trust state changed")
			}
		})
	}
}

func TestCompileEnabledMatrix(t *testing.T) {
	// Config selection belongs to the caller; this package receives the
	// resolved conjunction and never reads config to construct a command.
	for _, platforms := range [][]string{nil, {"claude"}, {"codex"}, {"claude", "codex"}} {
		for _, option := range []bool{false, true} {
			t.Run(fmt.Sprintf("%v/%t", platforms, option), func(t *testing.T) {
				enabled := slices.Contains(platforms, "codex") && option
				root := t.TempDir()
				compile(t, root, enabled)
				_, err := os.Stat(filepath.Join(root, hooksPath))
				if enabled && err != nil || !enabled && !os.IsNotExist(err) {
					t.Fatalf("enabled=%t, stat=%v", enabled, err)
				}
				check(t, root, enabled, false)
				compile(t, root, true)
				check(t, root, enabled, !enabled)
				compile(t, root, enabled)
				check(t, root, enabled, false)
			})
		}
	}
}

func TestOwnershipMarker(t *testing.T) {
	root := t.TempDir()
	compile(t, root, true)
	var marker map[string]string
	if err := json.Unmarshal(read(t, root, markerPath), &marker); err != nil {
		t.Fatal(err)
	}
	if len(marker) != 2 || marker["owner"] != "edikt" || marker["sha256"] != fmt.Sprintf("%x", sha256.Sum256(read(t, root, hooksPath))) {
		t.Fatalf("bad ownership: %v", marker)
	}
	for name, bad := range map[string]string{
		"empty": "", "invalid-json": "{", "wrong-owner": `{"owner":"user","sha256":"` + marker["sha256"] + `"}`,
		"wrong-hash": `{"owner":"edikt","sha256":"` + strings.Repeat("0", 64) + `"}`,
		"short-hash": `{"owner":"edikt","sha256":"abc"}`, "null": "null",
		"unknown-key":   `{"owner":"edikt","sha256":"` + marker["sha256"] + `","extra":true}`,
		"trailing-json": string(read(t, root, markerPath)) + `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, enabled := range []bool{true, false} {
				r := t.TempDir()
				write(t, r, hooksPath, rendered(t))
				write(t, r, markerPath, []byte(bad))
				before := snapshot(t, r)
				requireOwnershipError(t, codexhooks.Compile(r, enabled))
				_, err := codexhooks.Check(r, enabled)
				requireOwnershipError(t, err)
				if !maps.Equal(before, snapshot(t, r)) {
					t.Fatal("invalid ownership changed files")
				}
			}
		})
	}
	write(t, root, hooksPath, append(read(t, root, hooksPath), ' '))
	for _, enabled := range []bool{true, false} {
		requireOwnershipError(t, codexhooks.Compile(root, enabled))
	}
}

func TestProjectRootsWithOrdinaryCharacters(t *testing.T) {
	for _, name := range []string{"My Projects", "com~apple~CloudDocs", "a+b", "joão"} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), name)
			if err := os.Mkdir(root, 0755); err != nil {
				t.Fatal(err)
			}
			check(t, root, false, false)
			check(t, root, true, true)
			compile(t, root, true)
			check(t, root, true, false)
			if !bytes.Equal(read(t, root, hooksPath), rendered(t)) {
				t.Fatal("project path changed registration bytes")
			}
			installOwned(t, root, []byte(`{"hooks":{}}`))
			check(t, root, true, true)
			compile(t, root, true)
			check(t, root, true, false)
			check(t, root, false, true)
			compile(t, root, false)
			check(t, root, false, false)
			for _, rel := range []string{hooksPath, markerPath} {
				if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
					t.Fatalf("%s remains: %v", rel, err)
				}
			}
		})
	}
}

func TestRejectsUnsafeRootsAndSymlinks(t *testing.T) {
	existing := t.TempDir()
	for _, root := range []string{
		"", "relative", existing + "/.", existing + "/../" + filepath.Base(existing),
		existing + "//", existing + "/null\x00path",
	} {
		if err := codexhooks.Compile(root, true); err == nil || !strings.Contains(err.Error(), "invalid project root") {
			t.Fatalf("expected invalid project root %q, got %v", root, err)
		}
		if _, err := codexhooks.Check(root, true); err == nil || !strings.Contains(err.Error(), "invalid project root") {
			t.Fatalf("check expected invalid project root %q, got %v", root, err)
		}
	}
	for _, target := range []string{".codex", hooksPath, markerPath} {
		t.Run(target, func(t *testing.T) {
			for _, enabled := range []bool{true, false} {
				root, outside := t.TempDir(), t.TempDir()
				write(t, outside, "keep", []byte("untouched"))
				if target != ".codex" {
					compile(t, root, true)
					if err := os.Remove(filepath.Join(root, target)); err != nil {
						t.Fatal(err)
					}
					if !enabled && target == hooksPath {
						if err := os.Remove(filepath.Join(root, markerPath)); err != nil {
							t.Fatal(err)
						}
					}
				}
				dest := outside
				if target != ".codex" {
					dest = filepath.Join(outside, "keep")
				}
				if err := os.Symlink(dest, filepath.Join(root, target)); err != nil {
					t.Fatal(err)
				}
				before, beforeOutside := snapshot(t, root), snapshot(t, outside)
				if enabled {
					requireOwnershipError(t, codexhooks.Compile(root, enabled))
					_, err := codexhooks.Check(root, enabled)
					requireOwnershipError(t, err)
				} else {
					compile(t, root, false)
					check(t, root, false, false)
				}
				if !maps.Equal(before, snapshot(t, root)) || !maps.Equal(beforeOutside, snapshot(t, outside)) {
					t.Fatal("symlink changed files")
				}
			}
		})
	}
}

func TestOrphanMarkerAndNonRegularFiles(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			root := t.TempDir()
			compile(t, root, true)
			if err := os.Remove(filepath.Join(root, hooksPath)); err != nil {
				t.Fatal(err)
			}
			check(t, root, enabled, true)
			compile(t, root, enabled)
			check(t, root, enabled, false)
			if enabled && !bytes.Equal(read(t, root, hooksPath), rendered(t)) {
				t.Fatal("deleted hooks file was not recreated")
			}
		})
		for _, rel := range []string{hooksPath, markerPath} {
			t.Run(fmt.Sprintf("%s/%t", rel, enabled), func(t *testing.T) {
				root := t.TempDir()
				if err := os.MkdirAll(filepath.Join(root, rel), 0755); err != nil {
					t.Fatal(err)
				}
				before := snapshot(t, root)
				if enabled {
					requireOwnershipError(t, codexhooks.Compile(root, enabled))
					_, err := codexhooks.Check(root, enabled)
					requireOwnershipError(t, err)
				} else {
					compile(t, root, false)
					check(t, root, false, false)
				}
				if !maps.Equal(before, snapshot(t, root)) {
					t.Fatal("non-regular target changed")
				}
			})
		}
	}
	root := t.TempDir()
	write(t, root, markerPath, []byte(`{"owner":"user"}`))
	before := snapshot(t, root)
	for _, enabled := range []bool{true, false} {
		requireOwnershipError(t, codexhooks.Compile(root, enabled))
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Fatal("unowned orphan marker changed")
	}
}

func TestAtomicReplacementPreservesPermissions(t *testing.T) {
	root := t.TempDir()
	old := []byte(`{"hooks":{}}`)
	installOwned(t, root, old)
	for _, rel := range []string{hooksPath, markerPath} {
		path := filepath.Join(root, rel)
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(path, filepath.Join(root, filepath.Base(rel)+".before")); err != nil {
			t.Fatal(err)
		}
	}
	oldMarker := read(t, root, markerPath)
	compile(t, root, true)
	if !bytes.Equal(read(t, root, "hooks.json.before"), old) ||
		!bytes.Equal(read(t, root, "hooks.json.edikt.before"), oldMarker) {
		t.Fatal("writer modified existing file in place instead of renaming")
	}
	for _, rel := range []string{hooksPath, markerPath} {
		info, err := os.Stat(filepath.Join(root, rel))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("permissions changed for %s: %v", rel, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, ".codex"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("temporary files left behind: %v, %v", entries, err)
	}
	check(t, root, true, false)
}
