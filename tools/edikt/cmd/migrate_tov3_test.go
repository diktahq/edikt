package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMigrateToV3_DryRunMatches(t *testing.T) {
	isolateMigrateToV3(t)
	root := t.TempDir()
	fixture := "../../../test/fixtures/spec027/v2-corpus"
	err := filepath.WalkDir(fixture, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(fixture, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(root, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, raw, 0644)
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		files := map[string]string{}
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				b, e := os.ReadFile(p)
				if e != nil {
					return e
				}
				files[p] = string(b)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	run := func(args ...string) (string, int) {
		c := exec.Command(buildBinary(t), args...)
		c.Dir = root
		var out, stderr bytes.Buffer
		c.Stdout = &out
		c.Stderr = &stderr
		err := c.Run()
		if err == nil {
			return out.String(), 0
		}
		if ee, ok := err.(*exec.ExitError); ok {
			if stderr.Len() != 0 {
				t.Fatalf("unexpected stderr: %s", &stderr)
			}
			return out.String(), ee.ExitCode()
		}
		t.Fatal(err)
		return "", -1
	}
	before := snapshot()
	dry, dc := run("migrate", "to-v3", "--dry-run")
	if dc != 1 || !reflect.DeepEqual(before, snapshot()) {
		t.Fatalf("dry-run rc=%d output=%s or wrote files", dc, dry)
	}
	real, rc := run("migrate", "to-v3")
	if real != dry || rc != dc {
		t.Fatalf("dry %d %q; real %d %q", dc, dry, rc, real)
	}
	if strings.Count(real, "excluded ") != 1 || strings.Count(real, "quote-not-found ") != 1 || strings.Count(real, "quote-ambiguous ") != 1 || strings.Count(real, "no-source-sentence ") != 2 || strings.Contains(real, "clean ") {
		t.Fatalf("wrong cases: %s", real)
	}
	migrated := snapshot()
	again, ac := run("migrate", "to-v3")
	if ac != rc || again != real || !reflect.DeepEqual(migrated, snapshot()) {
		t.Fatal("second run changed bytes or report")
	}
	originalRoot := root
	for _, tc := range []struct {
		name, stem string
		lines      int
	}{
		{"all clean", "decisions/ADR-701-clean", 0},
		{"slug guideline", "guidelines/error-handling", 0},
		{"excluded only", "decisions/ADR-704-superseded", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root = t.TempDir()
			defer func() { root = originalRoot }()
			writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "paths:\n  decisions: decisions\n  invariants: invariants\n  guidelines: guidelines\n")
			for _, suffix := range []string{".md", ".edikt.yaml"} {
				b, e := os.ReadFile(filepath.Join(fixture, tc.stem+suffix))
				if e != nil {
					t.Fatal(e)
				}
				writeFile(t, filepath.Join(root, tc.stem+suffix), string(b))
			}
			before := snapshot()
			preview, code := run("migrate", "to-v3", "--dry-run")
			if code != 0 || !reflect.DeepEqual(before, snapshot()) {
				t.Fatalf("preview: %d %s", code, preview)
			}
			out, code := run("migrate", "to-v3")
			if code != 0 || out != preview || strings.Count(out, "excluded ") != tc.lines {
				t.Fatalf("apply: %d %s", code, out)
			}
			out2, code := run("migrate", "to-v3")
			if code != 0 || out2 != out {
				t.Fatalf("repeat: %d %s", code, out2)
			}
		})
	}
	root = originalRoot

	// A malformed sidecar is an error, rather than a migration case.
	if err := os.WriteFile(filepath.Join(root, "decisions/ADR-701-clean.edikt.yaml"), []byte("schema_version: [broken"), 0644); err != nil {
		t.Fatal(err)
	}
	_, code := runErrorToV3(t, root)
	if code != 2 {
		t.Fatalf("error exit: %d", code)
	}
}

