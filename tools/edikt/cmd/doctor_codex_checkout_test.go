package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"gopkg.in/yaml.v3"
)

func doctorCheckoutFixture(t *testing.T) (string, string, string) {
	t.Helper()
	base := resolvedTempDir(t)
	for _, key := range []string{"HOME", "EDIKT_HOME", "EDIKT_ROOT", "XDG_CONFIG_HOME", "CODEX_HOME"} {
		dir := filepath.Join(base, key)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, dir)
	}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG_PARAMETERS"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("CI", "")
	t.Setenv("GITHUB_ACTIONS", "")
	main := filepath.Join(base, "main")
	if err := os.Mkdir(main, 0700); err != nil {
		t.Fatal(err)
	}
	gitAt(t, main, "init", "-q", "--initial-branch=main")
	writeFile(t, filepath.Join(main, ".edikt/config.yaml"), "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: true\n")
	writeFile(t, filepath.Join(main, ".codex/hooks.json"), "{}\n")
	gitAt(t, main, "add", ".")
	gitAt(t, main, "commit", "-qm", "fixture")
	linked, clone := filepath.Join(base, "linked"), filepath.Join(base, "clone")
	gitAt(t, main, "worktree", "add", "-qb", "linked", linked)
	gitAt(t, main, "clone", "-q", "--no-local", main, clone)
	return main, linked, clone
}

func TestDoctorWorktreeAndCloneStatements(t *testing.T) {
	main, linked, clone := doctorCheckoutFixture(t)
	for _, root := range []string{main, linked, clone} {
		var out bytes.Buffer
		if n := runCodexCheckoutCheck(root, &out); n != 0 {
			t.Fatal(n, out.String())
		}
		text := out.String()
		for _, want := range []string{"delivery map: " + filepath.Join(root, ".claude/rules/governance/delivery-map.yaml"), "integrity record: "} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q:\n%s", want, text)
			}
		}
		path, err := codexhooks.IntegrityPath(root)
		if err != nil || !strings.Contains(text, path) {
			t.Fatalf("wrong integrity key: %v\n%s", err, text)
		}
		if root == linked {
			for _, want := range []string{"linked worktree", "as observed in Codex 0.166.0", "hooks are read from the main checkout", main, "only when this worktree carries .codex/hooks.json"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q:\n%s", want, text)
				}
			}
			if strings.Count(text, "supplies both the delivery map and integrity record:") != 1 || !strings.Contains(text, "this worktree supplies both the delivery map and integrity record: "+linked) || strings.Contains(text, "delivery map: "+filepath.Join(main, ".claude")) || !strings.Contains(text, "folder trust applies to the repository root; hooks need review") || !strings.Contains(text, "separate-clone behaviour: unmeasured") {
				t.Fatal(text)
			}
		} else if !strings.Contains(text, "not a linked worktree") || strings.Contains(text, "separate clone") || strings.Contains(text, "separate-clone") {
			t.Fatal(text)
		}
	}
}

func TestDoctorWorktreeAndCloneOutput(t *testing.T) {
	main, linked, clone := doctorCheckoutFixture(t)
	for _, root := range []string{linked, clone} {
		c := exec.Command(buildBinary(t), "doctor")
		c.Dir = root
		output, _ := c.CombinedOutput()
		text := string(output)
		want := "not a linked worktree"
		if root == linked {
			want = "hooks are read from the main checkout " + main
		}
		if !strings.Contains(text, want) || !strings.Contains(text, "Codex review route: launcher") {
			t.Fatal(text)
		}
	}
}

func TestDoctorHooksOffCheckoutQuiet(t *testing.T) {
	main, linked, _ := doctorCheckoutFixture(t)
	for _, root := range []string{main, linked} {
		for _, option := range []string{"false", "invalid"} {
			writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "platforms: [claude, codex]\ncodex:\n  hooks:\n    enabled: "+option+"\n")
			var out bytes.Buffer
			warnings := runCodexHooksCheck(root, os.Getenv("EDIKT_ROOT"), &out)
			want := "Codex hooks: OFF"
			wantWarnings := 0
			if option == "invalid" {
				want = "Codex hooks: DEGRADED (internal-error); invalid hooks option"
				wantWarnings = 1
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if warnings != wantWarnings || len(lines) != 2 || lines[0] != want || !strings.Contains(lines[1], "Codex review route: launcher") {
				t.Fatalf("warnings=%d output=%s", warnings, out.String())
			}
			command := exec.Command(buildBinary(t), "doctor")
			command.Dir = root
			output, _ := command.CombinedOutput()
			if !bytes.Contains(output, []byte(want)) || !bytes.Contains(output, []byte("Codex review route: launcher")) {
				t.Fatal(string(output))
			}
			for _, forbidden := range []string{"Codex checkout:", "delivery map:", "integrity record:", "hooks are read from", "edikt PATH:", "folder trust applies"} {
				if bytes.Contains(output, []byte(forbidden)) {
					t.Fatalf("hooks %s leaked %q:\n%s", option, forbidden, output)
				}
			}
		}
	}
}

