package phaseb

// Sensitivity: the passive topicIndexRows at merge.go:1292 has no route.
// Stub/content checks pin the keep branch at merge.go:805-818; these controls
// already pass at entry because keeping stubs is the binding owner decision.

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func routePair(t *testing.T, root string, globs ...string) sidecar.Pair {
	t.Helper()
	p := mkPair(t, root, "ADR-001-test", "routing", []sidecar.Directive{{Text: "Keep the route. (ref: ADR-001)"}})
	p.Sidecar.Paths = globs
	return p
}

func mergeRoutes(t *testing.T, root string, pairs ...sidecar.Pair) *Result {
	t.Helper()
	r, err := Merge(root, pairs, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func routeIndex(t *testing.T, root string) string {
	t.Helper()
	return mustRead(t, filepath.Join(root, ".claude", "rules", "governance.md"))
}

func TestTopicRoute_RootsCapped(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root, "z/**", "b/**", "a/**", "c/**", "d/**", "*.sh")
	mergeRoutes(t, root, p)
	want := "Before you plan, create or edit anything under `*.sh`, `a/`, `b/`, `c/` (+2 more), read `.claude/rules/governance/routing.md`."
	if got := routeIndex(t, root); !strings.Contains(got, want) {
		t.Fatalf("missing capped route %q:\n%s", want, got)
	}
}

func TestTopicRoute_LeadingWildcardKept(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root, "src/**/*.go", "**/entry.go")
	mergeRoutes(t, root, p)
	want := "under `**/entry.go`, `src/`, read"
	got := routeIndex(t, root)
	if !strings.Contains(got, want) || strings.Contains(got, "(+0 more)") {
		t.Fatalf("leading pattern missing or spurious overflow:\n%s", got)
	}
}

// Sensitivity: topicIndexRows at merge.go:1295 used g.Paths directly, leaving
// this route empty even though scopeFor gives the rules file a ** scope.
func TestTopicRoute_PathlessInvariantUsesEffectiveScope(t *testing.T) {
	root := t.TempDir()
	canonical := "Keep the canonical constraint. (ref: INV-001)"
	remainder := "Keep the enforcement clause. (ref: INV-001)"
	p := mkPair(t, root, "INV-001-test", "routing", []sidecar.Directive{
		{Text: canonical},
		{Text: remainder},
	})
	p.Sidecar.Paths = nil
	res := mergeRoutes(t, root, p)
	if !slices.Contains(res.TopicsRendered, "routing") || len(res.TopicsRetiredToSkill) != 0 {
		t.Fatalf("pathless invariant must keep its rules file: %+v", res)
	}
	topic := mustRead(t, filepath.Join(root, ".claude", "rules", "governance", "routing.md"))
	if !strings.Contains(topic, "paths:\n  - \"**\"\n") || !strings.Contains(topic, remainder) {
		t.Fatalf("rules file must deliver the enforcement clause everywhere:\n%s", topic)
	}
	index := routeIndex(t, root)
	want := "  Before you plan, create or edit anything under `**`, read `.claude/rules/governance/routing.md`."
	if !strings.Contains(index, want) {
		t.Fatalf("missing effective-scope route %q:\n%s", want, index)
	}
	if !strings.Contains(index, canonical) || strings.Contains(topic, canonical) {
		t.Fatal("canonical statement must stay in the ambient core")
	}
}

func TestTopicRoute_RootRankingAndGlobForms(t *testing.T) {
	cases := []struct {
		name                   string
		globs, roots, patterns []string
		more                   int
	}{
		{"nested and ranked", []string{"a/b/*.go", "a/*.sh", "z/*.go", "z/*.sh", "z/*.md", "a/*.sh"}, []string{"z/", "a/"}, nil, 0},
		{"wildcard forms", []string{"a/q?.go", "b/[ab].go", "c/{a,b}.go", "plain.txt", "?root", "[ab]root", "{a,b}root"}, []string{"a/"}, []string{"?root", "[ab]root", "{a,b}root"}, 3},
		{"literal boundaries", []string{"src/a", "src/abc/*.go", "literal"}, []string{"literal", "src/a", "src/abc/"}, nil, 0},
		{"all patterns", []string{"*.f", "*.e", "*.d", "*.c", "*.b", "*.a"}, nil, []string{"*.a", "*.b", "*.c", "*.d"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			roots, patterns, more := topicRoute(tc.globs)
			if !slices.Equal(roots, tc.roots) || !slices.Equal(patterns, tc.patterns) || more != tc.more {
				t.Fatalf("got roots=%v patterns=%v more=%d", roots, patterns, more)
			}
		})
	}
}

