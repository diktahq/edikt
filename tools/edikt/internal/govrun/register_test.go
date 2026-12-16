package govrun

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/diktahq/edikt/tools/edikt/model"
)

func TestRegister_BrownfieldCompile(t *testing.T) {
	root := t.TempDir()
	codexCopy(t, filepath.Join("..", "..", "..", "..", "test", "fixtures", "projects", "golden"), root)
	const dir = "docs/architecture/decisions/"
	for name, body := range map[string]string{
		"0001-old-logging.md": "---\nstatus: superseded by ADR-GOLD-002\n---\n# Retired\n",
		"0002 unsafe.md":      "---\nstatus: superseded by ADR-GOLD-002\n---\n# Unsafe ID\n",
		"0003-old.md":         "---\nstatus: superseded\nsuperseded_by: ../unsafe\n---\n# Unsafe successor\n",
		"0004-old.md":         "---\nstatus: superseded\n---\n# No successor\n",
	} {
		codexWrite(t, root, dir+name, body)
	}
	out, err := codexCompile(t, root)
	if err != nil {
		t.Fatalf("brownfield compile: %v\n%s", err, out)
	}
	wantDiagnostics := []string{
		`  Register: "0002 unsafe" invalid artifact id — no pointer rendered`,
		`  Register: 0003-old invalid successor "../unsafe" — no pointer rendered`,
		`  Register: 0004-old superseded without a successor — no pointer rendered`,
	}
	var gotDiagnostics []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "  Register:") {
			gotDiagnostics = append(gotDiagnostics, line)
		}
	}
	if !reflect.DeepEqual(gotDiagnostics, wantDiagnostics) {
		t.Fatalf("Register diagnostics = %q, want %q", gotDiagnostics, wantDiagnostics)
	}
	core, err := os.ReadFile(filepath.Join(root, ".claude/rules/governance/retired.md"))
	if err != nil {
		t.Fatal(err)
	}
	const pointer = "- 0001-old-logging superseded by ADR-GOLD-002; read ADR-GOLD-002. (ref: 0001-old-logging)"
	if strings.Count(string(core), pointer) != 1 {
		t.Fatalf("brownfield pointer absent: %s", core)
	}
	for _, unsafe := range []string{"0002 unsafe", "0003-old", "../unsafe", "0004-old"} {
		if strings.Contains(string(core), unsafe) {
			t.Fatalf("skipped pointer %q reached register", unsafe)
		}
	}
	before := codexSnapshot(t, root)
	if out, err = codexCompile(t, root); err != nil {
		t.Fatalf("second compile: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
		t.Fatal("second compile changed brownfield surfaces")
	}
}

func TestRegister_CompileAndCheckBothTargets(t *testing.T) {
	root := t.TempDir()
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\nbase: docs\n")
	const dir = "docs/architecture/decisions/"
	codexWrite(t, root, dir+"ADR-101-retired.md", "---\nstatus: superseded-by-ADR-201\n---\n# Retired\n")
	codexWrite(t, root, dir+"ADR-102-retired.md", "---\nstatus: superseded\n---\n# No successor\n")
	codexWrite(t, root, dir+"ADR-103-retired.md", "---\nstatus: accepted\nsuperseded_by: ADR-203\n---\n# Retired through frontmatter\n")
	const quote = "MUST NOT repeat this rejected option — its reason survives."
	const name = "ADR-201-accepted"
	codexWrite(t, root, dir+name+".md", "---\nstatus: Accepted (amends ADR-100; amended by ADR-999)\namended_by: ADR-999\n---\n# Active\n\n"+quote+"\n")
	sc := &sidecar.Sidecar{SchemaVersion: 2, Topic: "register", Path: dir + name + ".md", Prohibitions: []sidecar.Prohibition{{Text: quote, SourceExcerpts: []sidecar.SourceExcerpt{{LineStart: 8, LineEnd: 8, Quote: quote}}}}}
	data, err := sidecar.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	codexWrite(t, root, dir+name+".edikt.yaml", string(data))
	out, err := codexCompile(t, root)
	if err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	if !strings.Contains(out, "ADR-102 superseded without a successor") {
		t.Fatalf("missing-successor diagnostic absent: %s", out)
	}
	var core, agents string
	for _, path := range []string{".claude/rules/governance.md", "AGENTS.md"} {
		body, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if path == "AGENTS.md" {
			agents = string(body)
		} else {
			core = string(body)
		}
	}

	register, err := phaseb.ReadCompiledRegister(filepath.Join(root, ".claude/rules/governance/retired.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"- ADR-101 superseded by ADR-201; read ADR-201. (ref: ADR-101)",
		"- ADR-103 superseded by ADR-203; read ADR-203. (ref: ADR-103)",
	} {
		if strings.Count(register, line) != 1 {
			t.Fatalf("scoped pointer missing: %q in %s", line, register)
		}
	}
	for _, body := range []string{core, agents} {
		if strings.Contains(body, "superseded by") || strings.Contains(body, "Rejected by") || strings.Contains(body, quote) || strings.Contains(body, "Retired Register") {
			t.Fatalf("register reached ambient surface: %s", body)
		}
	}
	skill, err := os.ReadFile(filepath.Join(root, ".claude/skills/edikt-register/SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(skill), "- "+quote+"\n") != 1 {
		t.Fatalf("rejected option not returned to topic skill: %s", skill)
	}
	if strings.Contains(register, quote) {
		t.Fatal("prohibition in pointer file")
	}

	before := codexSnapshot(t, root)
	if out, err = codexCompile(t, root); err != nil {
		t.Fatalf("second compile: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(before, codexSnapshot(t, root)) {
		t.Fatal("second compile changed bytes")
	}
	var check bytes.Buffer
	_, err = RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, CheckOnly: true, Stdout: &check, Stderr: &check}, model.RealClock{})
	if err != nil {
		t.Fatalf("--check: %v\n%s", err, check.String())
	}
	_, drifts, err := CompareCodexOutputs(root)
	if err != nil || len(drifts) > 0 {
		t.Fatalf("Codex comparison: %v %v", drifts, err)
	}
}

func TestRegister_ConfiguredRecordDirectories(t *testing.T) {
	root := t.TempDir()
	codexWrite(t, root, ".edikt/config.yaml", "platforms: [claude, codex]\npaths:\n  decisions: records/choices\n  invariants: records/constraints\n  guidelines: handbook/guidance\n")
	codexWrite(t, root, "records/choices/ADR-101-old.md", "---\nstatus: superseded-by-ADR-201\n---\n# Old\n")
	if out, err := codexCompile(t, root); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	body, err := os.ReadFile(filepath.Join(root, ".claude/rules/governance/retired.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, glob := range []string{"records/choices/**", "records/constraints/**", "handbook/guidance/**"} {
		if !strings.Contains(string(body), "- "+glob) {
			t.Fatalf("missing configured glob %q: %s", glob, body)
		}
	}
	if strings.Contains(string(body), "docs/") || strings.Contains(string(body), `"**/*"`) {
		t.Fatalf("hardcoded or ambient scope: %s", body)
	}
	var check bytes.Buffer
	if _, err := RunTwoPhase(TwoPhaseOptions{ProjectRoot: root, CheckOnly: true, Stdout: &check, Stderr: &check}, model.RealClock{}); err != nil {
		t.Fatalf("check with configured directories: %v\n%s", err, check.String())
	}
}
