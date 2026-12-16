package codexhooks_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
)

func TestReviewRouteResolution(t *testing.T) {
	verified := map[string]codexhooks.VerifiedVersion{
		"0.166.0": {HooksMeasured: true},
		"9.8.7":   {HooksMeasured: true, FreshContextConfirmed: true},
	}
	for _, tc := range []struct {
		name, route, version, running, configured, want string
		unattended                                      bool
	}{
		{"default", "", "9.8.7", "codex", "", "subagent", false},
		{"auto-confirmed", "auto", "9.8.7", "codex", "codex", "subagent", false},
		{"auto-hooks-only", "auto", "0.166.0", "codex", "", "launcher", false},
		{"auto-unknown", "auto", "9.8.8", "codex", "", "launcher", false},
		{"auto-no-version", "auto", "", "codex", "", "launcher", false},
		{"launcher", "launcher", "9.8.7", "codex", "", "launcher", false},
		{"explicit", "subagent", "", "codex", "", "subagent", false},
		{"unattended-auto", "auto", "9.8.7", "codex", "", "launcher", true},
		{"unattended-explicit", "subagent", "9.8.7", "codex", "", "launcher", true},
		{"foreign-configured", "subagent", "9.8.7", "codex", "other", "launcher", false},
		{"foreign-running", "subagent", "9.8.7", "other", "other", "launcher", false},
		{"unknown-running", "subagent", "9.8.7", "", "", "launcher", false},
		{"not-exact-version", "auto", "v9.8.7", "codex", "", "launcher", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := codexhooks.ResolveReviewRoute(tc.route, tc.version, verified, tc.unattended, tc.running, tc.configured)
			if err != nil || got != tc.want {
				t.Fatalf("route = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	if _, err := codexhooks.ResolveReviewRoute("Subagent", "", nil, true, "", ""); err == nil || !strings.Contains(err.Error(), "codex.review.route") {
		t.Fatalf("invalid route accepted: %v", err)
	}
}

func TestReviewRouteAutoResolution(t *testing.T) {
	verified := codexhooks.VerifiedVersions()
	if len(verified) != 1 || !verified["0.166.0"].HooksMeasured || verified["0.166.0"].FreshContextConfirmed {
		t.Fatalf("unexpected shipped evidence: %+v", verified)
	}
	for _, version := range []string{"", "0.166.0", "0.166.1"} {
		got, err := codexhooks.ResolveReviewRoute("auto", version, verified, false, "codex", "")
		if err != nil || got != "launcher" {
			t.Fatalf("auto %q = %q, %v", version, got, err)
		}
	}
	verified["0.166.0"] = codexhooks.VerifiedVersion{FreshContextConfirmed: true}
	if codexhooks.VerifiedVersions()["0.166.0"].FreshContextConfirmed {
		t.Fatal("caller mutated committed evidence")
	}
}

func reviewerFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("EDIKT_HOME", t.TempDir())
	t.Setenv("EDIKT_ROOT", t.TempDir())
	root := t.TempDir()
	data, err := os.ReadFile("../../../../templates/agents/edikt-reviewer.md")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "templates/agents/edikt-reviewer.md", data)
	return root
}

func reviewerInstructions(t *testing.T, data []byte) string {
	t.Helper()
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "developer_instructions = "); ok {
			var body string
			if err := json.Unmarshal([]byte(value), &body); err != nil {
				t.Fatal(err)
			}
			return body
		}
	}
	t.Fatal("missing developer_instructions")
	return ""
}

func TestReviewerAgentTomlGeneration(t *testing.T) {
	root := reviewerFixture(t)
	if err := codexhooks.CompileReviewerAgent(root, "launcher"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, codexhooks.ReviewerAgentPath)); !os.IsNotExist(err) {
		t.Fatalf("launcher created agent: %v", err)
	}
	if drift, err := codexhooks.CheckReviewerAgent(root, "subagent"); err != nil || !drift {
		t.Fatalf("missing agent not stale: %t %v", drift, err)
	}
	if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
		t.Fatal(err)
	}
	first := read(t, root, codexhooks.ReviewerAgentPath)
	if !bytes.Contains(first, []byte("name = \"edikt-reviewer\"")) || bytes.Contains(first, []byte("model =")) || bytes.Contains(first, []byte("sandbox_mode =")) {
		t.Fatalf("unexpected definition: %s", first)
	}
	if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, read(t, root, codexhooks.ReviewerAgentPath)) {
		t.Fatal("non-deterministic definition")
	}
	if drift, err := codexhooks.CheckReviewerAgent(root, "subagent"); err != nil || drift {
		t.Fatalf("fresh agent stale: %t %v", drift, err)
	}
	if drift, err := codexhooks.CheckReviewerAgent(root, "launcher"); err != nil || !drift {
		t.Fatalf("owned removal not stale: %t %v", drift, err)
	}
	if err := codexhooks.CompileReviewerAgent(root, "launcher"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, codexhooks.ReviewerAgentPath)); !os.IsNotExist(err) {
		t.Fatalf("owned agent remains: %v", err)
	}
}

