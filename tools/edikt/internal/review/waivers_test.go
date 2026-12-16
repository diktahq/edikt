package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func waiverFixture(t *testing.T, ids bool) (string, Service) {
	t.Helper()
	r := sessionRepo(t, "review:\n  rounds: 1\n")
	code := strings.Repeat("padding\n", 9) + "bad one\nbad two\nbad three\n" + strings.Repeat("other\n", 50)
	put(t, r, "code.go", code)
	if ids {
		put(t, r, "docs/architecture/invariants/INV-001-rule.edikt.yaml", "directives:\n- id: INV-001.R1\n  source_excerpt:\n    quote: Code MUST be safe.\n")
	}
	save(t, r, tg(t, r, "rev-parse", "HEAD"))
	tg(t, r, "update-ref", "refs/heads/main", tg(t, r, "rev-parse", "HEAD"))
	put(t, r, "code.go", code+"changed\n")
	svc := Service{r}
	s := roundPrepare(t, svc, Request{}, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "10-12")})
	if g := svc.Record("local", ""); g.Code != 22 {
		t.Fatal(g)
	}
	if g := svc.Waive(Request{}, "F1", "accepted false alarm"); g.Code != 0 {
		t.Fatal(g)
	}
	b, e := os.ReadFile(filepath.Join(r, waiverPath))
	if e != nil {
		t.Fatal(e)
	}
	var ws []Waiver
	if e = yaml.Unmarshal(b, &ws); e != nil || len(ws) != 1 {
		t.Fatal(string(b), e)
	}
	w := ws[0]
	if w.RuleKey == "" || w.File != "code.go" || w.Class != "violation" || w.Code != "bad one bad two bad three" || w.Reason != "accepted false alarm" || w.ReviewID != s.ReviewID || w.Date == "" {
		t.Fatal(w)
	}
	if ids && !strings.Contains(w.RuleKey, "INV-001.R1") {
		t.Fatal("rule id missing", w)
	}
	return r, svc
}
func TestWaiver(t *testing.T) {
	for _, kind := range []string{"same", "moved", "other-location", "other-file", "other-class", "other-rule", "code-edited", "sentence-edited", "quote-repointed", "id-removed"} {
		t.Run(kind, func(t *testing.T) {
			r, svc := waiverFixture(t, kind == "quote-repointed" || kind == "id-removed")
			save(t, r, tg(t, r, "rev-parse", "HEAD"))
			tg(t, r, "update-ref", "refs/heads/main", tg(t, r, "rev-parse", "HEAD"))
			span := "10-12"
			switch kind {
			case "moved":
				put(t, r, "code.go", strings.Repeat("padding\n", 29)+"bad one\nbad two\nbad three\n"+strings.Repeat("other\n", 30))
				span = "30-32"
			case "other-location":
				span = "50-51"
			case "code-edited":
				put(t, r, "code.go", strings.Repeat("padding\n", 9)+"edited\nchanged\ntext\n"+strings.Repeat("other\n", 50))
			case "sentence-edited":
				put(t, r, "docs/architecture/invariants/INV-001-rule.md", "---\nid: INV-001\nstatus: active\n---\n## Statement\nCode MUST be safer.\n")
			case "other-file":
				put(t, r, "other.go", strings.Repeat("padding\n", 9)+"bad one\nbad two\nbad three\n")
			case "other-rule":
				put(t, r, "docs/architecture/invariants/INV-002-other.md", "---\nid: INV-002\nstatus: active\n---\n## Statement\nOther code MUST be safe.\n")
			case "id-removed":
				put(t, r, "docs/architecture/invariants/INV-001-rule.edikt.yaml", "directives: []\n")
			case "quote-repointed":
				put(t, r, "docs/architecture/invariants/INV-001-rule.md", "---\nid: INV-001\nstatus: active\n---\n## Statement\nCode MUST be safe. Code SHOULD remain clear.\n")
				put(t, r, "docs/architecture/invariants/INV-001-rule.edikt.yaml", "directives:\n- id: INV-001.R1\n  source_excerpt:\n    quote: Code MUST be safe. Code SHOULD remain clear.\n")
			}
			if kind == "sentence-edited" || kind == "quote-repointed" || kind == "other-rule" || kind == "id-removed" {
				save(t, r, tg(t, r, "rev-parse", "HEAD"))
				tg(t, r, "update-ref", "refs/heads/main", tg(t, r, "rev-parse", "HEAD"))
			}
			f, e := os.OpenFile(filepath.Join(r, "code.go"), os.O_APPEND|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.WriteString("later\n"); e != nil {
				t.Fatal(e)
			}
			f.Close()
			s := roundPrepare(t, svc, Request{}, 1)
			finding := mustFinding("code.go", span)
			if kind == "other-file" {
				finding.Where.File = "other.go"
			}
			if kind == "other-class" {
				finding.Class = "reintroduces-retired"
			}
			if kind == "other-rule" {
				finding.Record = "INV-002"
				for id, sentence := range s.Input.Sentences {
					if sentence.Record == "INV-002" {
						finding.Sentence = id
						break
					}
				}
			}
			roundReply(t, r, s, []Finding{finding})
			g := svc.Record("local", "")
			if kind == "same" || kind == "moved" {
				if g.Code != 0 || !strings.Contains(g.Text, "waived") {
					t.Fatal(g)
				}
			} else {
				if g.Code != 22 {
					t.Fatal(g)
				}
				if (kind == "code-edited" || kind == "sentence-edited" || kind == "quote-repointed" || kind == "id-removed") && !strings.Contains(g.Text, "expired") {
					t.Fatal(g)
				}
			}
		})
	}
}
func TestUnverifiedWaiver(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "working-tree", true: "reviewed-diff"}[committed], func(t *testing.T) {
			r, svc := waiverFixture(t, false)
			if committed {
				save(t, r, tg(t, r, "rev-parse", "HEAD"))
			}
			s := roundPrepare(t, svc, Request{}, 1)
			roundReply(t, r, s, []Finding{mustFinding("code.go", "10-12")})
			if g := svc.Record("local", ""); g.Code != 22 || !strings.Contains(g.Text, "unverified waiver") {
				t.Fatal(g)
			}
		})
	}
}
func TestWaiverRefusals(t *testing.T) {
	r := sessionRepo(t, "")
	svc := Service{r}
	for _, reason := range []string{"", "\n", strings.Repeat("x", 301), "bad\x1b", "```bad```"} {
		if g := svc.Waive(Request{}, "F1", reason); g.Code != 21 {
			t.Fatal(g)
		}
	}
	if g := svc.Waive(Request{Lane: ".."}, "F1", "valid"); g.Code != 21 {
		t.Fatal(g)
	}
	if g := svc.Waive(Request{}, "F9", "valid"); g.Code != 21 {
		t.Fatal(g)
	}
	if _, e := os.Stat(filepath.Join(r, waiverPath)); !os.IsNotExist(e) {
		t.Fatal("bad waive wrote file", e)
	}
}

