package hook

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
)

// Exercise the real step protocol with parsed Stop payloads. Compare all
// artifacts, including the dispatch prompts and pending reply in state.json:
// suppressing an internal renderer would otherwise silently change the gate.
func TestPhaseEndUnattendedPreservesRecordsAndDispatch(t *testing.T) {
	for _, scenario := range []struct {
		name, verdict, wantMessage, wantVerdict, wantStatus string
		dryRun, missingTemplate, rebuild                    bool
		wantDispatches                                      int
	}{
		{name: "completed", verdict: `{"verdict":"PASS","criteria":[{"id":"AC-1.1","status":"met","evidence_type":"test_run","evidence":"ran fixture"}]}`, wantMessage: "evaluation: PASS", wantVerdict: "PASS", wantStatus: "pass", wantDispatches: 2},
		{name: "template-missing", missingTemplate: true, wantMessage: "evaluator template missing"},
		{name: "dry-run", dryRun: true, wantMessage: "completion detected (dry-run)"},
		{name: "failed", verdict: `{"verdict":"FAIL","criteria":[{"id":"AC-1.1","status":"unmet","evidence_type":"test_run","evidence":"fixture failed"}]}`, wantMessage: "evaluation: FAIL", wantVerdict: "FAIL", wantStatus: "fail", wantDispatches: 1},
		{name: "blocked", verdict: `{"verdict":"BLOCKED","criteria":[{"id":"AC-1.1","status":"blocked","evidence":"fixture unavailable"}]}`, wantMessage: "evaluation: BLOCKED", wantVerdict: "BLOCKED", wantStatus: "blocked", wantDispatches: 1},
		{name: "missing-verdict", verdict: "no verdict", wantMessage: "treated as BLOCKED", wantVerdict: "BLOCKED", wantDispatches: 1},
		{name: "evidence-gate", verdict: `{"verdict":"PASS","criteria":[{"id":"AC-1.1","status":"met","evidence_type":"manual","evidence":"looked"}]}`, wantMessage: "forced to BLOCKED", wantVerdict: "BLOCKED", wantStatus: "pass", wantDispatches: 1},
		{name: "rebuild-failed", rebuild: true, verdict: `{"verdict":"PASS","criteria":[{"id":"AC-1.1","status":"met","evidence_type":"test_run"}]}`, wantMessage: "could not run", wantVerdict: "BLOCKED", wantStatus: "pass", wantDispatches: 2},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root, home := phaseEndSandbox(t)
			phaseEndPlan(t, root, "PLAN-quiet.md", "| 1 | in-progress |")
			if !scenario.missingTemplate {
				writeTestFile(t, filepath.Join(root, "templates", "agents", "evaluator-headless.md"), "# Fixture evaluator\n")
			}
			if !scenario.rebuild {
				writeTestFile(t, filepath.Join(root, "docs", "plans", "PLAN-quiet-criteria.yaml"),
					"phases:\n  - id: '1'\n    criteria:\n      - id: AC-1.1\n        verify: 'bash fixture.sh'\n")
			}
			if scenario.dryRun {
				t.Setenv("EDIKT_EVALUATOR_DRY_RUN", "1")
			}
			var baseline Result
			var baselineArtifacts map[string]string
			for _, value := range []string{"unset", "0", "1", "true"} {
				t.Run(value, func(t *testing.T) {
					setUnattendedTestEnv(t, value)
					// Reuse the exact fixture paths so only clock fields need
					// normalization; remove outputs left by the preceding run.
					for _, path := range []string{
						filepath.Join(root, ".edikt", "state"),
						filepath.Join(root, "docs", "plans", "verdicts"),
						filepath.Join(home, ".edikt"),
					} {
						if err := os.RemoveAll(path); err != nil {
							t.Fatal(err)
						}
					}
					inv := phaseEndInvocation("")
					inv.Payload = phaseEndParse(t, `{"stop_hook_active":false,"last_assistant_message":"Implementation is complete. PHASE 1 DONE","session_id":"test-session-001"}`)
					inv.Step.DispatchAvailable = true
					res := phaseEndDetector(inv)
					dispatches := 0
					for res.ExitCode == phaseEndDispatchExit {
						dispatches++
						if dispatches > 3 {
							t.Fatal("step protocol did not terminate")
						}
						prompt := readDispatchFile(t, res, "prompt")
						path := strings.TrimSpace(res.Response.Text)
						inv.Step.StatePath = path
						inv.Step.DispatchOut = filepath.Join(filepath.Dir(path), "dispatch-out")
						inv.Step.DispatchExit = 0
						out := scenario.verdict
						switch {
						case strings.HasPrefix(prompt, "/edikt:sdlc:plan --sidecar-only"):
							inv.Step.Step = 2
							inv.Step.DispatchExit = 1
							out = "fixture rebuild failed"
						case strings.HasPrefix(prompt, "Evaluate Phase 1"):
							inv.Step.Step = 3
						case strings.HasPrefix(prompt, "/edikt:sdlc:post-flight"):
							inv.Step.Step = 4
							out = `{"l2_status":"PASS","l3_status":"PASS","synthesis_status":"completed","report_md":"docs/report.md"}`
						default:
							t.Fatalf("unexpected dispatch prompt: %q", prompt)
						}
						writeTestFile(t, inv.Step.DispatchOut, out)
						res = phaseEndDetector(inv)
					}
					if dispatches != scenario.wantDispatches || res.ExitCode != 0 {
						t.Fatalf("dispatches=%d (want %d), result=%+v", dispatches, scenario.wantDispatches, res)
					}
					if value == "1" {
						if res.Response != (adapter.Response{Text: adapter.ContinueTrueReply}) {
							t.Fatalf("unattended reply carries text: %+v", res.Response)
						}
					} else if !strings.Contains(res.Response.Text, scenario.wantMessage) {
						t.Fatalf("attended control lost %q: %+v", scenario.wantMessage, res)
					}

					artifacts := phaseEndUnattendedArtifacts(t, root, home)
					if !strings.Contains(artifacts["events.jsonl"], "phase_completion_detected") {
						t.Fatal("detection was not recorded")
					}
					verdictPath := "docs/plans/verdicts/PLAN-quiet/phase-1.json"
					if scenario.wantVerdict != "" {
						var verdict struct{ Verdict string }
						if err := json.Unmarshal([]byte(artifacts[verdictPath]), &verdict); err != nil || verdict.Verdict != scenario.wantVerdict {
							t.Fatalf("durable verdict=%q, error=%v; want %s", artifacts[verdictPath], err, scenario.wantVerdict)
						}
						if !strings.Contains(artifacts["events.jsonl"], "phase_evaluation") {
							t.Fatal("evaluation was not recorded")
						}
					} else if _, exists := artifacts[verdictPath]; exists {
						t.Fatal("unevaluated phase acquired a verdict")
					}
					if scenario.wantStatus != "" {
						var state phaseEndEvalState
						if err := json.Unmarshal([]byte(artifacts[".edikt/state/plan-eval/PLAN-quiet-eval.json"]), &state); err != nil {
							t.Fatal(err)
						}
						if len(state.Phases) != 1 || state.Phases[0].Status != scenario.wantStatus {
							t.Fatalf("unexpected evaluation state: %+v", state)
						}
						crit := state.Phases[0].Criteria[0]
						if scenario.wantStatus == "fail" && (crit.FailCount != 1 || crit.FailReason == nil || *crit.FailReason != "fixture failed") {
							t.Fatalf("failure history lost: %+v", crit)
						}
						if scenario.wantStatus == "blocked" && (crit.BlockReason == nil || *crit.BlockReason != "fixture unavailable") {
							t.Fatalf("block reason lost: %+v", crit)
						}
					}
					if value == "unset" {
						baseline, baselineArtifacts = res, artifacts
					} else {
						if !maps.Equal(artifacts, baselineArtifacts) {
							t.Fatalf("switch changed artifacts:\n got: %v\nwant: %v", artifacts, baselineArtifacts)
						}
						if value != "1" && res != baseline {
							t.Fatalf("non-1 value changed attended bytes: %+v; want %+v", res, baseline)
						}
					}
				})
			}
		})
	}
}