func TestMigrateToV3_EmptyWalk(t *testing.T) {
	isolateMigrateToV3(t)
	for _, layout := range []string{"no config", "missing configured paths", "empty configured paths", "subdirectory"} {
		t.Run(layout, func(t *testing.T) {
			root := t.TempDir()
			dirs := []string{"docs/architecture/decisions", "docs/architecture/invariants", "docs/guidelines"}
			if layout == "missing configured paths" || layout == "empty configured paths" {
				dirs = []string{"records/decisions", "records/invariants", "custom-guides"}
				writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "paths:\n  decisions: "+dirs[0]+"\n  invariants: "+dirs[1]+"\n  guidelines: "+dirs[2]+"\n")
			}
			if layout == "empty configured paths" {
				for _, dir := range dirs {
					if err := os.MkdirAll(filepath.Join(root, dir), 0755); err != nil {
						t.Fatal(err)
					}
				}
			}
			if layout == "subdirectory" {
				writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "paths:\n  decisions: records/decisions\n")
				root = filepath.Join(root, "subdir")
				if err := os.Mkdir(root, 0755); err != nil {
					t.Fatal(err)
				}
			}
			var preview string
			for _, dryRun := range []bool{true, false} {
				args := []string{"migrate", "to-v3"}
				if dryRun {
					args = append(args, "--dry-run")
				}
				c := exec.Command(buildBinary(t), args...)
				c.Dir = root
				out, err := c.CombinedOutput()
				if err != nil || !strings.Contains(string(out), "nothing migrated") {
					t.Fatalf("empty walk: %v\n%s", err, out)
				}
				for _, dir := range dirs {
					if !strings.Contains(string(out), filepath.Join(root, dir)) {
						t.Fatalf("walked path %q missing: %s", dir, out)
					}
				}
				if dryRun {
					preview = string(out)
				} else if preview != string(out) {
					t.Fatalf("preview %q differs from apply %q", preview, out)
				}
			}
		})
	}
}

func TestMigrateToV3_InvalidSlug(t *testing.T) {
	isolateMigrateToV3(t)
	for _, slug := range []string{"bad_slug", "bad slug", "café", "api.design"} {
		t.Run(slug, func(t *testing.T) {
			root := t.TempDir()
			stem := "custom-guides/" + slug
			writeFile(t, filepath.Join(root, ".edikt/config.yaml"), "paths:\n  guidelines: custom-guides\n")
			writeFile(t, filepath.Join(root, stem+".md"), "# Guidelines\n\nErrors SHOULD retain context.\n")
			raw := "schema_version: 2\ntopic: testing\npath: " + stem + ".md\ndirectives: []\n"
			path := filepath.Join(root, stem+".edikt.yaml")
			writeFile(t, path, raw)
			var preview string
			for _, args := range [][]string{{"migrate", "to-v3", "--dry-run"}, {"migrate", "to-v3"}} {
				c := exec.Command(buildBinary(t), args...)
				c.Dir = root
				out, err := c.CombinedOutput()
				ee, ok := err.(*exec.ExitError)
				if !ok || ee.ExitCode() != 2 || !strings.Contains(string(out), slug) {
					t.Fatalf("invalid slug must exit 2 and name it: %v\n%s", err, out)
				}
				if preview != "" && preview != string(out) {
					t.Fatalf("preview %q differs from apply %q", preview, out)
				}
				preview = string(out)
				after, err := os.ReadFile(path)
				if err != nil || string(after) != raw {
					t.Fatalf("invalid sidecar changed: %v\n%s", err, after)
				}
			}
		})
	}
}

func runErrorToV3(t *testing.T, root string) (string, int) {
	t.Helper()
	c := exec.Command(buildBinary(t), "migrate", "to-v3")
	c.Dir = root
	out, err := c.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out), ee.ExitCode()
	}
	t.Fatalf("expected error: %v %s", err, out)
	return "", 0
}

func isolateMigrateToV3(t *testing.T) {
	t.Helper()
	scratch := t.TempDir()
	for _, key := range []string{"HOME", "TMPDIR", "EDIKT_HOME", "EDIKT_ROOT", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR"} {
		dir := filepath.Join(scratch, key)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, dir)
	}
	t.Setenv("EDIKT_INVOKER", "ci")
	t.Setenv("EDIKT_SKIP_VERSION_GATE", "1")
	t.Setenv("SKIP_INTEGRATION", "1")
}
