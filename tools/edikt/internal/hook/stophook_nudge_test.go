package hook

// Regression targets at entry 66344400:
// stophook.go:981 appends the surfaced event but queues no model nudge;
// userpromptsubmit.go:47-87 returns before any pending nudge can be delivered.
// The file writer is absent at entry; its invalid-session test first fails to
// compile, then asserts its whole scratch root remains file-free for ../x.
// Negative cases retain positive delivery controls so an absent channel cannot pass.

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
)

const nudgeSession = "nudge-session"

var nudgeFixtures = []struct {
	signal typedSignal
	line   string
}{
	{
		typedSignal{"completion-claim", "plan-demo phase 5", "completion phrase during an in-progress plan phase", "run: edikt verify plan-demo --phase 5 before declaring done"},
		"edikt noticed completion-claim for plan-demo phase 5: check this phase's acceptance criteria against the work before you say it is done [2c8dbdf19e1b1ad5]",
	},
	{
		typedSignal{"doc-gap", "POST /api/v2/webhooks", "new HTTP route referenced", "consider /edikt:docs:review to check documentation"},
		"edikt noticed doc-gap for POST /api/v2/webhooks: update the documentation this change left stale before you finish [0d3b38557f152e6e]",
	},
}

func nudgePrompt() Result {
	return userPromptSubmit(&Invocation{Stderr: io.Discard, Payload: adapter.Payload{SessionID: nudgeSession}})
}

func requireNudge(t *testing.T, want string) {
	t.Helper()
	if got := nudgePrompt().Response.Context; got != want {
		t.Fatalf("prompt context = %q; want %q", got, want)
	}
}

func TestStopNudge_FreshReachesModelOnce(t *testing.T) {
	for _, fixture := range nudgeFixtures {
		t.Run(fixture.signal.kind, func(t *testing.T) {
			root, _ := stopHookSandbox(t)
			first := stopHookRender(root, nudgeSession, []typedSignal{fixture.signal})
			if first.Response.Context != "" || first.Response.Message == "" {
				t.Fatalf("Stop should keep its user message: %+v", first.Response)
			}
			requireNudge(t, fixture.line)
			requireNudge(t, "")
			second := stopHookRender(root, nudgeSession, []typedSignal{fixture.signal})
			if !strings.Contains(second.Response.Message, "known item held") {
				t.Fatalf("second Stop lost known item: %q", second.Response.Message)
			}
			requireNudge(t, "")
		})
	}
}

func TestStopNudge_HeldNeverReachesModel(t *testing.T) {
	root, _ := stopHookSandbox(t)
	writeTestFile(t, filepath.Join(root, ".edikt", "state", "hook-acks.json"),
		`{"2c8dbdf19e1b1ad5":{"until":"2999-01-01","why":"reviewing"},"0d3b38557f152e6e":{"until":"2999-01-01","why":"reviewing"}}`)
	for stop := 0; stop < 2; stop++ {
		got := stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal, nudgeFixtures[1].signal})
		if !strings.Contains(got.Response.Message, "2 items held") {
			t.Fatalf("held items disappeared: %q", got.Response.Message)
		}
		requireNudge(t, "")
	}
	// In a project without holds or known fingerprints, the same signal
	// must reach the model; the negative case cannot pass by silencing all.
	root, _ = stopHookSandbox(t)
	stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal})
	requireNudge(t, nudgeFixtures[0].line)
}

func TestStopNudge_UserOnlyKindsNeverReachModel(t *testing.T) {
	root, _ := stopHookSandbox(t)
	items := []typedSignal{nudgeFixtures[0].signal}
	for _, kind := range []string{"adr-candidate", "security-audit", "sidecar-stale", "sidecar-stale-unchecked"} {
		items = append(items, typedSignal{kind, "example", "evidence", "user remedy"})
	}
	for stop := 0; stop < 2; stop++ {
		got := stopHookRender(root, nudgeSession, items)
		if got.Response.Message == "" {
			t.Fatal("lost user signal lines")
		}
		want := ""
		if stop == 0 {
			want = nudgeFixtures[0].line
		}
		requireNudge(t, want)
	}
}

func TestStopNudge_UserLineUnchanged(t *testing.T) {
	root, _ := stopHookSandbox(t)
	// Literal decoded from the committed doc-gap-route/stdout.raw at entry,
	// never regenerated through the renderer under test.
	const want = "📄 doc-gap: POST /api/v2/webhooks — new HTTP route referenced. consider /edikt:docs:review to check documentation [0d3b38557f152e6e]"
	if got := stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[1].signal}).Response.Message; got != want {
		t.Fatalf("user message = %q; want entry recording %q", got, want)
	}
	requireNudge(t, nudgeFixtures[1].line)
}

func TestStopNudge_NoEvidenceInModelText(t *testing.T) {
	root, _ := stopHookSandbox(t)
	signal := nudgeFixtures[0].signal
	signal.evidence = "'; rm /tmp/sentinel; ' $(touch injected) `id`"
	stopHookRender(root, nudgeSession, []typedSignal{signal})
	got := nudgePrompt().Response.Context
	if !strings.HasPrefix(got, "edikt noticed completion-claim for plan-demo phase 5: check this phase's acceptance criteria") {
		t.Fatalf("fresh signal did not reach model: %q", got)
	}
	for _, unsafe := range []string{signal.evidence, "sentinel", "$(", "`", "edikt verify", "run:"} {
		if strings.Contains(got, unsafe) {
			t.Errorf("unsafe text %q in model line %q", unsafe, got)
		}
	}
}