// Read every fixture artifact, treating JSON as structured data. Run-directory
// names and wall-clock fields are the only nondeterministic parts.
func phaseEndUnattendedArtifacts(t *testing.T, root, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, base := range []string{root, home} {
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			key, err := filepath.Rel(base, path)
			if err != nil {
				return err
			}
			if base == home {
				key = strings.TrimPrefix(key, ".edikt/")
			}
			parts := strings.Split(key, string(filepath.Separator))
			for i, part := range parts {
				if strings.HasPrefix(part, "run-") {
					parts[i] = "run"
				}
			}
			key = strings.Join(parts, "/")
			if strings.HasSuffix(path, ".json") || strings.HasSuffix(path, ".jsonl") {
				var lines []string
				dec := json.NewDecoder(strings.NewReader(string(body)))
				for dec.More() {
					var value any
					if err := dec.Decode(&value); err != nil {
						return err
					}
					phaseEndRemoveClockFields(value)
					encoded, err := json.Marshal(value)
					if err != nil {
						return err
					}
					lines = append(lines, string(encoded))
				}
				body = []byte(strings.Join(lines, "\n"))
			}
			out[key] = string(body)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func phaseEndRemoveClockFields(value any) {
	switch value := value.(type) {
	case map[string]any:
		for _, key := range []string{"ts", "eval_ts", "evaluated_at", "last_evaluated", "post_flight_t0", "elapsed_ms"} {
			delete(value, key)
		}
		for _, child := range value {
			phaseEndRemoveClockFields(child)
		}
	case []any:
		for _, child := range value {
			phaseEndRemoveClockFields(child)
		}
	}
}

func TestPhaseEndUnattendedPreflightAndUnsafeStem(t *testing.T) {
	for _, missingPython := range []bool{false, true} {
		for _, value := range []string{"unset", "0", "1", "true"} {
			t.Run(value+"/python-absent="+map[bool]string{false: "false", true: "true"}[missingPython], func(t *testing.T) {
				root, _ := phaseEndSandbox(t)
				setUnattendedTestEnv(t, value)
				phaseEndPlan(t, root, "PLAN-unsafe name.md", "| 1 | in-progress |")
				want := "has an unsafe shape"
				if missingPython {
					t.Setenv("PATH", t.TempDir())
					want = "python3 is missing"
				}
				res := phaseEndDetector(phaseEndInvocation("Phase 1 is complete."))
				if value == "1" {
					if res != phaseEndContinue() {
						t.Fatalf("unattended reply carries text: %+v", res)
					}
				} else if res.ExitCode != 0 || !strings.Contains(phaseEndDecodeMessage(t, res.Response.Text), want) {
					t.Fatalf("attended control lost %q: %+v", want, res)
				}
			})
		}
	}
}
