package govrun

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/codexhooks"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/model"
)

func reviewCompileFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("EDIKT_HOME", t.TempDir())
	t.Setenv("EDIKT_ROOT", t.TempDir())
	t.Setenv("CI", "")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("EDIKT_INVOKER", "")
	root := codexOutputFixture(t)
	data, err := os.ReadFile("../../../../templates/agents/edikt-reviewer.md")
	if err != nil {
		t.Fatal(err)
	}
	codexWrite(t, root, "templates/agents/edikt-reviewer.md", string(data))
	return root
}

func runReviewCompile(t *testing.T, root string, check bool) (string, error) {
	t.Helper()
	var out bytes.Buffer
	_, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, OnLoss: "accept", CheckOnly: check, Stdout: &out, Stderr: &out}, model.RealClock{})
	return out.String(), err
}

func TestReviewRouteConfigValidation(t *testing.T) {
	for _, value := range []string{"null", "''", "[]", "{}", "true", "0", "'AUTO'", "'subagent '", "'subagent; x'", "'../subagent'"} {
		t.Run(value, func(t *testing.T) {
			hooksRejectConfig(t, "codex:\n  review:\n    route: "+value+"\n", "codex.review.route")
		})
	}
	for _, value := range []string{"null", "[]", "true", "launcher"} {
		t.Run("review-"+value, func(t *testing.T) { hooksRejectConfig(t, "codex:\n  review: "+value+"\n", "codex.review") })
	}
	for _, body := range []string{"", "codex: {}\n", "codex:\n  review: {}\n", "codex:\n  review:\n    route: auto\n", "review:\n  harness: ignored\n  model: []\n"} {
		cfg, err := configBytes([]byte(body), defaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		got, err := cfg.ResolveCodexReviewRoute(codexhooks.ReviewContext{RunningHarness: "codex", InstalledCodexVersion: "0.166.0"})
		if err != nil || got != "launcher" {
			t.Fatalf("%q = %q, %v", body, got, err)
		}
	}
	// Neither reserved config key affects generation or pins a model into the
	// generated definition.
	root := reviewCompileFixture(t)
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\ncodex:\n  review:\n    route: subagent\nreview:\n  harness: ignored\n  model: []\n")
	if out, err := runReviewCompile(t, root, false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if body := codexRead(t, root, codexhooks.ReviewerAgentPath); strings.Contains(body, "model =") {
		t.Fatal("reserved model implemented")
	}
}

func TestReviewerAgentCompileWiring(t *testing.T) {
	root := reviewCompileFixture(t)
	codexWrite(t, root, ".edikt/config.yaml", hooksOnConfig+"  review:\n    route: subagent\n")
	if out, err := runReviewCompile(t, root, false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	first := codexRead(t, root, codexhooks.ReviewerAgentPath)
	if outcome, paths := codexhooks.CheckIntegrity(root); outcome != hookmatch.SessionRan {
		t.Fatalf("integrity: %s %v", outcome, paths)
	}
	if out, err := runReviewCompile(t, root, true); err != nil {
		t.Fatalf("fresh check: %v\n%s", err, out)
	}
	if _, drifts, err := CompareCodexOutputs(root); err != nil || len(drifts) != 0 {
		t.Fatalf("fresh diagnostics: %+v, %v", drifts, err)
	}
	if err := os.Remove(filepath.Join(root, codexhooks.ReviewerAgentPath)); err != nil {
		t.Fatal(err)
	}
	if out, err := runReviewCompile(t, root, true); err == nil || !strings.Contains(out+err.Error(), codexhooks.ReviewerAgentPath) {
		t.Fatalf("missing definition not stale: %v\n%s", err, out)
	}
	if _, drifts, err := CompareCodexOutputs(root); err != nil || len(drifts) != 1 || drifts[0].Path != codexhooks.ReviewerAgentPath {
		t.Fatalf("missing diagnostic: %+v, %v", drifts, err)
	}
	if out, err := runReviewCompile(t, root, false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if codexRead(t, root, codexhooks.ReviewerAgentPath) != first {
		t.Fatal("non-deterministic regeneration")
	}
	before := hooksOtherOutputs(t, root)
	// Removing the platform removes the owned definition without reading a
	// template or changing any host output.
	host := codexSnapshot(t, filepath.Join(root, ".claude"))
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude]\n")
	if out, err := runReviewCompile(t, root, false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, codexhooks.ReviewerAgentPath)); !os.IsNotExist(err) {
		t.Fatalf("owned definition remains: %v", err)
	}
	if !reflect.DeepEqual(host, codexSnapshot(t, filepath.Join(root, ".claude"))) {
		t.Fatal("platform toggle changed host outputs")
	}
	if len(before) == 0 {
		t.Fatal("no previous surfaces observed")
	}
}

func TestReviewerAgentCompileWithoutReviewContext(t *testing.T) {
	for _, route := range []string{"subagent", "auto", "launcher"} {
		t.Run(route, func(t *testing.T) {
			root := reviewCompileFixture(t)
			codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\ncodex:\n  review:\n    route: "+route+"\n")
			if out, err := runReviewCompile(t, root, false); err != nil {
				t.Fatalf("compile without host context: %v\n%s", err, out)
			}
			path := filepath.Join(root, codexhooks.ReviewerAgentPath)
			var first string
			if route == "subagent" {
				first = codexRead(t, root, codexhooks.ReviewerAgentPath)
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("route %s generated reviewer: %v", route, err)
			}
			for _, env := range []string{"CI", "GITHUB_ACTIONS", "EDIKT_INVOKER"} {
				t.Run(env, func(t *testing.T) {
					value := "true"
					if env == "EDIKT_INVOKER" {
						value = "ci"
					}
					t.Setenv(env, value)
					if out, err := runReviewCompile(t, root, true); err != nil {
						t.Fatalf("environment changed compile check: %v\n%s", err, out)
					}
					if _, drifts, err := CompareCodexOutputs(root); err != nil || len(drifts) != 0 {
						t.Fatalf("environment changed diagnostics: %+v, %v", drifts, err)
					}
					if out, err := runReviewCompile(t, root, false); err != nil {
						t.Fatalf("recompile: %v\n%s", err, out)
					}
					if route == "subagent" {
						if body := codexRead(t, root, codexhooks.ReviewerAgentPath); body != first {
							t.Fatal("environment changed reviewer definition")
						}
					} else if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatalf("route %s generated reviewer: %v", route, err)
					}
				})
			}
		})
	}
}

func TestReviewerAgentCompilePreflight(t *testing.T) {
	for _, damage := range []string{"unmarked", "edited", "missing-source", "empty-source", "malformed-source"} {
		t.Run(damage, func(t *testing.T) {
			root := reviewCompileFixture(t)
			codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\ncodex:\n  review:\n    route: subagent\n")
			// Establish the existing output tree and compile lock before testing
			// that a rejected reviewer update leaves those bytes untouched.
			codexMustCompile(t, root)
			switch damage {
			case "unmarked":
				codexWrite(t, root, codexhooks.ReviewerAgentPath, "name = \"mine\"\n")
			case "edited":
				if err := codexhooks.CompileReviewerAgent(root, "subagent"); err != nil {
					t.Fatal(err)
				}
				codexWrite(t, root, codexhooks.ReviewerAgentPath, codexRead(t, root, codexhooks.ReviewerAgentPath)+"# changed\n")
			case "missing-source":
				if err := os.Remove(filepath.Join(root, "templates/agents/edikt-reviewer.md")); err != nil {
					t.Fatal(err)
				}
			case "empty-source":
				codexWrite(t, root, "templates/agents/edikt-reviewer.md", "---\nname: edikt-reviewer\n---\n")
			case "malformed-source":
				codexWrite(t, root, "templates/agents/edikt-reviewer.md", "---\nunclosed\n")
			}
			before := codexSnapshot(t, root)
			for _, check := range []bool{true, false} {
				if out, err := runReviewCompile(t, root, check); err == nil || !strings.Contains(err.Error(), codexhooks.ReviewerAgentPath) {
					t.Fatalf("check=%t accepted %s: %v\n%s", check, damage, err, out)
				}
				if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
					t.Fatal("failed preflight changed files")
				}
			}
		})
	}
}
