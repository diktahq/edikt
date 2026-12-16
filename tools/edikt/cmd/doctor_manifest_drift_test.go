package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stageManifestProject builds a templates root declaring three `always:` agents
// and two default rule packs, plus a project installing whichever of them the
// caller names.
func stageManifestProject(t *testing.T, installedAgents, installedRules []string) (projectRoot, templatesRoot string) {
	t.Helper()
	root := t.TempDir()
	templatesRoot = filepath.Join(root, "templates")
	projectRoot = filepath.Join(root, "project")

	mk := func(p string) {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk(filepath.Join(templatesRoot, "agents"))
	mk(filepath.Join(templatesRoot, "rules", "base"))
	mk(filepath.Join(projectRoot, ".claude", "agents"))
	mk(filepath.Join(projectRoot, ".claude", "rules"))

	reg := "always:\n  - architect\n  - sidecar-extractor\n  - governance-verifier\n"
	if err := os.WriteFile(filepath.Join(templatesRoot, "agents", "_registry.yaml"), []byte(reg), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"architect", "sidecar-extractor", "governance-verifier"} {
		if err := os.WriteFile(filepath.Join(templatesRoot, "agents", a+".md"), []byte("# "+a+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	rreg := "code-quality:\n  tier: base\n  template: base/code-quality.md\n  version: \"0.1.0\"\n  default: true\n" +
		"testing:\n  tier: base\n  template: base/testing.md\n  version: \"0.1.0\"\n  default: true\n"
	if err := os.WriteFile(filepath.Join(templatesRoot, "rules", "_registry.yaml"), []byte(rreg), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{"code-quality", "testing"} {
		if err := os.WriteFile(filepath.Join(templatesRoot, "rules", "base", r+".md"), []byte("# "+r+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, a := range installedAgents {
		if err := os.WriteFile(filepath.Join(projectRoot, ".claude", "agents", a+".md"), []byte("# "+a+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range installedRules {
		if err := os.WriteFile(filepath.Join(projectRoot, ".claude", "rules", r+".md"), []byte("# "+r+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	config := "rules: {}\n"
	if len(installedRules) > 0 {
		config = "rules:\n  code-quality: { include: all }\n  testing: { include: all }\n"
	}
	writeFile(t, filepath.Join(projectRoot, ".edikt", "config.yaml"), config)
	return projectRoot, templatesRoot
}

// DIRECTION 2 — declared by the version, absent from the project. This is the
// direction upgrade cannot reach for agents and rule packs, because its loops
// walk installed files. Five agents went missing on a real upgrade this way.
func TestManifestDrift_ReportsDeclaredButAbsent(t *testing.T) {
	project, templates := stageManifestProject(t, []string{"architect"}, nil)

	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()

	if !ran {
		t.Fatalf("check did not run:\n%s", out)
	}
	for _, want := range []string{"missing: sidecar-extractor", "missing: governance-verifier"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not name %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "missing: architect") {
		t.Errorf("an installed agent was reported missing:\n%s", out)
	}
	// Rule packs are optional and share .claude/rules/ with compiled
	// governance. A project installing NONE of them has opted out, not
	// drifted, and must not generate a warning per declared pack.
	if strings.Contains(out, "missing: code-quality") {
		t.Errorf("an opted-out optional surface was reported as drift:\n%s", out)
	}
	if warns != 2 {
		t.Errorf("want 2 warnings (agents only), got %d\n%s", warns, out)
	}
}

// DIRECTION 3 — present in the project, no longer shipped by this version.
// Reported, never removed.
func TestManifestDrift_ReportsRetired(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier", "pre-compact-helper"},
		[]string{"code-quality"})
	writeFile(t, filepath.Join(project, ".claude", "agents", "pre-compact-helper.md"), "---\nedikt_template_version: 0.8.0\n---\n# Old edikt agent\n")

	var buf bytes.Buffer
	_, ran := runManifestDriftCheck(project, templates, &buf)
	if !ran {
		t.Fatal("check did not run")
	}
	if !strings.Contains(buf.String(), "retired: pre-compact-helper") {
		t.Errorf("an installed artifact this version no longer ships was not reported:\n%s", buf.String())
	}
}

// Neither a user's own agent nor an agent with a shipped template is retired.
func TestManifestDrift_DoesNotCallAShippedTemplateRetired(t *testing.T) {
	// `architect` is shipped but not in `always:` here — it IS declared, so it
	// must not appear as retired either.
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"},
		[]string{"code-quality"})
	// Add a user agent with no template behind it.
	if err := os.WriteFile(filepath.Join(project, ".claude", "agents", "my-team-reviewer.md"), []byte("# mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// And one that IS still shipped but undeclared — must not be called retired.
	if err := os.WriteFile(filepath.Join(templates, "agents", "docs.md"), []byte("# docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".claude", "agents", "docs.md"), []byte("# docs\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if strings.Contains(out, "retired: docs") {
		t.Errorf("an agent this version still ships was called retired:\n%s", out)
	}
	if strings.Contains(out, "retired: my-team-reviewer") {
		t.Errorf("a user's own agent was called retired:\n%s", out)
	}
}

func TestManifestDrift_RetiredAgentsRequireOwnership(t *testing.T) {
	for _, tc := range []struct {
		name, body, config string
		retired            bool
	}{
		{"user agent", "# My reviewer\n", "", false},
		{"body mentions provenance", "# My reviewer\nedikt_template_version: 0.8.0\n", "", false},
		{"version provenance", "---\nedikt_template_version: 0.8.0\n---\n# Old edikt agent\n", "", true},
		{"hash provenance", "---\nedikt_template_hash: old-template-hash\n---\n# Old edikt agent\n", "", true},
		{"generated marker", "<!-- edikt:generated -->\n# Old edikt agent\n", "", true},
		{"custom marker", "---\nedikt_template_version: 0.8.0\n---\n<!-- edikt:custom -->\n# My reviewer\n", "", false},
		{"custom config", "---\nedikt_template_version: 0.8.0\n---\n# My reviewer\n", "agents:\n  custom: [my-reviewer]\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, templates := stageManifestProject(t,
				[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
			writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules: {}\n"+tc.config)
			writeFile(t, filepath.Join(project, ".claude", "agents", "my-reviewer.md"), tc.body)
			removedTemplate := filepath.Join(templates, "agents", "my-reviewer.md")
			writeFile(t, removedTemplate, "# Former template\n")
			if err := os.Remove(removedTemplate); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			warns, ran := runManifestDriftCheck(project, templates, &buf)
			out := buf.String()
			wantWarnings := 0
			if tc.retired {
				wantWarnings = 1
			}
			if !ran || warns != wantWarnings || strings.Contains(out, "retired: my-reviewer\n") != tc.retired {
				t.Errorf("retirement requires edikt ownership without customization; ran=%v warns=%d:\n%s", ran, warns, out)
			}
			remedy := "review retired agent files and delete those you no longer need"
			if strings.Contains(out, remedy) != tc.retired {
				t.Errorf("retirement remedy must accompany only owned retired agents:\n%s", out)
			}
		})
	}
}

// A clean project must report a MEASURED zero carrying the manifest's count.
// "OK" with no denominator is indistinguishable from a surface never examined.
func TestManifestDrift_CleanProjectReportsDenominator(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"},
		[]string{"code-quality", "testing"})

	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()

	if !ran {
		t.Fatal("check did not run")
	}
	if warns != 0 {
		t.Errorf("clean project warned:\n%s", out)
	}
	if !strings.Contains(out, "agents — 3 of 3 always-installed agents this version declares are present") {
		t.Errorf("agents line carries no denominator:\n%s", out)
	}
	if !strings.Contains(out, "rule packs — 2 of 2 declared present") {
		t.Errorf("rule packs line carries no denominator:\n%s", out)
	}
}

// An unreadable manifest is UNMEASURED, never a clean pass.
func TestManifestDrift_UnreadableManifestIsUnmeasured(t *testing.T) {
	project, templates := stageManifestProject(t, nil, nil)
	if err := os.WriteFile(filepath.Join(templates, "agents", "_registry.yaml"), []byte("{{{ not yaml"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	if !ran {
		t.Fatal("check did not run")
	}
	if !strings.Contains(buf.String(), "UNMEASURED") {
		t.Errorf("an unreadable manifest was not reported as unmeasured:\n%s", buf.String())
	}
	if warns == 0 {
		t.Error("an unmeasured surface produced no warning")
	}
}

// No templates root — the check must decline to run rather than report a clean
// project it never examined.
func TestManifestDrift_NoTemplatesRootDoesNotRun(t *testing.T) {
	var buf bytes.Buffer
	_, ran := runManifestDriftCheck(t.TempDir(), filepath.Join(t.TempDir(), "absent"), &buf)
	if ran {
		t.Errorf("check claimed to run with no templates root:\n%s", buf.String())
	}
}

// PARTIAL installation IS drift. The opt-out path must not swallow the case it
// exists beside: a project that has rule packs and lost one is exactly the
// state this check is for.
func TestManifestDrift_PartialRulePackInstallIsDrift(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"},
		[]string{"code-quality"}) // "testing" declared but absent

	var buf bytes.Buffer
	warns, _ := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()

	if !strings.Contains(out, "missing: testing") {
		t.Errorf("a partially-installed surface did not report its missing pack:\n%s", out)
	}
	if strings.Contains(out, "does not use them") {
		t.Errorf("a project WITH rule packs was treated as opted out:\n%s", out)
	}
	if warns != 1 {
		t.Errorf("want 1 warning, got %d\n%s", warns, out)
	}
}

// A project that compiles governance keeps governance.md in .claude/rules/ and
// declares no packs. It must read as opted out from its config.
func TestManifestDrift_CompiledGovernanceIsNotRulePackDrift(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	if err := os.WriteFile(filepath.Join(project, ".claude", "rules", "governance.md"), []byte("# compiled\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if !strings.Contains(out, "rule packs — no packs declared in .edikt/config.yaml") {
		t.Errorf("compiled-governance project not reported as opted out:\n%s", out)
	}
	if strings.Contains(out, "retired: governance") {
		t.Errorf("compiled governance output was reported as a retired rule pack:\n%s", out)
	}
}

func TestManifestDrift_NonMappingRulesAreUnmeasured(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules: [code-quality]\npaths:\n  decisions: custom/adrs\n")
	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if !ran || warns != 1 {
		t.Errorf("want one unmeasured warning; ran=%v warns=%d:\n%s", ran, warns, out)
	}
	for _, want := range []string{"rule packs — UNMEASURED", "rules:", "sequence", "code-quality"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "cannot unmarshal") || strings.Contains(out, "config.yaml unreadable or invalid") {
		t.Errorf("malformed rules treated as a whole-config parse failure:\n%s", out)
	}
}

func TestManifestDrift_RetiredRulePacksRequireOwnership(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	for name, content := range map[string]string{
		"custom":        "# User-authored rules\n",
		"linter-eslint": "---\npaths: \"**/*.js\"\nsource: linter\nlinter: eslint\ngenerated-by: edikt:sync\n---\n<!-- edikt:generated -->\n# Synced linter rules\n",
		"old-pack":      "<!-- edikt:generated -->\n# Retired edikt pack\n",
		"team-pack":     "<!-- edikt:generated -->\n# Project override\n",
		"governance":    "<!-- edikt:generated -->\n# Compiled governance\n",
	} {
		writeFile(t, filepath.Join(project, ".claude", "rules", name+".md"), content)
	}
	writeFile(t, filepath.Join(project, ".edikt", "rules", "team-pack.md"), "# Project override\n")
	var buf bytes.Buffer
	warns, ran := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if !ran || warns != 1 || !strings.Contains(out, "retired: old-pack") {
		t.Errorf("want only the marked retired edikt pack; ran=%v warns=%d:\n%s", ran, warns, out)
	}
	for _, name := range []string{"custom", "linter-eslint", "team-pack", "governance"} {
		if strings.Contains(out, "retired: "+name) {
			t.Errorf("claimed user or non-pack artifact %q as retired:\n%s", name, out)
		}
	}
}

func TestManifestDrift_UnknownRulePacksAreNotMissing(t *testing.T) {
	for _, installedUnknown := range []bool{false, true} {
		name := "absent unknown"
		if installedUnknown {
			name = "installed user pack"
		}
		t.Run(name, func(t *testing.T) {
			project, templates := stageManifestProject(t,
				[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
			writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules:\n  testing: {}\n  unknown-pack: {}\n  team-pack: {}\n")
			writeFile(t, filepath.Join(project, ".edikt", "rules", "team-pack.md"), "# Team rules\n")
			writeFile(t, filepath.Join(project, ".claude", "rules", "team-pack.md"), "# Team rules\n")
			if installedUnknown {
				writeFile(t, filepath.Join(project, ".claude", "rules", "unknown-pack.md"), "# User rules\n")
			}
			var buf bytes.Buffer
			warns, ran := runManifestDriftCheck(project, templates, &buf)
			out := buf.String()
			if !ran || warns != 2 {
				t.Errorf("want one missing and one unknown warning; ran=%v warns=%d:\n%s", ran, warns, out)
			}
			for _, want := range []string{"missing: testing", "run /edikt:upgrade to install them", "unknown: unknown-pack", "remove from `rules:` or add an override at .edikt/rules/<name>.md"} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q:\n%s", want, out)
				}
			}
			for _, unwanted := range []string{"missing: unknown-pack", "missing: team-pack", "unknown: team-pack", "retired: unknown-pack", "retired: team-pack"} {
				if strings.Contains(out, unwanted) {
					t.Errorf("misclassified pack %q:\n%s", unwanted, out)
				}
			}
		})
	}
}

func TestManifestDrift_UnknownOnlyDoesNotRecommendUpgrade(t *testing.T) {
	project, templates := stageManifestProject(t,
		[]string{"architect", "sidecar-extractor", "governance-verifier"}, nil)
	writeFile(t, filepath.Join(project, ".edikt", "config.yaml"), "rules:\n  unknown-pack: {}\n")
	var buf bytes.Buffer
	warns, _ := runManifestDriftCheck(project, templates, &buf)
	out := buf.String()
	if warns != 1 || !strings.Contains(out, "unknown: unknown-pack") || strings.Contains(out, "/edikt:upgrade") || strings.Contains(out, "OK: rule packs") {
		t.Errorf("unknown pack needs an actionable declaration remedy, not upgrade:\n%s", out)
	}
}
