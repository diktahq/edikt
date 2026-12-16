package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/verify"
)

// Regression: runSPECVerifies built RunOptions without each item's timeout_s.
// Before the fix:
// verify_spec_timeout_test.go:67: SR-short status="passed", want "timeout"
// verify_spec_timeout_test.go:67: SAC-short status="passed", want "timeout"
func TestVerifySpecHonoursTimeoutS(t *testing.T) {
	root := scaffoldSPECProject(t, "SPEC-999", "id: SPEC-999\n")
	specDir := filepath.Join(root, "docs", "product", "specs", "SPEC-999-timeouts")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "docs", "product", "specs", "SPEC-999.yaml")); err != nil {
		t.Fatal(err)
	}
	body := `id: SPEC-999
requirements:
  - id: SR-long
    text: runs within its declared timeout
    verify: sleep 2
    timeout_s: 10
  - id: SR-short
    text: stops at its declared timeout
    verify: sleep 5
    timeout_s: 1
  - id: SR-default
    text: uses the default after a short timeout
    verify: sleep 2
acceptance_criteria:
  - id: SAC-short
    then: stops at its declared timeout
    verify: sleep 5
    timeout_s: 1
  - id: SAC-default
    then: uses the default after a short timeout
    verify: sleep 2
  - id: SAC-long
    then: runs within its declared timeout
    verify: sleep 2
    timeout_s: 10
`
	if err := os.WriteFile(filepath.Join(specDir, "spec.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := runVerifySub(t, root, "spec", "SPEC-999", "--json")
	var report verify.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if len(report.Criteria) != 6 {
		t.Fatalf("got %d results, want 6", len(report.Criteria))
	}
	for _, r := range report.Criteria {
		want := verify.StatusPassed
		if r.ID == "SR-short" || r.ID == "SAC-short" {
			want = verify.StatusTimeout
		}
		if r.Status != want {
			t.Errorf("%s status=%q, want %q", r.ID, r.Status, want)
		}
	}
	if code != 1 {
		t.Errorf("exit code: got %d, want 1 for timed-out entries", code)
	}
	if verify.CriterionTimeout != 30*time.Second {
		t.Errorf("default timeout=%s, want 30s", verify.CriterionTimeout)
	}
}