func TestGeneratesReviewerAgentFromSharedBody(t *testing.T) {
	root := reviewerFixture(t)
	for _, rel := range []string{"templates/agents/edikt-reviewer.md", ".edikt/templates/agents/edikt-reviewer.md"} {
		if rel[0] == '.' {
			write(t, root, rel, []byte("---\nname: edikt-reviewer\n---\n\nChanged shared body.\nQuotes: \" \\ é\t\x7f\n"))
		}
		if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
			t.Fatal(err)
		}
		source := string(read(t, root, rel))
		_, body, ok := strings.Cut(source[4:], "\n---\n")
		if !ok {
			t.Fatal("template frontmatter missing")
		}
		if got := reviewerInstructions(t, read(t, root, codexhooks.ReviewerAgentPath)); got != body {
			t.Fatalf("body differs: %q != %q", got, body)
		}
		if rel[0] != '.' {
			err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !strings.HasSuffix(path, ".go") {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if bytes.Contains(data, []byte(body)) {
					t.Errorf("second reviewer body in Go tree: %s", path)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Run("installed-payload", func(t *testing.T) {
		root := reviewerFixture(t)
		payload := t.TempDir()
		data := read(t, root, "templates/agents/edikt-reviewer.md")
		write(t, payload, "current/templates/agents/edikt-reviewer.md", data)
		t.Setenv("EDIKT_ROOT", payload)
		if err := os.Remove(filepath.Join(root, "templates/agents/edikt-reviewer.md")); err != nil {
			t.Fatal(err)
		}
		if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
			t.Fatal(err)
		}
		_, want, _ := strings.Cut(string(data[4:]), "\n---\n")
		if got := reviewerInstructions(t, read(t, root, codexhooks.ReviewerAgentPath)); got != want {
			t.Fatal("installed payload body differs")
		}
	})
}

func TestReviewerAgentOwnershipMarker(t *testing.T) {
	for _, damage := range []string{"unmarked", "edited", "bad-hash", "symlink", "ancestor-symlink"} {
		t.Run(damage, func(t *testing.T) {
			root := reviewerFixture(t)
			if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
				t.Fatal(err)
			}
			original := read(t, root, codexhooks.ReviewerAgentPath)
			switch damage {
			case "unmarked":
				write(t, root, codexhooks.ReviewerAgentPath, []byte("name = \"mine\"\n"))
			case "edited":
				write(t, root, codexhooks.ReviewerAgentPath, append(original, []byte("# user edit\n")...))
			case "bad-hash":
				write(t, root, codexhooks.ReviewerAgentPath, bytes.Replace(original, []byte("sha256:"), []byte("sha256:bad"), 1))
			case "symlink":
				outside := filepath.Join(t.TempDir(), "agent.toml")
				if err := os.WriteFile(outside, original, 0644); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(root, codexhooks.ReviewerAgentPath)); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(root, codexhooks.ReviewerAgentPath)); err != nil {
					t.Fatal(err)
				}
			case "ancestor-symlink":
				if err := os.Rename(filepath.Join(root, ".codex/agents"), filepath.Join(root, "agents")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(root, "agents"), filepath.Join(root, ".codex/agents")); err != nil {
					t.Fatal(err)
				}
			}
			before := read(t, root, codexhooks.ReviewerAgentPath)
			for _, route := range []string{"subagent", "launcher"} {
				for _, check := range []bool{false, true} {
					var err error
					if check {
						_, err = codexhooks.CheckReviewerAgent(root, route)
					} else {
						err = codexhooks.CompileReviewerAgent(root, route)
					}
					// Disabled reconciliation preserves a user-owned unmarked file.
					if damage == "unmarked" && route == "launcher" {
						if err != nil {
							t.Fatal(err)
						}
					} else if err == nil || !strings.Contains(err.Error(), codexhooks.ReviewerAgentPath) {
						t.Fatalf("%s check=%t accepted %s: %v", route, check, damage, err)
					}
					if !bytes.Equal(before, read(t, root, codexhooks.ReviewerAgentPath)) {
						t.Fatal("ownership refusal modified file")
					}
				}
			}
		})
	}
}