func TestDoctorWorktreeStatementFollowsEvidence(t *testing.T) {
	_, linked, _ := doctorCheckoutFixture(t)
	for _, confirmed := range []bool{false, true} {
		name := "unconfirmed"
		if confirmed {
			name = "confirmed"
		}
		t.Run(name, func(t *testing.T) {
			original := doctorWorktreeEvidenceConfirmed
			t.Cleanup(func() { doctorWorktreeEvidenceConfirmed = original })
			doctorWorktreeEvidenceConfirmed = confirmed
			var out bytes.Buffer
			warnings := runCodexCheckoutCheck(linked, &out)
			if got := strings.Contains(out.String(), "worktree hook source: unverified"); got != !confirmed {
				t.Fatal(out.String())
			}
			if got := strings.Contains(out.String(), "as observed in Codex 0.166.0, hooks are read from the main checkout"); got != confirmed {
				t.Fatal(out.String())
			}
			if (warnings == 0) != confirmed {
				t.Fatal(warnings, out.String())
			}
		})
	}
	if err := os.Remove(filepath.Join(linked, ".codex/hooks.json")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	runCodexCheckoutCheck(linked, &out)
	if !strings.Contains(out.String(), "no hooks loaded from main were observed when this file is absent") {
		t.Fatal(out.String())
	}
}

func TestDoctorWorktreeEvidenceMatchesProbe(t *testing.T) {
	data, err := os.ReadFile("../../../test/probes/results/spec031-assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		ID       string   `yaml:"id"`
		Verdict  string   `yaml:"verdict"`
		Version  string   `yaml:"codex_version"`
		Evidence []string `yaml:"evidence"`
	}
	if err := yaml.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, row := range rows {
		if row.ID != "A1" {
			continue
		}
		count++
		if row.Version != "codex-cli 0.166.0" {
			t.Fatalf("worktree statement version differs from A1: %q", row.Version)
		}
		switch row.Verdict {
		case "confirmed", "refuted":
			if len(row.Evidence) == 0 {
				t.Fatal("A1 verdict has no evidence")
			}
		case "unmeasured":
		default:
			t.Fatalf("unknown A1 verdict: %q", row.Verdict)
		}
		if doctorWorktreeEvidenceConfirmed != (row.Verdict == "confirmed") {
			t.Fatalf("built-in worktree evidence disagrees with A1 verdict %q", row.Verdict)
		}
	}
	if count != 1 {
		t.Fatalf("want exactly one A1 observation, got %d", count)
	}
}

func TestDoctorReportsReviewRoute(t *testing.T) {
	main, _, _ := doctorCheckoutFixture(t)
	for _, tc := range []struct {
		route, version, harness, want string
		unattended                    bool
	}{
		{"auto", "", "codex", "launcher", false},
		{"auto", "0.166.0", "codex", "launcher", false},
		{"auto", "0.999.0", "codex", "launcher", false},
		{"subagent", "0.166.0", "codex", "subagent", false},
		{"subagent", "0.166.0", "codex", "launcher", true},
		{"subagent", "0.166.0", "other", "launcher", false},
		{"launcher", "0.166.0", "codex", "launcher", false},
	} {
		writeFile(t, filepath.Join(main, ".edikt/config.yaml"), "platforms: [claude, codex]\ncodex:\n  review:\n    route: "+tc.route+"\nreview:\n  harness: ignored\n  model: ignored\n")
		var out bytes.Buffer
		if n := reportDoctorReviewRoute(main, codexhooks.ReviewContext{InstalledCodexVersion: tc.version, RunningHarness: tc.harness, Unattended: tc.unattended}, &out); n != 0 {
			t.Fatal(n, out.String())
		}
		text := out.String()
		if !strings.Contains(text, "Codex review route: "+tc.want) || !strings.Contains(text, "fresh-context: unverified") || strings.Contains(text, "read-only") {
			t.Fatal(text)
		}
	}
	writeFile(t, filepath.Join(main, ".edikt/config.yaml"), "platforms: [claude, codex]\ncodex:\n  review:\n    route: invalid\n")
	var out bytes.Buffer
	if n := reportDoctorReviewRoute(main, codexhooks.ReviewContext{RunningHarness: "codex"}, &out); n != 1 || !strings.Contains(out.String(), "route: unverified") {
		t.Fatal(n, out.String())
	}
}

func TestDoctorCheckoutUnknownAndDisabled(t *testing.T) {
	main, _, _ := doctorCheckoutFixture(t)
	// A non-Git project is not evidence of a separate clone.
	root := filepath.Join(filepath.Dir(main), "non-git")
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "platforms: [claude, codex]\n")
	var out bytes.Buffer
	if n := runCodexCheckoutCheck(root, &out); n == 0 || !strings.Contains(out.String(), "checkout: unverified") || strings.Contains(out.String(), "separate clone:") {
		t.Fatal(n, out.String())
	}
	writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "platforms: [claude]\n")
	out.Reset()
	if n := runCodexCheckoutCheck(root, &out); n != 0 || out.Len() != 0 {
		t.Fatal(n, out.String())
	}
}
