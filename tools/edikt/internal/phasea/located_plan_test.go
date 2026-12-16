package phasea_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/phasea"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/diktahq/edikt/tools/edikt/model"
)

func locatedProject(t *testing.T, prose string) (string, string, []byte) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("EDIKT_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_HOME", t.TempDir())
	t.Setenv("EDIKT_SKIP_VERSION_GATE", "1")
	t.Setenv("EDIKT_INVOKER", "ci")
	dir := filepath.Join(root, "docs/architecture/decisions")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(dir, "ADR-900-example.md")
	if err := os.WriteFile(parent, []byte("# Example\n\n**Status:** Accepted\n\n"+prose), 0600); err != nil {
		t.Fatal(err)
	}
	sc := &sidecar.Sidecar{SchemaVersion: 2, Topic: "testing", Path: "docs/architecture/decisions/ADR-900-example.md", Directives: []sidecar.Directive{{Text: "Callers MUST retain rules.", SourceExcerpts: []sidecar.SourceExcerpt{{LineStart: 5, LineEnd: 5, Quote: "Rules MUST hold."}}}}}
	raw, err := sidecar.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSuffix(parent, ".md") + ".edikt.yaml"
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	agentDir := filepath.Join(root, ".claude/agents")
	if err := os.MkdirAll(agentDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentDir, "sidecar-extractor.md"), []byte("---\nname: sidecar-extractor\nprompt_version: 11\n---\nbody\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return root, path, raw
}
func TestPhaseaPlan_MovedQuoteNoItem(t *testing.T) {
	for _, body := range []string{"prefix\n\n\nRules MUST hold.\n", "Rules\n MUST\thold.\n"} {
		t.Run(body, func(t *testing.T) {
			root, path, before := locatedProject(t, body)
			out, err := phasea.Plan(phasea.PlanOptions{ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			if out.Plan != nil && len(out.Plan.Items) > 0 {
				t.Fatalf("planned moved quote: %+v", out)
			}
			if out.ExitCode != 1 {
				t.Fatalf("plan: %+v", out)
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("planning rewrote ranges")
			}
		})
	}
}
func TestPhaseaPlan_SourceMissingNoItem(t *testing.T) {
	root, _, _ := locatedProject(t, "Rules MUST hold.\nRules MUST hold.\n")
	out, err := phasea.Plan(phasea.PlanOptions{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if out.ExitCode != 1 || (out.Plan != nil && len(out.Plan.Items) > 0) {
		t.Fatalf("planned ambiguous quote: %+v", out)
	}
	sc, err := sidecar.Load(filepath.Join(root, "docs/architecture/decisions/ADR-900-example.edikt.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := sidecar.RuleState(sc.Directives[0], "Rules MUST hold.\nRules MUST hold."); got != sidecar.SourceMissing {
		t.Fatalf("state %v", got)
	}
	var log bytes.Buffer
	res, err := govrun.RunTwoPhase(govrun.TwoPhaseOptions{ProjectRoot: root, NoWait: true, Stderr: &log, Stdout: &log}, model.RealClock{})
	if err != nil || res == nil || len(res.StaleSidecars) != 0 {
		t.Fatalf("compile ambiguous quote: %+v %v %s", res, err, log.String())
	}
	log.Reset()
	res, err = govrun.RunTwoPhase(govrun.TwoPhaseOptions{ProjectRoot: root, CheckOnly: true, NoWait: true, Stderr: &log, Stdout: &log}, model.RealClock{})
	if err != nil || res == nil || len(res.StaleSidecars) != 0 {
		t.Fatalf("check ambiguous quote: %+v %v %s", res, err, log.String())
	}

}
func TestPhaseaPlan_DeletedQuotePlansItem(t *testing.T) {
	root, _, _ := locatedProject(t, "The replacement sentence.\n")
	out, err := phasea.Plan(phasea.PlanOptions{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if out.Plan == nil || len(out.Plan.Items) != 1 {
		t.Fatalf("deleted quote not planned: %+v", out)
	}
	var log bytes.Buffer
	res, err := govrun.RunTwoPhase(govrun.TwoPhaseOptions{ProjectRoot: root, CheckOnly: true, NoWait: true, Stderr: &log, Stdout: &log}, model.RealClock{})
	if err == nil || res == nil || len(res.StaleSidecars) != 1 {
		t.Fatalf("check must fail: %+v %v %s", res, err, log.String())
	}
}
