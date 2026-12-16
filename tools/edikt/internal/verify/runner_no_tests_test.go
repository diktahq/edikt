package verify

import (
	"strings"
	"testing"
)

// Regression: RunOne's exit-zero branch recorded passed even when Go reported
// that no test executed. Before the fix:
// runner_no_tests_test.go:19: status="passed" exit=0, want unmeasured: no tests ran and exit 0
// runner_no_tests_test.go:29: status="passed", want unmeasured: no tests ran

func TestRunOne_NoTestsToRunIsUnmeasured(t *testing.T) {
	for _, command := range []string{
		"printf '%s\\n' 'testing: warning: no tests to run'",
		"printf '%s\\n' 'testing: warning: no tests to run' >&2",
		"printf 'ok\\tfixture.empty\\t0.001s [no tests to run]\\n'",
	} {
		r := RunOne("empty", "no test executed", command, RunOptions{})
		if r.Status != "unmeasured: no tests ran" || r.ExitCode != 0 {
			t.Errorf("status=%q exit=%d, want unmeasured: no tests ran and exit 0", r.Status, r.ExitCode)
		}
		if !IsUnmeasured(r.Status) {
			t.Error("empty test selection must be recognised as unmeasured")
		}
		report := NewReport("empty", "1", "", []Result{r})
		if report.Summary.Unmeasured != 1 || !report.AnyUnmeasured() || report.AnyFailures() {
			t.Error("empty test selection must gate as unmeasured without counting as failed")
		}
	}
}

func TestRunOne_MarkerBeyondExcerpt(t *testing.T) {
	for _, stream := range []string{"", " >&2"} {
		command := "{ printf '%s\\n' '" + strings.Repeat("x", 5120) + "'; printf '%s\\n' 'testing: warning: no tests to run'; }" + stream
		r := RunOne("long", "marker after 5 KiB", command, RunOptions{})
		if r.Status != "unmeasured: no tests ran" {
			t.Errorf("status=%q, want unmeasured: no tests ran", r.Status)
		}
		excerpt := r.StdoutExcerpt
		if stream != "" {
			excerpt = r.StderrExcerpt
		}
		if len(excerpt) != ExcerptCap || strings.Contains(excerpt, "testing: warning:") {
			t.Error("expected capped excerpt without the later marker")
		}
	}
}

func TestRunOne_RealPassStaysPassed(t *testing.T) {
	for _, command := range []string{
		"printf '%s\\n' '=== RUN   TestReal' '--- PASS: TestReal (0.00s)' 'PASS'",
		"printf 'ok\\tfixture.real\\t0.001s\\n'",
		"printf '%s\\n' 'file.go:10: testing: warning: no tests to run'",
		"printf '%s\\n' 'grep found [no tests to run]'",
		"printf '%s\\n' 'testing: warning: no tests to run in this document'",
		"printf '%s\\n' '?   fixture.empty [no test files]'",
	} {
		r := RunOne("real", "passing command", command, RunOptions{})
		if r.Status != StatusPassed {
			t.Errorf("status=%q, want passed", r.Status)
		}
	}
}

func TestRunOne_OnePackageRanOneDidNot(t *testing.T) {
	for name, output := range map[string]string{
		"verbose":    "=== RUN   TestReal\n--- PASS: TestReal (0.00s)\nPASS\ntesting: warning: no tests to run\nok\tfixture.empty\t0.001s [no tests to run]\n",
		"nonverbose": "ok\tfixture.real\t0.001s\nok\tfixture.empty\t0.001s [no tests to run]\n",
		"run-only":   "=== RUN   TestReal\ntesting: warning: no tests to run\n",
		"pass-only":  "--- PASS: TestReal (0.00s)\ntesting: warning: no tests to run\n",
	} {
		t.Run(name, func(t *testing.T) {
			r := RunOne("mixed", "one package ran tests", "printf '%s' '"+output+"'", RunOptions{})
			if r.Status != StatusPassed {
				t.Errorf("status=%q, want passed", r.Status)
			}
		})
	}
	// Evidence in the other stream, beyond its excerpt, still establishes a run.
	r := RunOne("mixed", "separate streams", "printf '%s\\n' 'testing: warning: no tests to run'; printf '%s\\n' '"+strings.Repeat("x", 5120)+"' 'ok fixture.real 0.001s' >&2", RunOptions{})
	if r.Status != StatusPassed {
		t.Errorf("status=%q, want passed", r.Status)
	}
}

func TestRunOne_NoTestsMarkerDoesNotOverrideFailure(t *testing.T) {
	r := RunOne("failed", "failure takes precedence", "printf '%s\\n' 'testing: warning: no tests to run'; exit 7", RunOptions{})
	if r.Status != StatusFailed || r.ExitCode != 7 {
		t.Errorf("status=%q exit=%d, want failed and exit 7", r.Status, r.ExitCode)
	}
}
