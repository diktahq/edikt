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

// TestCompileThenCheck_RenderFreshnessAgrees exercises the real compile/check
// caller. It fails with merge.go:647's original fingerprint short-circuit:
// the compile leaves the planted compiled_by line and check reports drift.
func TestCompileThenCheck_RenderFreshnessAgrees(t *testing.T) {
	t.Setenv("EDIKT_HEADLESS", "")
	root := stageContradictionCorpus(t, map[string]string{
		"ADR-001": "Diagram images MUST be stored in MinIO. (ref: ADR-001)",
	})
	path := filepath.Join(root, "docs", "architecture", "decisions", "ADR-001-test.edikt.yaml")
	sc, err := sidecar.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	sc.Paths = []string{"src/**/*.go"}
	body, err := sidecar.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	opts := TwoPhaseOptions{ProjectRoot: root, NoWait: true, OnLoss: "accept", Stdout: &output, Stderr: &output}
	if _, err := RunTwoPhase(opts, model.RealClock{}); err != nil {
		t.Fatalf("initial compile: %v\n%s", err, output.String())
	}
	topicPath := filepath.Join(root, ".claude", "rules", "governance", "conflicttopic.md")
	fresh, err := os.ReadFile(topicPath)
	if err != nil {
		t.Fatal(err)
	}
	stale := strings.Replace(string(fresh), "compiled_by: gov-compile v"+CompilerVersion,
		"compiled_by: gov-compile vstale-emitter", 1)
	if stale == string(fresh) {
		t.Fatal("precondition: compiled_by line was not changed")
	}
	if err := os.WriteFile(topicPath, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if _, err := RunTwoPhase(opts, model.RealClock{}); err != nil {
		t.Fatalf("compile over stale render: %v\n%s", err, output.String())
	}
	opts.CheckOnly = true
	output.Reset()
	res, err := RunTwoPhase(opts, model.RealClock{})
	if err != nil {
		t.Fatalf("check after compile: %v\n%s", err, output.String())
	}
	if len(res.RenderDrift) != 0 || !strings.Contains(output.String(), "render freshness: rendered surfaces match a fresh render") {
		t.Fatalf("freshness was not measured clean: drifts=%v\n%s", res.RenderDrift, output.String())
	}
}
