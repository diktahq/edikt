package phaseb

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// plantStaleTopic changes only the compiled_by line, leaving the current
// fingerprint and every managed region intact. It returns the fresh bytes.
func plantStaleTopic(t *testing.T, root string, pairs []sidecar.Pair, opts Options) (string, []byte) {
	t.Helper()
	if _, err := Merge(root, pairs, opts); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(opts.OutDir, "alpha.md")
	fresh, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wantFP := TopicRenderFingerprint([]*sidecar.Sidecar{pairs[0].Sidecar}, "Rules from ADR-001: placeholder")
	if !bytes.Contains(fresh, []byte("_fingerprint: \""+wantFP+"\"")) {
		t.Fatal("precondition: topic does not contain the current fingerprint")
	}
	stale := strings.Replace(string(fresh), "compiled_by: gov-compile v"+opts.CompilerVersion,
		"compiled_by: gov-compile vstale-emitter", 1)
	if stale == string(fresh) {
		t.Fatal("precondition: compiled_by line was not changed")
	}
	if err := os.WriteFile(path, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, fresh
}

func agreementPairs(t *testing.T, root string) []sidecar.Pair {
	t.Helper()
	return []sidecar.Pair{mkPair(t, root, "ADR-001-test", "alpha", []sidecar.Directive{
		{Text: "Alpha rule. (ref: ADR-001)", SourceExcerpt: sidecar.SourceExcerpt{LineStart: 1, LineEnd: 1, Quote: "x"}},
	})}
}

// TestMerge_StaleBodyWithMatchingFingerprintIsRewritten fails against the
// fingerprint short-circuit at merge.go:647: it skips the changed compiled_by
// line despite the file no longer matching a fresh render.
func TestMerge_StaleBodyWithMatchingFingerprintIsRewritten(t *testing.T) {
	root := t.TempDir()
	pairs := agreementPairs(t, root)
	opts := freshnessOpts(root)
	path, fresh := plantStaleTopic(t, root, pairs, opts)
	res, err := Merge(root, pairs, opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fresh) {
		t.Error("stale compiled_by line survived a matching fingerprint")
	}
	if !slices.Contains(res.TopicsRendered, "alpha") || slices.Contains(res.TopicsUnchanged, "alpha") {
		t.Errorf("rewritten topic must be rendered, not unchanged: rendered=%v unchanged=%v", res.TopicsRendered, res.TopicsUnchanged)
	}
}

// TestCompileThenCheck_Agree fails against merge.go:647: after that skip,
// freshness.go's scratch render still reports content drift.
func TestCompileThenCheck_Agree(t *testing.T) {
	root := t.TempDir()
	pairs := agreementPairs(t, root)
	opts := freshnessOpts(root)
	plantStaleTopic(t, root, pairs, opts)
	if _, err := Merge(root, pairs, opts); err != nil {
		t.Fatal(err)
	}
	drifts, err := CheckRenderFreshness(root, pairs, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(drifts) != 0 {
		t.Fatalf("compile left drift against the same inputs: %v", drifts)
	}
}

// TestMerge_NoChangeDoesNotTouchFiles preserves the pre-existing no-op
// behavior. Sensitivity: breaking writeAtomicIfChanged's byte-equality return
// (merge.go:1402 before the fix) must fail the mtime assertions below.
func TestMerge_NoChangeDoesNotTouchFiles(t *testing.T) {
	root := t.TempDir()
	pairs := agreementPairs(t, root)
	opts := freshnessOpts(root)
	first, err := Merge(root, pairs, opts)
	if err != nil {
		t.Fatal(err)
	}
	type snapshot struct {
		body  []byte
		mtime time.Time
	}
	before := make(map[string]snapshot)
	// Set old mtimes instead of sleeping: even a fast unconditional rewrite
	// must now change the observed timestamp on a coarse filesystem.
	old := time.Unix(1_600_000_000, 0)
	for _, surface := range first.Surfaces {
		path := filepath.Join(root, filepath.FromSlash(surface.Path))
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		before[surface.Path] = snapshot{body, info.ModTime()}
	}
	if len(before) == 0 {
		t.Fatal("precondition: merge produced no surfaces")
	}
	second, err := Merge(root, pairs, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(first.Surfaces, second.Surfaces) {
		t.Fatalf("surface set changed: first=%v second=%v", first.Surfaces, second.Surfaces)
	}
	for rel, want := range before {
		path := filepath.Join(root, filepath.FromSlash(rel))
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(body, want.body) {
			t.Errorf("%s changed bytes on second merge", rel)
		}
		if !info.ModTime().Equal(want.mtime) {
			t.Errorf("%s changed mtime on second merge: before=%v after=%v", rel, want.mtime, info.ModTime())
		}
	}
	if len(second.TopicsRendered) != 0 || !slices.Equal(second.TopicsUnchanged, []string{"alpha"}) ||
		second.IndexWritten || second.ManifestWritten || second.DeliveryMapWritten {
		t.Errorf("no-op bookkeeping reports changes: %+v", second)
	}
}

// TestCheckRenderFreshness_ShippedSkillIsNotAnOrphan fails against
// freshness.go:282, which adds every edikt-* skill without checking templates.
func TestCheckRenderFreshness_ShippedSkillIsNotAnOrphan(t *testing.T) {
	for _, layout := range []string{"payload", "checkout"} {
		t.Run(layout, func(t *testing.T) {
			root := t.TempDir()
			ediktRoot := t.TempDir()
			t.Setenv("EDIKT_ROOT", ediktRoot)
			t.Setenv("EDIKT_HOME", ediktRoot)
			templateRoot := filepath.Join(ediktRoot, "current", "templates")
			if layout == "checkout" {
				templateRoot = filepath.Join(root, "templates")
			}
			shipped := "edikt-governance-authoring"
			body, err := os.ReadFile(filepath.Join(phaseBRepoRoot(t), "templates", "skills", shipped, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			// A second template proves the exclusion is discovered, not a
			// hard-coded exception for the one currently shipped skill.
			for _, name := range []string{shipped, "edikt-another-shipped"} {
				for _, dir := range []string{filepath.Join(templateRoot, "skills", name), filepath.Join(root, ".claude", "skills", name)} {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), body, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			pairs := agreementPairs(t, root)
			opts := freshnessOpts(root)
			if _, err := Merge(root, pairs, opts); err != nil {
				t.Fatal(err)
			}
			drifts, err := CheckRenderFreshness(root, pairs, opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range drifts {
				if strings.Contains(d.Path, shipped) || strings.Contains(d.Path, "edikt-another-shipped") {
					t.Errorf("shipped skill reported as drift: %v", d)
				}
			}
			for _, line := range RemedyFor(drifts) {
				if strings.Contains(line, "rm") && (strings.Contains(line, shipped) || strings.Contains(line, "edikt-another-shipped")) {
					t.Errorf("remedy advises removing a shipped skill: %s", line)
				}
			}
			if len(drifts) != 0 {
				t.Fatalf("fresh tree with shipped skills has drift: %v", drifts)
			}
		})
	}
}

// TestCheckRenderFreshness_RealOrphanSkillStillReported is the existing
// behavior control. Sensitivity: breaking freshness.go:282 by skipping all
// edikt-* skills must fail this test, even though it hides the shipped orphan.
func TestCheckRenderFreshness_RealOrphanSkillStillReported(t *testing.T) {
	root := t.TempDir()
	t.Setenv("EDIKT_ROOT", t.TempDir())
	pairs := agreementPairs(t, root)
	opts := freshnessOpts(root)
	if _, err := Merge(root, pairs, opts); err != nil {
		t.Fatal(err)
	}
	const orphan = ".claude/skills/edikt-unshipped-orphan/SKILL.md"
	path := filepath.Join(root, filepath.FromSlash(orphan))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(RenderSkill(SkillView{Topic: "unshipped-orphan", Sources: []string{"ADR-099"}})), 0o644); err != nil {
		t.Fatal(err)
	}
	drifts, err := CheckRenderFreshness(root, pairs, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(drifts) != 1 || drifts[0].Path != orphan || drifts[0].Kind != "unexpected" {
		t.Fatalf("real orphan not reported correctly: %v", drifts)
	}
	if !slices.Contains(RemedyFor(drifts), "    rm -rf "+orphan) {
		t.Fatalf("real orphan missing removal remedy: %v", RemedyFor(drifts))
	}
}
