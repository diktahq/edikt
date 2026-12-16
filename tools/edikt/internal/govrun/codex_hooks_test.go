package govrun

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/model"
)

const hooksOnConfig = "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: true\n"

func TestCodexHooksCompileUsesProjectDefaultIndex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("EDIKT_HOME", filepath.Join(home, ".edikt"))
	t.Setenv("EDIKT_ROOT", "")
	root := codexOutputFixture(t)
	codexWrite(t, root, ".edikt/config.yaml", hooksOnConfig)
	res, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, OnLoss: "accept"}, model.RealClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res.PhaseB == nil || !res.PhaseB.IndexWritten {
		t.Fatalf("compile did not write an index: %+v", res.PhaseB)
	}
	var indexes []string
	for _, surface := range res.PhaseB.Surfaces {
		if surface.Kind == "ambient-core" {
			indexes = append(indexes, surface.Path)
		}
	}
	const index = ".claude/rules/governance.md"
	if !reflect.DeepEqual(indexes, []string{index}) {
		t.Fatalf("resolved index outputs: %v", indexes)
	}
	if body := codexRead(t, root, index); !strings.Contains(body, "Files MUST survive.") {
		t.Fatal("default index does not contain the compiled rule")
	}
	path, err := codexhooks.IntegrityPath(root)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Files map[string]string `json:"files"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record.Files[index] == "" {
		t.Fatalf("default index absent from integrity record: %s", data)
	}
	if outcome, paths := codexhooks.CheckIntegrity(root); outcome != hookmatch.SessionRan || len(paths) != 0 {
		t.Fatalf("compiled default outputs failed integrity: %s %v", outcome, paths)
	}
}

// Compare the complete pre-existing output surfaces, including user files.
func hooksOtherOutputs(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	all := codexSnapshot(t, root)
	out := map[string][32]byte{}
	for p, hash := range all {
		if p == "AGENTS.md" || strings.HasPrefix(p, ".claude/") || strings.HasPrefix(p, ".agents/") {
			out[p] = hash
		}
	}
	if len(out) == 0 {
		t.Fatal("no existing outputs measured")
	}
	return out
}

func hooksAssertFiles(t *testing.T, root string, want bool) {
	t.Helper()
	for _, path := range []string{codexhooks.HooksPath, codexhooks.MarkerPath} {
		_, err := os.Lstat(filepath.Join(root, path))
		if want && err != nil || !want && !os.IsNotExist(err) {
			t.Fatalf("%s: want exists=%t, stat: %v", path, want, err)
		}
	}
	if !want {
		return
	}
	data := []byte(codexRead(t, root, codexhooks.HooksPath))
	var file struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Hooks) != 2 || file.Hooks["SessionStart"] == nil || file.Hooks["PreToolUse"] == nil {
		t.Fatalf("unexpected registered events: %s", data)
	}
	var marker struct {
		Owner string `json:"owner"`
		Hash  string `json:"sha256"`
	}
	if err := json.Unmarshal([]byte(codexRead(t, root, codexhooks.MarkerPath)), &marker); err != nil {
		t.Fatal(err)
	}
	if marker.Owner != "edikt" || marker.Hash != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatalf("ownership marker does not cover compiled bytes: %+v", marker)
	}
}

func TestCodexHooksCompileWiring(t *testing.T) {
	home, codexHome := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("EDIKT_HOME", t.TempDir()) // the integrity record lives here (SPEC-031 phase 3), outside the snapshots below
	t.Setenv("CODEX_HOME", codexHome)
	codexWrite(t, home, ".codex/config.toml", "preserve home\n")
	codexWrite(t, codexHome, "config.toml", "preserve codex home\n")
	hb, cb := codexSnapshot(t, home), codexSnapshot(t, codexHome)

	for _, tc := range []struct {
		name, config string
		want         bool
	}{
		{"enabled", hooksOnConfig, true},
		{"false", "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: false\n", false},
		{"absent", "platforms: [claude, codex]\n", false},
		{"hooks-absent", "platforms: [claude, codex]\ncodex: {}\n", false},
		{"enabled-absent", "platforms: [claude, codex]\ncodex:\n  hooks: {}\n", false},
		{"platform-absent", "codex:\n  hooks:\n    enabled: true\n", false},
		{"host-only", "platforms: [claude]\ncodex:\n  hooks:\n    enabled: true\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := codexOutputFixture(t)
			codexWrite(t, root, ".edikt/config.yaml", tc.config)
			codexMustCompile(t, root)
			hooksAssertFiles(t, root, tc.want)
		})
	}

	t.Run("toggle-preserves-existing-surfaces", func(t *testing.T) {
		root := codexOutputFixture(t)
		codexWrite(t, root, "AGENTS.md", "# User instructions\n")
		codexWrite(t, root, ".agents/skills/user/SKILL.md", "user skill\n")
		codexMustCompile(t, root)
		before := hooksOtherOutputs(t, root)
		delete(before, "AGENTS.md")
		const sentence = "- Sessions with active edikt hooks begin with a line starting `edikt: `; if none is present, tell the user edikt hooks may not be running.\n"
		anchor := regexp.MustCompile(`(?m)^\[edikt:agents:sha256\]: # [0-9a-f]{64}