func TestTopicRoute_IndependentOfFileTree(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root, "src/**", "*.sh")
	first := mergeRoutes(t, root, p)
	before := map[string]string{}
	for _, s := range first.Surfaces {
		before[s.Path] = mustRead(t, filepath.Join(root, s.Path))
	}
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "extra.go"), []byte("package extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "src/extra.go"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	second := mergeRoutes(t, root, p)
	if !slices.Equal(first.Surfaces, second.Surfaces) {
		t.Fatal("surface set changed")
	}
	for path, want := range before {
		if got := mustRead(t, filepath.Join(root, path)); got != want {
			t.Errorf("%s changed after tracked file added", path)
		}
	}
}

func TestSkillPackage_FileBackedTopicKeepsStub(t *testing.T) {
	root := t.TempDir()
	mergeRoutes(t, root, routePair(t, root, "src/**"))
	body := mustRead(t, filepath.Join(root, ".claude", "skills", "edikt-routing", "SKILL.md"))
	if !strings.Contains(body, "Read that file now") || !strings.Contains(body, ".claude/rules/governance/routing.md") {
		t.Fatalf("pointer stub missing:\n%s", body)
	}
	if strings.Contains(body, "Keep the route.") {
		t.Fatal("stub duplicates rules-file content")
	}
}

func TestMerge_KeepsStubs(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root, "src/**")
	mergeRoutes(t, root, p)
	stub := ".claude/skills/edikt-routing/SKILL.md"
	before := mustRead(t, filepath.Join(root, stub))
	manifest := mustRead(t, filepath.Join(root, ".claude", "rules", "governance", ManifestName))
	if !strings.Contains(manifest, stub) {
		t.Fatal("precondition: stub absent from previous manifest")
	}
	r := mergeRoutes(t, root, p)
	if len(r.OrphansRemoved) != 0 {
		t.Fatalf("removed stubs: %v", r.OrphansRemoved)
	}
	if got := mustRead(t, filepath.Join(root, stub)); got != before {
		t.Fatal("stub changed or disappeared")
	}
}