func TestStopNudge_InvalidSubjectDropped(t *testing.T) {
	for _, subject := range []string{"bad\nsubject", "bad\x00subject", "", strings.Repeat("a", 81), "$(id)", "é"} {
		t.Run(subject, func(t *testing.T) {
			root, _ := stopHookSandbox(t)
			signal := nudgeFixtures[0].signal
			signal.subject = subject
			if got := stopHookRender(root, nudgeSession, []typedSignal{signal}); got.Response.Message == "" {
				t.Fatal("invalid subject changed the user message")
			}
			requireNudge(t, "")
			stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal})
			requireNudge(t, nudgeFixtures[0].line)
		})
	}
}

func TestStopNudge_AskTextFixed(t *testing.T) {
	for _, fixture := range nudgeFixtures {
		t.Run(fixture.signal.kind, func(t *testing.T) {
			root, _ := stopHookSandbox(t)
			signal := fixture.signal
			signal.ask = "run: edikt verify `bad command`"
			stopHookRender(root, nudgeSession, []typedSignal{signal})
			requireNudge(t, fixture.line)
		})
	}
}

func TestUserPromptSubmit_StopNudgesBeforeEarlyExits(t *testing.T) {
	for _, exit := range []string{"no-config", "plan-injection-off", "no-plan-dir", "no-plan", "unreadable-plan", "no-phase"} {
		t.Run(exit, func(t *testing.T) {
			root, _ := stopHookSandbox(t)
			config := filepath.Join(root, ".edikt", "config.yaml")
			plan := filepath.Join(root, "docs", "plans", "demo.md")
			switch exit {
			case "no-config":
				if err := os.Remove(config); err != nil {
					t.Fatal(err)
				}
			case "plan-injection-off":
				writeTestFile(t, config, "plan-injection: false\n")
			case "no-plan", "unreadable-plan", "no-phase":
				if err := os.MkdirAll(filepath.Dir(plan), 0o755); err != nil {
					t.Fatal(err)
				}
				if exit == "no-phase" {
					writeTestFile(t, plan, "# Plan: Done\n| 1 | Build | done |\n")
				}
				if exit == "unreadable-plan" {
					if err := os.Symlink("missing", plan); err != nil {
						t.Fatal(err)
					}
				}
			}
			stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal})
			requireNudge(t, nudgeFixtures[0].line)
			requireNudge(t, "")
		})
	}
}

func TestUserPromptSubmit_StopNudgesAppendToPlan(t *testing.T) {
	root, _ := stopHookSandbox(t)
	writeTestFile(t, filepath.Join(root, "docs", "plans", "demo.md"), "# Plan: Demo\n| 5 | Build | in progress |\n")
	const plan = "Active plan: Plan: Demo. Current phase: 5 — Build. Read docs/plans/demo.md for full context if needed."
	stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal})
	stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[1].signal})
	requireNudge(t, plan+"\n"+nudgeFixtures[0].line+"\n"+nudgeFixtures[1].line)
	requireNudge(t, plan)
}

func TestUserPromptSubmit_StopNudgesMissingPythonRetainsFile(t *testing.T) {
	root, _ := stopHookSandbox(t)
	stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal})
	path := filepath.Join(root, ".edikt", "state", "stop-nudges", nudgeSession+".json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	got := nudgePrompt()
	if got.Response.Text == "" || got.Response.Context != "" {
		t.Fatalf("python3 banner = %+v", got.Response)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(body) {
		t.Fatalf("pending nudge consumed: %q, %v", after, err)
	}
	t.Setenv("PATH", originalPath)
	requireNudge(t, nudgeFixtures[0].line)
	requireNudge(t, "")
}

func TestUserPromptSubmit_StopNudgesMalformedOrUnreadableDeleted(t *testing.T) {
	for _, body := range []string{"{", `{"lines":42}`, `null`, `[null]`, `["arbitrary command"]`, "directory"} {
		t.Run(body, func(t *testing.T) {
			root, _ := stopHookSandbox(t)
			path := filepath.Join(root, ".edikt", "state", "stop-nudges", nudgeSession+".json")
			if body == "directory" {
				if err := os.MkdirAll(path, 0o700); err != nil {
					t.Fatal(err)
				}
			} else {
				writeTestFile(t, path, body)
			}
			requireNudge(t, "")
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("bad file not deleted: %v", err)
			}
			stopHookRender(root, nudgeSession, []typedSignal{nudgeFixtures[0].signal})
			requireNudge(t, nudgeFixtures[0].line)
		})
	}
}

func TestUserPromptSubmit_StopNudgesInvalidSessionDoesNotRead(t *testing.T) {
	root, _ := stopHookSandbox(t)
	path := filepath.Join(root, ".edikt", "state", "x.json")
	body, err := json.Marshal([]string{nudgeFixtures[0].line})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(body))
	got := userPromptSubmit(&Invocation{Stderr: io.Discard, Payload: adapter.Payload{SessionID: "../x"}})
	if got.Response.Context != "" {
		t.Fatalf("invalid session delivered context: %q", got.Response.Context)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(body) {
		t.Fatalf("invalid session touched file: %q, %v", after, err)
	}
}

func assertNoNudgeFiles(t *testing.T, root string) {
	t.Helper()
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			t.Errorf("invalid session wrote %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStopNudge_InvalidSessionIDWritesNoFile(t *testing.T) {
	root := t.TempDir()
	if err := stopHookQueueNudges(root, "../x", []string{nudgeFixtures[0].line}); err != nil {
		t.Fatal(err)
	}
	assertNoNudgeFiles(t, root)
	// A valid session must actually write a queue: refusing every session is
	// not evidence that traversal was prevented.
	if err := stopHookQueueNudges(root, nudgeSession, []string{nudgeFixtures[0].line}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".edikt", "state", "stop-nudges", nudgeSession+".json")); err != nil {
		t.Fatal(err)
	}
}
