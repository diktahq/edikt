package cmd

import (
	"encoding/json"
	"github.com/diktahq/edikt/tools/edikt/internal/review"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewLoopModes(t *testing.T) {
	for _, tc := range []struct {
		mode, loop string
		loopCode   int
	}{
		{"off", "standard", 10}, {"standard", "off", 0}, {"off", "", 0}, {"standard", "", 10},
	} {
		t.Run(tc.mode+"-"+tc.loop, func(t *testing.T) {
			cfg := "review:\n  mode: " + tc.mode + "\n"
			if tc.loop != "" {
				cfg += "  loop: " + tc.loop + "\n"
			}
			r := reviewFixture(t, cfg, "Code MUST be safe.")
			// Neither working-tree nor HEAD edits govern the reviewed branch.
			edit := "standard"
			if tc.loopCode == 10 {
				edit = "off"
			}
			reviewPut(t, r, ".edikt/config.yaml", "review:\n  mode: "+edit+"\n  loop: "+edit+"\n")
			reviewGit(t, r, "add", "-A")
			tree := reviewGit(t, r, "write-tree")
			oid := reviewGit(t, r, "commit-tree", tree, "-p", "HEAD", "-m", "agent edit")
			reviewGit(t, r, "update-ref", "HEAD", oid)
			reviewPut(t, r, "code.go", "another change\n")
			for _, trigger := range []string{"on-request", "phase-end", "pre-pr", "coordinator-step"} {
				reviewPut(t, r, "code.go", trigger+" change\n")
				code, out := reviewCall(t, "prepare", "--trigger", trigger)
				want := 10
				if tc.mode == "off" {
					want = 0
				}
				if code != want {
					t.Fatal(trigger, code, out)
				}
				if code == 10 {
					s := reviewIssued(t, r)
					reviewReply(t, r, s, "clean")
					if c, o := reviewCall(t, "record"); c != 0 || !strings.Contains(o, "clean") {
						t.Fatal(c, o)
					}
				}
			}
			code, out := reviewCall(t, "prepare", "--worktree", r, "--lane", "loop-a")
			if code != tc.loopCode {
				t.Fatal(code, out)
			}
			if code == 0 {
				if !strings.Contains(out, "loop review off") || strings.Contains(out, "clean") {
					t.Fatal(out)
				}
				data, err := os.ReadFile(filepath.Join(r, ".edikt/state/review/lanes/loop-a.json"))
				if err != nil {
					t.Fatal(err)
				}
				var laneRecord struct {
					Lane   string        `json:"lane"`
					Result review.Result `json:"lane_result"`
				}
				if err := json.Unmarshal(data, &laneRecord); err != nil {
					t.Fatal(err)
				}
				if laneRecord.Lane != "loop-a" || laneRecord.Result.Outcome != "off" || laneRecord.Result.Code != 0 || !strings.Contains(laneRecord.Result.Text, "loop review off") {
					t.Fatal(laneRecord)
				}
				if c, o := reviewCall(t, "record", "--lane", "loop-a"); c != 21 || strings.Contains(o, "clean") {
					t.Fatal(c, o)
				}
			} else {
				// Complete a stub verdict through record for the loop lane.
				data, err := os.ReadFile(filepath.Join(r, ".edikt/state/review/run/loop-a/run.json"))
				if err != nil {
					t.Fatal(err)
				}
				var session review.Session
				if err := json.Unmarshal(data, &session); err != nil {
					t.Fatal(err)
				}
				verdict := review.Verdict{RunID: session.RunID, Status: "clean", PartsRead: []string{session.Input.PromptNonce}, RecordsOpenedFromIndex: []string{}, Findings: []review.Finding{}, Resolutions: []review.Resolution{}, Summary: "done"}
				data, err = json.Marshal(verdict)
				if err != nil {
					t.Fatal(err)
				}
				reviewPut(t, r, ".edikt/state/review/run/loop-a/verdict.json", string(data))
				if c, o := reviewCall(t, "record", "--lane", "loop-a"); c != 0 || !strings.Contains(o, "clean") {
					t.Fatal(c, o)
				}
			}
		})
	}
}

func TestReviewLoopOwnerAndInvalid(t *testing.T) {
	r := reviewFixture(t, "review:\n  mode: off\n  loop: off\n", "Code MUST be safe.")
	old := ownerTerminal
	t.Cleanup(func() { ownerTerminal = old })
	ownerTerminal = func() bool { return false }
	if c, o := reviewCall(t, "set-mode", "standard", "--scope", "loop"); c != 21 || !strings.Contains(o, "terminal") {
		t.Fatal(c, o)
	}
	if _, err := os.Stat(filepath.Join(r, ".edikt/state/review/mode-loop")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	ownerTerminal = func() bool { return true }
	if c, o := reviewCall(t, "set-mode", "standard", "--scope", "loop"); c != 0 {
		t.Fatal(c, o)
	}
	if c, o := reviewCall(t, "prepare"); c != 0 || !strings.Contains(o, "off") {
		t.Fatal(c, o)
	}
	if c, o := reviewCall(t, "prepare", "--worktree", r, "--lane", "owner"); c != 10 {
		t.Fatal(c, o)
	}
	if c, o := reviewCall(t, "config"); c != 0 || !strings.Contains(o, "review.loop: standard (owner state)") || !strings.Contains(o, "review.mode: off (base config)") {
		t.Fatal(c, o)
	}
	if c, o := reviewCall(t, "set-mode", "off", "--scope", "bad"); c != 21 {
		t.Fatal(c, o)
	}
}

func TestReviewLoopInvalidBase(t *testing.T) {
	for _, value := range []string{"bogus", "null", "[]", "0", "''"} {
		t.Run(value, func(t *testing.T) {
			r := reviewFixture(t, "review:\n  mode: off\n  loop: "+value+"\n", "Code MUST be safe.")
			if c, o := reviewCall(t, "prepare", "--worktree", r, "--lane", "bad"); c != 21 || !strings.Contains(o, "loop") {
				t.Fatal(c, o)
			}
		})
	}
}

func TestReviewLoopSourcesAndCI(t *testing.T) {
	r := reviewFixture(t, "", "Code MUST be safe.")
	if c, o := reviewCall(t, "config"); c != 0 || !strings.Contains(o, "review.mode: standard (default)") || !strings.Contains(o, "review.loop: standard (review.mode (default))") {
		t.Fatal(c, o)
	}
	reviewPut(t, r, ".edikt/state/review/mode", "off\n")
	if c, o := reviewCall(t, "config"); c != 0 || !strings.Contains(o, "review.loop: off (review.mode (owner state))") {
		t.Fatal(c, o)
	}
	reviewPut(t, r, ".edikt/state/review/mode-loop", "standard\n")
	if c, o := reviewCall(t, "config"); c != 0 || !strings.Contains(o, "review.loop: standard (owner state)") {
		t.Fatal(c, o)
	}
	t.Setenv("CI", "true")
	t.Setenv("EDIKT_REVIEW_AGENT_PATH", filepath.Join(r, ".claude/agents/edikt-reviewer.md"))
	if c, o := reviewCall(t, "config"); c != 0 || !strings.Contains(o, "review.mode: standard (default)") || !strings.Contains(o, "review.loop: standard (review.mode (default))") {
		t.Fatal(c, o)
	}
}