func TestSkillPackage_SkillOnlyKeepsContent(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root)
	p.Sidecar.Directives = append(p.Sidecar.Directives, sidecar.Directive{Text: "Keep another rule. (ref: ADR-001)"})
	p.Sidecar.ManualDirectives = []string{"Keep the manual rule."}
	p.Sidecar.Prohibitions = []sidecar.Prohibition{{Text: "Never drop a prohibition. (ref: ADR-001)"}}
	mergeRoutes(t, root, p)
	body := mustRead(t, filepath.Join(root, ".claude", "skills", "edikt-routing", "SKILL.md"))
	for _, want := range []string{"Keep the route.", "Keep another rule.", "Keep the manual rule.", "Never drop a prohibition."} {
		if !strings.Contains(body, want) {
			t.Errorf("skill lost %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "rules", "governance", "routing.md")); !os.IsNotExist(err) {
		t.Fatalf("skill-only topic has rules file: %v", err)
	}
}

// Sensitivity: merge.go:547 and :1306 formerly passed empty descriptions;
// skillpackage.go:113-118 and topic.md.tmpl:19-21 emitted placeholders.
func TestTopicDescription_UnapprovedUsesRecordTitles(t *testing.T) {
	for _, tc := range []struct{ name, source, title string }{
		{"frontmatter", "---\ntitle: Frontmatter title\n---\n# Other heading\n", "Frontmatter title"},
		{"heading", "## Not a title\n# ADR-001 Keep the written prefix\n# Later title\n", "ADR-001 Keep the written prefix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			first := routePair(t, root, "src/**")
			if err := os.WriteFile(first.ParentPath, []byte(tc.source), 0o644); err != nil {
				t.Fatal(err)
			}
			later := mkPair(t, root, "ADR-002-test", "routing", []sidecar.Directive{{Text: "Second rule. (ref: ADR-002)"}})
			mergeRoutes(t, root, later, first)
			label := "Rules from ADR-001, ADR-002: " + tc.title
			for _, path := range []string{".claude/rules/governance.md", ".claude/rules/governance/routing.md", ".claude/skills/edikt-routing/SKILL.md"} {
				if got := mustRead(t, filepath.Join(root, path)); !strings.Contains(got, label) {
					t.Errorf("%s lacks %q:\n%s", path, label, got)
				}
			}
			_, err := Merge(root, []sidecar.Pair{first, later}, Options{TopicDescriptions: map[string]string{"routing": "Approved task description."}})
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{".claude/rules/governance.md", ".claude/rules/governance/routing.md", ".claude/skills/edikt-routing/SKILL.md"} {
				got := mustRead(t, filepath.Join(root, path))
				if !strings.Contains(got, "Approved task description.") || strings.Contains(got, label) {
					t.Errorf("%s did not use approved description", path)
				}
			}
		})
	}
}

func TestTopicDescription_InvalidFrontmatterFallsBack(t *testing.T) {
	for _, tc := range []struct{ name, body, title string }{
		{"heading", "# Heading\n", "Heading"},
		{"no heading", "Body without a heading.\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			p := routePair(t, root, "src/**")
			source := "---\ntitle: Rule: All outbound HTTP calls\n---\n" + tc.body
			if err := os.WriteFile(p.ParentPath, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			pairs := []sidecar.Pair{p}
			label := "Rules from ADR-001: " + tc.title
			got, err := topicDescription(groupByTopic(pairs)["routing"], pairs, "")
			if err != nil {
				t.Fatal(err)
			}
			if got != label {
				t.Fatalf("description = %q, want %q", got, label)
			}
			mergeRoutes(t, root, p)
			for _, path := range []string{".claude/rules/governance.md", ".claude/rules/governance/routing.md", ".claude/skills/edikt-routing/SKILL.md"} {
				if got := mustRead(t, filepath.Join(root, path)); !strings.Contains(got, label) {
					t.Errorf("%s lacks %q:\n%s", path, label, got)
				}
			}
		})
	}
}

func TestTopicDescription_UnreadableFileErrors(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root, "src/**")
	if err := os.Remove(p.ParentPath); err != nil {
		t.Fatal(err)
	}
	_, err := Merge(root, []sidecar.Pair{p}, Options{})
	if err == nil || !strings.Contains(err.Error(), "topic routing title: read "+p.ParentPath) {
		t.Fatalf("expected record read error, got %v", err)
	}
}

func TestTopicDescription_IgnoresPendingQueue(t *testing.T) {
	root := t.TempDir()
	p := routePair(t, root, "src/**")
	first := mergeRoutes(t, root, p)
	before := map[string]string{}
	for _, s := range first.Surfaces {
		before[s.Path] = mustRead(t, filepath.Join(root, s.Path))
	}
	dir := filepath.Join(root, ".edikt", "state", "pending-topic-descriptions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "routing.yaml"), []byte("topic: routing\ndescription: QUEUED-DRAFT-CANARY\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mergeRoutes(t, root, p)
	if !strings.Contains(routeIndex(t, root), "Rules from ADR-001: placeholder") {
		t.Fatal("missing record label")
	}
	for path, want := range before {
		if got := mustRead(t, filepath.Join(root, path)); got != want || strings.Contains(got, "QUEUED-DRAFT-CANARY") {
			t.Errorf("%s depends on pending queue", path)
		}
	}
}
