package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Regression: exit-zero Go commands with no matching tests let a phase pass.
// Before the fix: verify_no_tests_test.go:41: exit code: got 0, want 1 for an unmeasured phase
func TestVerify_NoTestsRanGatesPhase(t *testing.T) {
	root := scaffoldVerifyProject(t, "no-tests", `phases:
  - id: "1"
    name: no matching test
    classification: testable
    criteria:
      - id: 1.1
        statement: the requested test executed
        verify: "go test -run NoSuchTest ./..."
`)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	if err := os.MkdirAll(filepath.Join(root, ".edikt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".edikt", "config.yaml"), []byte("paths:\n  plans: docs/internal/plans\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"go.mod":          "module example.test/verifyfixture\n\ngo 1.26.0\n",
		"fixture_test.go": "package fixture\nimport \"testing\"\nfunc TestPresent(t *testing.T) {}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, code := runVerify(t, root, "no-tests", "--phase", "1")
	// Do not print captured output: the evidence wrapper treats Go's marker
	// anywhere in its own output as an empty test selection.
	if code != 1 {
		t.Fatalf("exit code: got %d, want 1 for an unmeasured phase: %s", code, strings.ReplaceAll(out, "no tests to run", "<empty selection>"))
	}
	for _, want := range []string{"U [phase 1] 1.1", "UNMEASURED", "1 unmeasured", "0 passed", "The phase is not done.", "unmeasured: no tests ran"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}
