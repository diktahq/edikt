package hook

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
)

func setUnattendedTestEnv(t *testing.T, value string) {
	t.Helper()
	t.Setenv("EDIKT_UNATTENDED", value)
	if value == "unset" {
		if err := os.Unsetenv("EDIKT_UNATTENDED"); err != nil {
			t.Fatal(err)
		}
	}
}

func readUnattendedLedger(t *testing.T, root string) []stopHookLedgerRecord {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, ".edikt", "state", "hook-ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var records []stopHookLedgerRecord
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		var rec stopHookLedgerRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.TS == "" || rec.Fingerprint == "" || rec.Kind == "" {
			t.Fatalf("incomplete ledger record: %+v", rec)
		}
		rec.TS = "" // wall-clock time is the only difference between runs
		records = append(records, rec)
	}
	return records
}

func TestStopHookUnattendedPreservesRecords(t *testing.T) {
	var baselineLedger []stopHookLedgerRecord
	var baselineLog []string
	var baselineResults []Result
	var baselinePrompts []string
	for _, value := range []string{"unset", "0", "1", "true"} {
		t.Run(value, func(t *testing.T) {
			root, home := stopHookSandbox(t)
			setUnattendedTestEnv(t, value)
			writeTestFile(t, filepath.Join(root, ".edikt", "config.yaml"),
				"plan-injection: false\nsignals:\n  adr_candidate: eager\npaths:\n  plans: docs/plans\n")
			writeTestFile(t, filepath.Join(root, "docs", "plans", "PLAN-demo.md"),
				"# Demo\n| 1 | in-progress |\n")
			// A real subject with no compiled baseline must remain recorded as
			// unmeasured, even though its warning is silenced.
			writeTestFile(t, filepath.Join(root, "docs", "INV-demo.edikt.yaml"), "id: INV-demo\n")
			inv := newStopHookInvocation(stopHookDecisionMessage + " Added POST /api/widgets with JWT and OAuth. All tests pass.")
			inv.Payload.SessionID = nudgeSession
			var results []Result
			var prompts []string
			for firing := 0; firing < 3; firing++ {
				// fresh, known/held, explicitly acknowledged
				if firing == 2 {
					acks := map[string]stopHookAck{}
					for _, rec := range readUnattendedLedger(t, root) {
						acks[rec.Fingerprint] = stopHookAck{Until: "2999-01-01", Why: "reviewing"}
					}
					body, err := json.Marshal(acks)
					if err != nil {
						t.Fatal(err)
					}
					writeTestFile(t, filepath.Join(root, ".edikt", "state", "hook-acks.json"), string(body))
				}
				result := stopHook(inv)
				prompt := nudgePrompt().Response.Context
				if value == "1" {
					if result.ExitCode != 0 || result.Response != (adapter.Response{Text: adapter.ContinueTrueReply}) || prompt != "" {
						t.Fatalf("firing %d surfaced or blocked: %+v, prompt=%q", firing, result, prompt)
					}
				} else if result.Response.Message == "" || result.ExitCode != 0 {
					t.Fatalf("firing %d lost the attended message: %+v", firing, result)
				}
				results = append(results, result)
				prompts = append(prompts, prompt)
			}
			ledger := readUnattendedLedger(t, root)
			// Five fresh records, one repeated unchecked record, five ack holds.
			if len(ledger) != 11 || ledger[0].Event != "surfaced" || ledger[10].Event != "held" {
				t.Fatalf("lost fresh/held records: %+v", ledger)
			}
			unchecked := false
			for _, rec := range ledger {
				if rec.Kind == "sidecar-stale-unchecked" && strings.Contains(rec.Evidence, "not checked") {
					unchecked = true
				}
			}
			if !unchecked {
				t.Fatal("unmeasured sidecar result disappeared from the ledger")
			}
			body, err := os.ReadFile(filepath.Join(home, ".edikt", "session-signals.log"))
			if err != nil {
				t.Fatal(err)
			}
			var log []string
			for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
				_, signal, ok := strings.Cut(line, " ")
				if !ok {
					t.Fatalf("invalid session record: %q", line)
				}
				log = append(log, signal)
			}
			if len(log) != 15 {
				t.Fatalf("session log has %d records, want 15", len(log))
			}
			if value == "unset" {
				baselineLedger, baselineLog, baselineResults, baselinePrompts = ledger, log, results, prompts
				if !strings.Contains(prompts[0], "edikt noticed doc-gap") || !strings.Contains(prompts[0], "completion-claim") || prompts[1] != "" || prompts[2] != "" {
					t.Fatalf("attended nudge control failed: %q", prompts)
				}
			} else {
				if !slices.Equal(ledger, baselineLedger) || !slices.Equal(log, baselineLog) {
					t.Fatalf("switch changed recorded content: ledger=%+v log=%q", ledger, log)
				}
				if value != "1" && (!slices.Equal(results, baselineResults) || !slices.Equal(prompts, baselinePrompts)) {
					t.Fatal("non-1 value changed attended output")
				}
			}
		})
	}
}

