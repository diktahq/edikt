package cmd

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// resolvedTempDir matches the canonical paths returned by doctor.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func doctorCodexFixture(t *testing.T, codex bool) string {
	t.Helper()
	base := resolvedTempDir(t)
	for key, sub := range map[string]string{"HOME": "home", "CLAUDE_HOME": "profile", "CLAUDE_CONFIG_DIR": "profile", "EDIKT_HOME": "edikt", "EDIKT_ROOT": "edikt", "XDG_CONFIG_HOME": "xdg"} {
		p := filepath.Join(base, sub)
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, p)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(base, "tools")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte("#!/bin/sh\nprintf '3.fixture\\n'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("GIT_CONFIG_PARAMETERS", "")
	root := filepath.Join(base, "repo")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	doctorCodexGit(t, root, "init", "-q", "--initial-branch=fixture")
	config := "platforms: [claude]\n"
	if codex {
		config = "platforms: [claude, codex]\n"
	}
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), config)
	if codex {
		writeFile(t, filepath.Join(root, "docs/architecture/invariants/INV-001-fixture.md"), "---\nstatus: active\n---\n\n# Rule\n\n## Statement\n\nTest rule.\n")
		writeFile(t, filepath.Join(root, "docs/architecture/invariants/INV-001-fixture.edikt.yaml"), "schema_version: 2\ntopic: testing\npath: docs/architecture/invariants/INV-001-fixture.md\nsignals: [rule]\ndirectives:\n  - text: \"Files MUST survive. (ref: INV-001)\"\n    intent: Preserve files.\n    source_excerpts:\n      - line_start: 9\n        line_end: 9\n        quote: Test rule.\n")
		c := exec.Command(buildBinary(t), "gov", "compile", "--skip-verify")
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("compile: %v\n%s", err, out)
		}
		doctorCodexGit(t, root, "add", "AGENTS.md")
		if _, err := os.Stat(filepath.Join(root, ".agents")); err == nil {
			doctorCodexGit(t, root, "add", ".agents")
		}
	}
	return root
}

func doctorCodexGit(t *testing.T, root string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func doctorCodexRun(t *testing.T, root string) string {
	t.Helper()
	c := exec.Command(buildBinary(t), "doctor")
	c.Dir = root
	out, err := c.CombinedOutput()
	if err != nil && !isExitCode(err, 1) {
		t.Fatalf("doctor: %v\n%s", err, out)
	}
	return string(out)
}

func TestDoctorAgentsOverride(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		t.Run(map[bool]string{false: "tracked", true: "ignored"}[ignored], func(t *testing.T) {
			root := doctorCodexFixture(t, true)
			writeFile(t, filepath.Join(root, "AGENTS.override.md"), "User instructions.\n")
			if ignored {
				writeFile(t, filepath.Join(root, ".gitignore"), "AGENTS.override.md\n")
			} else {
				doctorCodexGit(t, root, "add", "AGENTS.override.md")
			}
			out := doctorCodexRun(t, root)
			if !strings.Contains(out, "Codex reads AGENTS.override.md instead of AGENTS.md at the root, so the edikt block is not loaded") {
				t.Fatalf("missing override warning:\n%s", out)
			}
			if strings.Contains(out, "desktop app copies it into every managed worktree it creates") != ignored {
				t.Fatalf("incorrect ignored-override warning:\n%s", out)
			}
		})
	}
}

func TestDoctorAgentsMdUntracked(t *testing.T) {
	for _, state := range []string{"ignored", "untracked", "tracked"} {
		t.Run(state, func(t *testing.T) {
			root := doctorCodexFixture(t, true)
			if state != "tracked" {
				doctorCodexGit(t, root, "rm", "--cached", "AGENTS.md")
			}
			if state == "ignored" {
				writeFile(t, filepath.Join(root, ".gitignore"), "AGENTS.md\n")
			}
			out := doctorCodexRun(t, root)
			warned := strings.Contains(out, "commit AGENTS.md and .agents/")
			if warned != (state != "tracked") {
				t.Fatalf("wrong tracking warning for %s:\n%s", state, out)
			}
			if warned && (!strings.Contains(out, "new worktrees hold tracked files only") || !strings.Contains(out, "lanes lose the block")) {
				t.Fatalf("missing consequence:\n%s", out)
			}
			if state == "tracked" && strings.Contains(out, "WARN: Codex") {
				t.Fatalf("fresh tracked output must not warn:\n%s", out)
			}
		})
	}
}