`)
		originalBlock := anchor.ReplaceAllString(codexRead(t, root, "AGENTS.md"), "")
		for _, config := range []string{hooksOnConfig, "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: false\n", hooksOnConfig, "platforms: [claude, codex]\n"} {
			codexWrite(t, root, ".edikt/config.yaml", config)
			codexMustCompile(t, root)
			hooksAssertFiles(t, root, config == hooksOnConfig)
			after := hooksOtherOutputs(t, root)
			delete(after, "AGENTS.md")
			if !reflect.DeepEqual(before, after) {
				t.Fatal("hooks toggle changed unrelated output surfaces")
			}
			block := codexRead(t, root, "AGENTS.md")
			wantSentences := 0
			if config == hooksOnConfig {
				wantSentences = 1
			}
			if strings.Count(block, sentence) != wantSentences {
				t.Fatalf("hooks toggle: want %d status sentences", wantSentences)
			}
			unchanged := strings.ReplaceAll(anchor.ReplaceAllString(block, ""), sentence, "")
			if unchanged != originalBlock {
				t.Fatal("hooks toggle changed AGENTS.md beyond the status sentence and hash")
			}
		}
	})

	t.Run("platform-removal", func(t *testing.T) {
		root := codexOutputFixture(t)
		codexWrite(t, root, ".edikt/config.yaml", hooksOnConfig)
		codexMustCompile(t, root)
		hooksAssertFiles(t, root, true)
		host := codexSnapshot(t, filepath.Join(root, ".claude"))
		codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\ncodex:\n  hooks:\n    enabled: true\n")
		codexMustCompile(t, root)
		hooksAssertFiles(t, root, false)
		if !reflect.DeepEqual(host, codexSnapshot(t, filepath.Join(root, ".claude"))) {
			t.Fatal("platform removal changed host tree")
		}
	})
	if !reflect.DeepEqual(hb, codexSnapshot(t, home)) || !reflect.DeepEqual(cb, codexSnapshot(t, codexHome)) {
		t.Fatal("compile wrote outside project")
	}
}

func TestCodexHooksCheckAgreesWithCompile(t *testing.T) {
	t.Setenv("EDIKT_HOME", t.TempDir()) // isolate protected-output records from the user install
	t.Run("host-only-symlinked-codex", func(t *testing.T) {
		root, outside := codexOutputFixture(t), t.TempDir()
		codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
		codexMustCompile(t, root)
		codexWrite(t, outside, "hooks.json", "user hooks\n")
		if err := os.Symlink(outside, filepath.Join(root, ".codex")); err != nil {
			t.Fatal(err)
		}
		before, beforeOutside := codexSnapshot(t, filepath.Join(root, ".claude")), codexSnapshot(t, outside)
		codexMustCompile(t, root)
		if out, err := codexCheck(t, root); err != nil {
			t.Fatalf("disabled symlink check: %v\n%s", err, out)
		}
		if enabled, drifts, err := CompareCodexOutputs(root); enabled || err != nil || len(drifts) != 0 {
			t.Fatalf("disabled symlink diagnostic: %t, %+v, %v", enabled, drifts, err)
		}
		if target, err := os.Readlink(filepath.Join(root, ".codex")); err != nil || target != outside {
			t.Fatalf("user symlink changed: %q, %v", target, err)
		}
		if !reflect.DeepEqual(before, codexSnapshot(t, filepath.Join(root, ".claude"))) || !reflect.DeepEqual(beforeOutside, codexSnapshot(t, outside)) {
			t.Fatal("disabled symlink changed existing outputs or user files")
		}
		for _, path := range []string{"AGENTS.md", ".agents"} {
			if _, err := os.Lstat(filepath.Join(root, path)); !os.IsNotExist(err) {
				t.Fatalf("host-only compile created %s: %v", path, err)
			}
		}
	})
	t.Run("relative-project-root", func(t *testing.T) {
		root := codexOutputFixture(t)
		codexWrite(t, root, ".edikt/config.yaml", hooksOnConfig)
		t.Chdir(root)
		codexMustCompile(t, ".")
		hooksAssertFiles(t, root, true)
		if out, err := codexCheck(t, "."); err != nil {
			t.Fatalf("relative root check: %v\n%s", err, out)
		}
		if enabled, drifts, err := CompareCodexOutputs("."); !enabled || err != nil || len(drifts) != 0 {
			t.Fatalf("relative root diagnostic: %t, %+v, %v", enabled, drifts, err)
		}
	})
	for _, config := range []string{hooksOnConfig, "platforms: [claude, codex]\n", "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: false\n", "platforms: [claude]\n", ""} {
		t.Run(config, func(t *testing.T) {
			root := codexOutputFixture(t)
			codexWrite(t, root, ".edikt/config.yaml", config)
			codexMustCompile(t, root)
			wantHooks := config == hooksOnConfig
			if wantHooks {
				if err := os.Remove(filepath.Join(root, codexhooks.HooksPath)); err != nil {
					t.Fatal(err)
				}
			} else if err := codexhooks.Compile(root, true); err != nil {
				t.Fatal(err)
			}
			before := codexSnapshot(t, root)
			out, err := codexCheck(t, root)
			if err == nil || !strings.Contains(out+err.Error(), codexhooks.HooksPath) {
				t.Fatalf("check missed hooks drift: %v\n%s", err, out)
			}
			_, drifts, err := CompareCodexOutputs(root)
			found := false
			for _, d := range drifts {
				found = found || d.Path == codexhooks.HooksPath
			}
			if err != nil || !found {
				t.Fatalf("diagnostic missed hooks drift: %v, %+v", err, drifts)
			}
			if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
				t.Fatal("checks wrote files")
			}
			codexMustCompile(t, root)
			hooksAssertFiles(t, root, wantHooks)
			if out, err := codexCheck(t, root); err != nil {
				t.Fatalf("compile did not resolve drift: %v\n%s", err, out)
			}
			enabled, drifts, err := CompareCodexOutputs(root)
			if err != nil || len(drifts) != 0 || enabled != strings.Contains(config, ", codex") {
				t.Fatalf("diagnostic after compile: enabled=%t, drifts=%+v, err=%v", enabled, drifts, err)
			}
		})
	}

	for _, damage := range []string{"unmarked", "edited", "bad-marker"} {
		for _, config := range []string{hooksOnConfig, "platforms: [claude, codex]\n", "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: false\n", "platforms: [claude]\n", "platforms: [claude]\ncodex:\n  hooks:\n    enabled: true\n", ""} {
			t.Run(damage+config, func(t *testing.T) {
				root := codexOutputFixture(t)
				codexWrite(t, root, ".edikt/config.yaml", config)
				codexMustCompile(t, root)
				if err := codexhooks.Compile(root, true); err != nil {
					t.Fatal(err)
				}
				switch damage {
				case "unmarked":
					if err := os.Remove(filepath.Join(root, codexhooks.MarkerPath)); err != nil {
						t.Fatal(err)
					}
				case "edited":
					codexWrite(t, root, codexhooks.HooksPath, "user hooks\n")
				case "bad-marker":
					codexWrite(t, root, codexhooks.MarkerPath, "{}\n")
				}
				before := codexSnapshot(t, root)
				otherOutputs := hooksOtherOutputs(t, root)
				wantRefusal := damage != "unmarked" || config == hooksOnConfig
				for _, check := range []bool{true, false} {
					var err error
					if check {
						_, err = codexCheck(t, root)
					} else {
						_, err = codexCompile(t, root)
					}
					if wantRefusal {
						if err == nil || !strings.Contains(err.Error(), codexhooks.HooksPath) {
							t.Fatalf("check=%t accepted unverified hooks: %v", check, err)
						}
						if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
							t.Fatal("refusal changed files")
						}
					} else {
						if err != nil {
							t.Fatalf("check=%t refused user hooks while disabled: %v", check, err)
						}
						if before[codexhooks.HooksPath] != codexSnapshot(t, root)[codexhooks.HooksPath] {
							t.Fatal("disabled hooks changed user file")
						}
						if _, err := os.Lstat(filepath.Join(root, codexhooks.MarkerPath)); !os.IsNotExist(err) {
							t.Fatalf("disabled hooks created ownership marker: %v", err)
						}
						if !reflect.DeepEqual(otherOutputs, hooksOtherOutputs(t, root)) {
							t.Fatal("disabled hooks changed existing output surfaces")
						}
					}
				}
				_, drifts, err := CompareCodexOutputs(root)
				if wantRefusal {
					if err == nil || !strings.Contains(err.Error(), codexhooks.HooksPath) {
						t.Fatalf("diagnostic accepted unverified hooks: %v", err)
					}
				} else if err != nil || len(drifts) != 0 {
					t.Fatalf("diagnostic reported drift for disabled user hooks: %v, %+v", err, drifts)
				}
			})
		}
	}
}

func TestCodexHooksConfigValidation(t *testing.T) {
	for _, tc := range []struct{ body, key string }{
		{"codex: null\n", "codex"},
		{"codex: []\n", "codex"},
		{"codex: true\n", "codex"},
		{"codex:\n  hooks: null\n", "codex.hooks"},
		{"codex:\n  hooks: []\n", "codex.hooks"},
		{"codex:\n  hooks: false\n", "codex.hooks"},
	} {
		t.Run(tc.body, func(t *testing.T) { hooksRejectConfig(t, tc.body, tc.key) })
	}
	for _, value := range []string{"null", "0", "1", "yes", "on", "\"true\"", "\"false\"", "[]", "{}", "!!bool invalid", "'true; touch /tmp/pwned'"} {
		t.Run(value, func(t *testing.T) {
			hooksRejectConfig(t, "codex:\n  hooks:\n    enabled: "+value+"\n", "codex.hooks.enabled")
		})
	}
}

func hooksRejectConfig(t *testing.T, body, key string) {
	t.Helper()
	root := codexOutputFixture(t)
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\n"+body)
	before := codexSnapshot(t, root)
	for _, check := range []bool{false, true} {
		var err error
		if check {
			_, err = codexCheck(t, root)
		} else {
			_, err = codexCompile(t, root)
		}
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("check=%t accepted invalid %s: %v", check, key, err)
		}
	}
	if _, _, err := CompareCodexOutputs(root); err == nil || !strings.Contains(err.Error(), key) {
		t.Fatalf("diagnostic accepted invalid %s: %v", key, err)
	}
	if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
		t.Fatal("invalid config wrote files")
	}
}