func TestStopNudgeUnattendedQueue(t *testing.T) {
	for _, value := range []string{"unset", "0", "1", "true"} {
		t.Run(value, func(t *testing.T) {
			root, _ := stopHookSandbox(t)
			setUnattendedTestEnv(t, value)
			if err := stopHookQueueNudges(root, nudgeSession, []string{nudgeFixtures[0].line}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, ".edikt", "state", "stop-nudges", nudgeSession+".json")
			if value == "1" {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("unattended Stop queued a suggestion: %v", err)
				}
				// Simulate a queue left before the environment changed to 1.
				body, err := json.Marshal([]string{nudgeFixtures[0].line})
				if err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, path, string(body))
				requireNudge(t, "")
			} else {
				requireNudge(t, nudgeFixtures[0].line)
			}
		})
	}
}

func TestSessionStartUnattended(t *testing.T) {
	for _, value := range []string{"unset", "0", "1", "true"} {
		for _, python := range []bool{true, false} {
			t.Run(value+"/python="+map[bool]string{true: "present", false: "absent"}[python], func(t *testing.T) {
				root, home := stopHookSandbox(t)
				setUnattendedTestEnv(t, value)
				if !python {
					t.Setenv("PATH", t.TempDir())
				}
				log := filepath.Join(home, ".edikt", "session-signals.log")
				writeTestFile(t, log, "previous session\n")
				result := sessionStart(&Invocation{Stderr: io.Discard})
				want := emitText(sessionStartMsgDetected)
				if !python {
					want = Result{Response: adapter.Response{Text: adapter.NoPython3HookSpecificBanner("SessionStart", sessionStartNoPython3Message)}}
				}
				if value == "1" {
					want = emitText("edikt is in unattended mode; suggestions go to the ledger.")
				}
				if result != want {
					t.Fatalf("SessionStart = %+v, want %+v", result, want)
				}
				if python {
					body, err := os.ReadFile(log + ".prev")
					if err != nil || string(body) != "previous session\n" {
						t.Fatalf("session rotation changed: %q, %v", body, err)
					}
				}
				if err := os.Remove(filepath.Join(root, ".edikt", "config.yaml")); err != nil {
					t.Fatal(err)
				}
				if got := sessionStart(&Invocation{Stderr: io.Discard}); !got.Response.IsZero() {
					t.Fatalf("non-project SessionStart emitted: %+v", got)
				}
			})
		}
	}
}

func TestStopHookUnattendedMissingPython(t *testing.T) {
	stopHookSandbox(t)
	setUnattendedTestEnv(t, "1")
	t.Setenv("PATH", t.TempDir())
	got := stopHook(newStopHookInvocation("Added POST /api/widgets"))
	if got.Response != (adapter.Response{Text: adapter.ContinueTrueReply}) || got.ExitCode != 0 {
		t.Fatalf("unattended preflight surfaced or blocked: %+v", got)
	}
}