func TestDoctorCodexBlockStale(t *testing.T) {
	for _, state := range []string{"stale", "missing-block", "edited", "skill", "missing-skill", "linked-skill"} {
		t.Run(state, func(t *testing.T) {
			root := doctorCodexFixture(t, true)
			path := filepath.Join(root, "AGENTS.md")
			switch state {
			case "stale":
				source := filepath.Join(root, "docs/architecture/invariants/INV-001-fixture.edikt.yaml")
				b, err := os.ReadFile(source)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, source, strings.Replace(string(b), "Files MUST survive", "Files MUST persist", 1))
			case "missing-block":
				writeFile(t, path, "User instructions without a block.\n")
			case "edited":
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, path, strings.Replace(string(b), "hard constraints", "edited constraints", 1))
			default:
				path = filepath.Join(root, ".agents/skills/edikt-governance-authoring/SKILL.md")
				if state == "skill" {
					writeFile(t, path, "<!-- edikt:generated -->\nEdited.\n")
				} else {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					if state == "linked-skill" {
						if err := os.Symlink(filepath.Join(root, "AGENTS.md"), path); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			out := doctorCodexRun(t, root)
			rel, _ := filepath.Rel(root, path)
			if !strings.Contains(out, "WARN: Codex outputs") || !strings.Contains(out, rel) || !strings.Contains(out, "run edikt gov compile") {
				t.Fatalf("missing drift warning:\n%s", out)
			}
		})
	}
}

func TestDoctorClaudeOnlyUnchanged(t *testing.T) {
	root := doctorCodexFixture(t, false)
	writeFile(t, filepath.Join(root, "AGENTS.override.md"), "User instructions.\n")
	got := strings.ReplaceAll(doctorCodexRun(t, root), filepath.Dir(root), "<fixture>")
	// Captured from the unmodified base binary, with only fixture paths normalized.
	const want = `edikt doctor
  EDIKT_ROOT:  <fixture>/edikt
  CLAUDE_ROOT: <fixture>/profile
  python3:     <fixture>/tools/python3 (3.fixture)
  INFO: cosign not on PATH — installs require EDIKT_INSTALL_INSECURE=1 without it
  WARN: no active version (current symlink missing)
  ⚠ no edikt binary on any rung — hooks cannot run
      rung 1 <fixture>/repo/.edikt/bin/edikt — absent
      rung 2 <fixture>/repo/bin/edikt — absent
      rung 3 <fixture>/edikt/bin/edikt — absent
  repository state (read-only — doctor does not fetch; every count below is measured against the last-fetched remote refs, not against the remote)
    checkouts: 1
      <fixture>/repo  fixture
    branches: 0 with NO UPSTREAM, 0 ahead of their last-fetched upstream, 0 UNMEASURED, 0 level
  ── Delivery Gaps ──────────────────────────────
    ok   compiled surface delivers what it declares
  ── Cheat-rate benchmarks ──────────────────────
  No cached cheat-rate reports. Run edikt gov benchmark cheat-rate <id> to generate one.
  ── Compiled-governance quality ────────────────
  No compile-quality grade yet. Run edikt gov grade-compile after gov compile.
  NOTE: route check not run — no compiled governance (no .claude/rules/governance/manifest.yaml); run ` + "`edikt gov compile`" + `
  hook chain: NO JOURNAL — the injection hooks have never run on this machine.
    This is not the same as 'no directives fired'. It means the chain is unwired,
    never invoked, or unable to write its journal. Run ` + "`edikt hook probe`" + `.

Post-flight Scope:
  enabled: true
  effective specialists: [] (none configured as required; auto-detection runs at dispatch time)
  reports dir: <fixture>/repo/.edikt/state/post-flight (none yet)
  telemetry:   <fixture>/repo/.edikt/state/post-flight/.metrics.jsonl (none yet)

Front Door:
  undeclared invoker: no walled-verb calls recorded yet (last 30 days)
result: 3 warnings
`
	if got != want {
		t.Fatalf("host-only output changed:\n%s", got)
	}
}

func TestDoctorCodexChecksWriteNothing(t *testing.T) {
	for _, state := range []string{"fresh", "edited-block", "edited-skill", "missing-outputs"} {
		t.Run(state, func(t *testing.T) {
			root := doctorCodexFixture(t, true)
			writeFile(t, filepath.Join(root, "AGENTS.override.md"), "User instructions.\r\n")
			writeFile(t, filepath.Join(root, ".gitignore"), "AGENTS.override.md\n")
			writeFile(t, filepath.Join(root, ".agents/skills/user-owned/SKILL.md"), "User bytes.\x00\r\n")
			switch state {
			case "edited-block":
				b, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(root, "AGENTS.md"), strings.Replace(string(b), "hard constraints", "edited constraints", 1))
			case "edited-skill":
				writeFile(t, filepath.Join(root, ".agents/skills/edikt-governance-authoring/SKILL.md"), "<!-- edikt:generated -->\nEdited.\n")
			case "missing-outputs":
				if err := os.Remove(filepath.Join(root, "AGENTS.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.RemoveAll(filepath.Join(root, ".agents")); err != nil {
					t.Fatal(err)
				}
			}
			type entry struct {
				Body  string
				Mode  fs.FileMode
				Mtime time.Time
			}
			snapshot := func(stamp bool) map[string]entry {
				t.Helper()
				entries := map[string]entry{}
				for _, rel := range []string{"AGENTS.override.md", "AGENTS.md", ".agents", ".edikt/state"} {
					err := filepath.WalkDir(filepath.Join(root, rel), func(path string, d fs.DirEntry, err error) error {
						if err != nil {
							return err
						}
						if stamp {
							old := time.Unix(1000, 0)
							if err := os.Chtimes(path, old, old); err != nil {
								return err
							}
						}
						info, err := os.Lstat(path)
						if err != nil {
							return err
						}
						var body []byte
						if !d.IsDir() {
							body, err = os.ReadFile(path)
							if err != nil {
								return err
							}
						}
						entries[path] = entry{string(body), info.Mode(), info.ModTime()}
						return nil
					})
					if err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				return entries
			}
			before := snapshot(true)
			out := doctorCodexRun(t, root)
			if !strings.Contains(out, "Codex reads AGENTS.override.md") {
				t.Fatalf("Codex check did not run:\n%s", out)
			}
			if !reflect.DeepEqual(before, snapshot(false)) {
				t.Fatal("doctor changed bytes, modes, mtimes or tree entries")
			}
		})
	}
}

func TestDoctorCodexDisabledRunsNoGit(t *testing.T) {
	for _, config := range []string{"", "platforms: [claude]\n"} {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, ".edikt/config.yaml"), config)
		writeFile(t, filepath.Join(root, "AGENTS.override.md"), "Shadow.\n")
		// Any invocation of git is observable even when it exits unsuccessfully.
		bin := filepath.Join(root, "bin")
		marker := filepath.Join(root, "git-called")
		writeFile(t, filepath.Join(bin, "git"), "#!/bin/sh\nprintf called > '"+marker+"'\nexit 1\n")
		if err := os.Chmod(filepath.Join(bin, "git"), 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		var out bytes.Buffer
		if warnings := runCodexChecks(root, &out); warnings != 0 || out.Len() != 0 {
			t.Fatalf("disabled check emitted %d warnings: %s", warnings, &out)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("disabled check invoked git: %v", err)
		}
	}
}

func TestDoctorCodexDriftWarningCapped(t *testing.T) {
	root := doctorCodexFixture(t, true)
	for i := 0; i < 12; i++ {
		writeFile(t, filepath.Join(root, fmt.Sprintf(".agents/skills/old-%02d/SKILL.md", i)), "<!-- edikt:generated -->\nOld skill.\n")
	}
	var out bytes.Buffer
	if warnings := runCodexChecks(root, &out); warnings != 1 || strings.Count(out.String(), "WARN:") != 1 || !strings.Contains(out.String(), "... and 4 more") {
		t.Fatalf("drift must roll up into one capped warning, got %d:\n%s", warnings, &out)
	}
}
