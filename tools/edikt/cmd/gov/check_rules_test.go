package gov

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func checkRulesFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "docs/architecture/decisions")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	body := "## Decision\nEvery worker MUST stop.\nReaders SHOULD wait.\nJobs MAY retry.\n"
	path := "docs/architecture/decisions/ADR-900-test.md"
	if err := os.WriteFile(filepath.Join(root, path), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	sc := &sidecar.Sidecar{SchemaVersion: 3, NextRuleSeq: 1, NextManualSeq: 1, Topic: "testing", Path: path}
	for _, q := range []string{"Every worker MUST stop.", "Readers SHOULD wait.", "Jobs MAY retry."} {
		spans := sidecar.Locate(q, body)
		sc.Directives = append(sc.Directives, sidecar.Directive{ID: sidecar.MintRuleID(sc), Text: q + " (ref: ADR-900)", SourceExcerpts: []sidecar.SourceExcerpt{{LineStart: spans[0].LineStart, LineEnd: spans[0].LineEnd, Quote: q}}})
	}
	raw, err := sidecar.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ADR-900-test.edikt.yaml"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

func runCheckRulesBinary(t *testing.T, root string) (string, error) {
	t.Helper()
	scratch := t.TempDir()
	cmd := exec.Command(buildBinary(t), "gov", "check-rules", root)
	cmd.Dir = scratch
	cmd.Env = append(os.Environ(), "EDIKT_INVOKER=ci", "EDIKT_SKIP_VERSION_GATE=1",
		"HOME="+scratch, "TMPDIR="+scratch, "EDIKT_HOME="+filepath.Join(scratch, "edikt"),
		"EDIKT_ROOT="+filepath.Join(scratch, "root"), "CLAUDE_CONFIG_DIR="+filepath.Join(scratch, "host"),
		"XDG_CONFIG_HOME="+filepath.Join(scratch, "xdg"))
	raw, err := cmd.CombinedOutput()
	return string(raw), err
}

func TestCheckRules_CountLine(t *testing.T) {
	root := checkRulesFixture(t)
	out, err := runCheckRulesBinary(t, root)
	if err != nil {
		t.Fatalf("exit: %v; %s", err, out)
	}
	if out != "checked 3 rules in 1 records: 0 findings\n" {
		t.Fatalf("output: %s", out)
	}
}

func TestCheckRules_NoCorpusErrors(t *testing.T) {
	for _, root := range []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		out, err := runCheckRulesBinary(t, root)
		if !isExitCode(err, 2) {
			t.Fatalf("got %v, want exit 2; %s", err, out)
		}
		if strings.Contains(out, "0 findings") {
			t.Fatal("unread corpus reported clean")
		}
	}
}

func TestCheckRules_FindingsAreReportOnly(t *testing.T) {
	root := checkRulesFixture(t)
	path := filepath.Join(root, "docs/architecture/decisions/ADR-900-test.edikt.yaml")
	raw, _ := os.ReadFile(path)
	raw = bytes.Replace(raw, []byte("Every worker MUST stop. (ref:"), []byte("Workers MUST NOT stop. (ref:"), 1)
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runCheckRules(root, &out); err != nil {
		t.Fatalf("findings blocked: %v", err)
	}
	for _, want := range []string{"ADR-900", "polarity-flip ADR-900.R1", "dropped-marker ADR-900.R1", "checked 3 rules in 1 records: 2 findings"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q: %s", want, out.String())
		}
	}
}