func TestUnverifiedWaiverEmptyBase(t *testing.T) {
	r, svc := waiverFixture(t, false)
	save(t, r, tg(t, r, "rev-parse", "HEAD"))
	tg(t, r, "update-ref", "refs/heads/main", tg(t, r, "rev-parse", "HEAD"))
	tg(t, r, "symbolic-ref", "HEAD", "refs/heads/main")
	s := roundPrepare(t, svc, Request{}, 1)
	if !s.Base.Empty {
		t.Fatal(s.Base)
	}
	roundReply(t, r, s, []Finding{mustFinding("code.go", "10-12")})
	if g := svc.Record("local", ""); g.Code != 20 || !strings.Contains(g.Text, "unverified waiver") {
		t.Fatal(g)
	}
}
func TestWaiverTargetsRegisteredLane(t *testing.T) {
	r := sessionRepo(t, "review:\n  rounds: 1\n")
	put(t, r, "code.go", "safe\n")
	lane := filepath.Join(t.TempDir(), "lane")
	tg(t, r, "worktree", "add", "-b", "lane-topic", lane, "main")
	put(t, lane, "code.go", "changed\n")
	svc := Service{r}
	req := Request{Worktree: lane, Lane: "feature"}
	s := roundPrepare(t, svc, req, 1)
	roundReply(t, r, s, []Finding{mustFinding("code.go", "1")})
	if g := svc.Record(req.Lane, ""); g.Code != 22 {
		t.Fatal(g)
	}
	for _, bad := range []Request{{}, {Lane: "other", Worktree: lane}, {Lane: req.Lane, Worktree: t.TempDir()}} {
		if g := svc.Waive(bad, "F1", "valid reason"); g.Code != 21 {
			t.Fatal(g)
		}
	}
	if g := svc.Waive(req, "F1", "valid reason"); g.Code != 0 {
		t.Fatal(g)
	}
	if _, e := os.Stat(filepath.Join(lane, waiverPath)); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(r, waiverPath)); !os.IsNotExist(e) {
		t.Fatal("waiver written to governance root", e)
	}
}
