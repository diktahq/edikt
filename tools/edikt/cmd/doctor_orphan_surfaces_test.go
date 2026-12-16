package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifestFile(t *testing.T, govDir string, trackedNames ...string) {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("schema_version: 1\nsurfaces:\n")
	for _, name := range trackedNames {
		b.WriteString("  - path: \".claude/rules/governance/" + name + "\"\n")
		b.WriteString("    kind: \"topic-file\"\n")
		b.WriteString("    sha256: \"deadbeef\"\n")
	}
	if len(trackedNames) == 0 {
		b.Reset()
		b.WriteString("schema_version: 1\nsurfaces: []\n")
	}
	writeFile(t, filepath.Join(govDir, "manifest.yaml"), b.String())
}

func TestOrphanSurfacesCheck_zeroInput_noManifest(t *testing.T) {
	root := t.TempDir()
	var out bytes.Buffer
	warn, ran := runOrphanSurfacesCheck(root, &out)
	if ran {
		t.Fatalf("expected ran=false when no manifest exists yet, got ran=true warn=%d\n%s", warn, out.String())
	}
}

func TestOrphanSurfacesCheck_clean(t *testing.T) {
	root := t.TempDir()
	govDir := filepath.Join(root, ".claude", "rules", "governance")
	if err := os.MkdirAll(govDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(govDir, "hooks.md"), "# hooks\n")
	writeManifestFile(t, govDir, "hooks.md")

	var out bytes.Buffer
	warn, ran := runOrphanSurfacesCheck(root, &out)
	if !ran {
		t.Fatal("expected ran=true")
	}
	if warn != 0 {
		t.Fatalf("expected 0 warnings when every .md is tracked, got %d\n%s", warn, out.String())
	}
}

// This is the positive case: a real .md file sitting in the governance dir
// with no entry in the current manifest — the shape a lost/reset manifest
// or pre-manifest-tracking file leaves behind, confirmed live
// (.claude/rules/governance/deployment.md, compile_schema_version: 2, 8
// directives, absent from the render manifest).
func TestOrphanSurfacesCheck_orphanDetected(t *testing.T) {
	root := t.TempDir()
	govDir := filepath.Join(root, ".claude", "rules", "governance")
	if err := os.MkdirAll(govDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, filepath.Join(govDir, "hooks.md"), "# hooks\n")
	writeFile(t, filepath.Join(govDir, "deployment.md"), "# deployment (orphaned)\n")
	writeManifestFile(t, govDir, "hooks.md")

	var out bytes.Buffer
	warn, ran := runOrphanSurfacesCheck(root, &out)
	if !ran {
		t.Fatal("expected ran=true")
	}
	if warn != 1 {
		t.Fatalf("expected 1 warning, got %d\n%s", warn, out.String())
	}
	s := out.String()
	if !strings.Contains(s, "deployment.md") {
		t.Fatalf("warning must name the orphaned file:\n%s", s)
	}
	if strings.Contains(s, "orphan: hooks.md") {
		t.Fatalf("must not flag a tracked file as orphaned:\n%s", s)
	}
}

// TestDoctorOrphanSurfaces_ShippedSkillNotReported is a scope pin that passes
// before and after the fix: doctor_orphan_surfaces.go:62 scans governance/*.md
// only. A manifest is required so the check cannot pass by returning early.
func TestDoctorOrphanSurfaces_ShippedSkillNotReported(t *testing.T) {
	root := t.TempDir()
	govDir := filepath.Join(root, ".claude", "rules", "governance")
	writeFile(t, filepath.Join(govDir, "hooks.md"), "# hooks\n")
	writeManifestFile(t, govDir, "hooks.md")
	const skill = "edikt-governance-authoring"
	body, err := os.ReadFile(filepath.Join(repoRootForDoctorTests(t), "templates", "skills", skill, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ".claude", "skills", skill, "SKILL.md"), string(body))

	var out bytes.Buffer
	warn, ran := runOrphanSurfacesCheck(root, &out)
	if !ran {
		t.Fatal("expected ran=true with a manifest present")
	}
	if warn != 0 || strings.Contains(out.String(), skill) || strings.Contains(out.String(), ".claude/skills/") {
		t.Fatalf("shipped skill must produce no warning or skill path: warn=%d\n%s", warn, out.String())
	}
}

// TestDoctorOrphanSurfaces_RealOrphanStillReported is the control for that
// scope pin and passes before and after the fix: an untracked governance/*.md
// file is doctor_orphan_surfaces.go:62's actual subject.
func TestDoctorOrphanSurfaces_RealOrphanStillReported(t *testing.T) {
	root := t.TempDir()
	govDir := filepath.Join(root, ".claude", "rules", "governance")
	writeFile(t, filepath.Join(govDir, "hooks.md"), "# hooks\n")
	writeManifestFile(t, govDir, "hooks.md")
	writeFile(t, filepath.Join(govDir, "untracked.md"), "# untracked\n")

	var out bytes.Buffer
	warn, ran := runOrphanSurfacesCheck(root, &out)
	if !ran {
		t.Fatal("expected ran=true with a manifest present")
	}
	if warn != 1 || !strings.Contains(out.String(), "orphan: untracked.md") {
		t.Fatalf("untracked topic file must be reported: warn=%d\n%s", warn, out.String())
	}
	if strings.Contains(out.String(), "orphan: hooks.md") {
		t.Fatalf("tracked topic file must not be reported:\n%s", out.String())
	}
}
