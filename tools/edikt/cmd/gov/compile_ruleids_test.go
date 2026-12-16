package gov

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/migrate"
)

func TestCompileCheck_IgnoresRuleSourceMissing(t *testing.T) {
	scratch := t.TempDir()
	for _, key := range []string{"HOME", "EDIKT_HOME", "EDIKT_ROOT", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR"} {
		dir := filepath.Join(scratch, key)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, dir)
	}
	t.Setenv("EDIKT_INVOKER", "ci")
	t.Setenv("EDIKT_SKIP_VERSION_GATE", "1")
	t.Setenv("EDIKT_VERIFY_TRUST", "1")
	root := t.TempDir()
	rel := "docs/architecture/decisions/ADR-900-test.md"
	parent := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(parent), 0755); err != nil {
		t.Fatal(err)
	}
	body := "# Title\n\n**Status:** Accepted\n\nThe rule MUST hold.\n\nThe rule MUST hold.\n"
	if err := os.WriteFile(parent, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	raw := `schema_version: 3
topic: testing
path: ` + rel + `
next_rule_seq: 2
next_manual_seq: 1
signals: [testing]
directives:
  - id: ADR-900.R1
    text: "The rule MUST hold. (ref: ADR-900)"
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: The rule MUST hold.}
`
	if err := os.WriteFile(strings.TrimSuffix(parent, ".md")+".edikt.yaml", []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := runGovCmd(t, "gov", "compile", "--skip-verify", root); err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	out, err := runGovCmd(t, "gov", "compile", "--skip-verify", "--check", root)
	if err != nil || !strings.Contains(out, "rule-source-missing") || !strings.Contains(out, "/edikt:adr:compile ADR-900") {
		t.Fatalf("doubled quote: %v\n%s", err, out)
	}
	if err := os.WriteFile(parent, []byte(strings.ReplaceAll(body, "The rule MUST hold.", "Changed prose.")), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = runGovCmd(t, "gov", "compile", "--skip-verify", "--check", root)
	if !isExitCode(err, 1) || !strings.Contains(out, "stale") {
		t.Fatalf("deleted quote must fail: %v\n%s", err, out)
	}
	t.Run("migrated quote-not-found", func(t *testing.T) {
		project := t.TempDir()
		stem := "decisions/ADR-702-missing"
		rel := "docs/architecture/" + stem
		fixture := "../../../../test/fixtures/spec027/v2-corpus/" + stem
		for _, suffix := range []string{".md", ".edikt.yaml"} {
			raw, err := os.ReadFile(fixture + suffix)
			if err != nil {
				t.Fatal(err)
			}
			dst := filepath.Join(project, rel+suffix)
			if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst, []byte(strings.ReplaceAll(string(raw), stem+".md", rel+".md")), 0644); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(project, rel+".edikt.yaml")
		if _, err := migrate.ToV3(path); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := runGovCmd(t, "gov", "compile", "--skip-verify", project); err != nil {
			t.Fatalf("compile: %v\n%s", err, out)
		}
		out, err := runGovCmd(t, "gov", "compile", "--skip-verify", "--check", project)
		if err != nil || !strings.Contains(out, "ADR-702 — rule-source-missing") {
			t.Fatalf("migrated check: %v\n%s", err, out)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(before) != string(after) {
			t.Fatalf("carried pins changed: %v", err)
		}
	})

}

func TestCompile_RuleIDRepair(t *testing.T) {
	scratch := t.TempDir()
	for _, key := range []string{"HOME", "EDIKT_HOME", "EDIKT_ROOT", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR"} {
		dir := filepath.Join(scratch, key)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, dir)
	}
	t.Setenv("EDIKT_INVOKER", "ci")
	t.Setenv("EDIKT_SKIP_VERSION_GATE", "1")
	t.Setenv("EDIKT_VERIFY_TRUST", "1")
	root := t.TempDir()
	t.Chdir(root)
	rel := "docs/architecture/decisions/ADR-900-test.md"
	parent := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(parent), 0755); err != nil {
		t.Fatal(err)
	}
	body := "# Title\n\n**Status:** Accepted\n\nThe first rule MUST hold.\nThe second rule MUST NOT fail.\n"
	if err := os.WriteFile(parent, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	raw := `schema_version: 3
next_rule_seq: 1
next_manual_seq: 1
topic: testing
path: ` + rel + `
signals: [testing]
directives:
  - id: ADR-900.R3
    text: "The first rule MUST hold. (ref: ADR-900)"
    source_excerpts:
      - {line_start: 5, line_end: 5, quote: The first rule MUST hold.}
prohibitions:
  - id: ADR-900.R3
    text: "The second rule MUST NOT fail. (ref: ADR-900)"
    source_excerpts:
      - {line_start: 6, line_end: 6, quote: The second rule MUST NOT fail.}
`
	path := strings.TrimSuffix(parent, ".md") + ".edikt.yaml"
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := runGovCmd(t, "gov", "compile", "--skip-verify", "--check", root)
	if !isExitCode(err, 1) || !strings.Contains(out, "rule-id-duplicate ADR-900.R3") || !strings.Contains(out, "next_rule_seq") {
		t.Fatalf("check must reject both faults: %v\n%s", err, out)
	}
	if data, _ := os.ReadFile(path); string(data) != raw {
		t.Fatal("check wrote source bytes")
	}
	out, err = runGovCmd(t, "doctor")
	if err == nil || !strings.Contains(out, "ERROR: ADR-900 — rule-id-duplicate ADR-900.R3") || !strings.Contains(out, "rule-id-counter-low") {
		t.Fatalf("doctor must fail both faults: %v\n%s", err, out)
	}
	out, err = runGovCmd(t, "gov", "compile", "--skip-verify", root)
	if err != nil || !strings.Contains(out, "renumbered ADR-900.R3 -> ADR-900.R4") {
		t.Fatalf("repair: %v\n%s", err, out)
	}
	want := strings.Replace(raw, "next_rule_seq: 1", "next_rule_seq: 5", 1)
	split := strings.Index(want, "prohibitions:")
	want = want[:split] + strings.Replace(want[split:], "ADR-900.R3", "ADR-900.R4", 1)
	if data, _ := os.ReadFile(path); string(data) != want {
		t.Fatalf("unexpected source changes:\n%s", data)
	}
	before := ruleIDTreeBytes(t, root)
	out, err = runGovCmd(t, "gov", "compile", "--skip-verify", root)
	if err != nil || strings.Contains(out, "renumbered") {
		t.Fatalf("second compile: %v\n%s", err, out)
	}
	if after := ruleIDTreeBytes(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("second compile changed files")
	}
	out, err = runGovCmd(t, "gov", "compile", "--skip-verify", "--check", root)
	if err != nil {
		t.Fatalf("final check: %v\n%s", err, out)
	}
	// A low counter alone still fails, even without any duplicate IDs.
	low := strings.Replace(want, "next_rule_seq: 5", "next_rule_seq: 4", 1)
	if err := os.WriteFile(path, []byte(low), 0644); err != nil {
		t.Fatal(err)
	}
	out, err = runGovCmd(t, "gov", "compile", "--skip-verify", "--check", root)
	if !isExitCode(err, 1) || !strings.Contains(out, "rule-id-counter-low") {
		t.Fatalf("low counter: %v\n%s", err, out)
	}
}

func ruleIDTreeBytes(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
