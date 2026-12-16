package govrun

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/diktahq/edikt/tools/edikt/model"
)

func TestCompile_BodyDriftNamesRecordAndCommand(t *testing.T) {
	testRecordCompileHint(t, "body-drift", true, false)
}
func TestCompile_UnmeasuredShiftedRecordNamed(t *testing.T) {
	testRecordCompileHint(t, "unmeasured-shifted", false, false)
}
func TestCompile_SourceMissingRecordNamed(t *testing.T) {
	testRecordCompileHint(t, "rule-source-missing", true, true)
}

func testRecordCompileHint(t *testing.T, reason string, digest, doubled bool) {
	t.Helper()
	root := t.TempDir()
	quote := "The extractor MUST quote the artifact."
	body := "# Title\n\n**Status:** Accepted\n\n" + quote + "\n"
	rel := "docs/architecture/decisions/ADR-900-test.md"
	parent := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(parent), 0755); err != nil {
		t.Fatal(err)
	}
	sc := &sidecar.Sidecar{SchemaVersion: 3, Path: rel, Topic: "testing", Signals: []string{"testing"}, NextRuleSeq: 2, NextManualSeq: 1,
		Directives: []sidecar.Directive{{ID: "ADR-900.R1", Text: "The extractor MUST quote the artifact. (ref: ADR-900)", SourceExcerpts: []sidecar.SourceExcerpt{{LineStart: 5, LineEnd: 5, Quote: quote}}}}}
	if digest {
		sc.BodyDigest = sidecar.BodyDigest(body)
	}
	raw, err := sidecar.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(strings.TrimSuffix(parent, ".md")+".edikt.yaml", raw, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(parent, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	// Establish fresh generated surfaces before editing the parent.
	var output bytes.Buffer
	if _, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, Stderr: &output, Stdout: &output}, model.RealClock{}); err != nil {
		t.Fatalf("setup: %v\n%s", err, &output)
	}
	edited := strings.Replace(body, quote, "An inserted paragraph MUST be reviewed.\n\n"+quote, 1)
	if doubled {
		edited = body + "\n" + quote + "\n"
	}
	if err := os.WriteFile(parent, []byte(edited), 0644); err != nil {
		t.Fatal(err)
	}
	for _, check := range []bool{false, true} {
		output.Reset()
		res, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, CheckOnly: check, Stderr: &output, Stdout: &output}, model.RealClock{})
		if err != nil || res == nil || len(res.StaleSidecars) != 0 || res.PhaseAPlanID != "" {
			t.Fatalf("check=%v: planned work or changed exit: %+v %v\n%s", check, res, err, &output)
		}
		command := "/edikt:adr:compile ADR-900"
		if strings.Count(output.String(), command) != 1 {
			t.Fatalf("check=%v: want one record line:\n%s", check, &output)
		}
		for _, line := range strings.Split(output.String(), "\n") {
			if strings.Contains(line, command) && !strings.Contains(line, reason) {
				t.Fatalf("missing reason %s: %s", reason, line)
			}
		}
		if !strings.Contains(output.String(), "body drift:") {
			t.Fatal("missing count line")
		}
	}
}
