package phaseb

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/render"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

var registerDirs = []string{"records/decisions", "records/invariants", "records/guidelines"}

func registerPair(t *testing.T, root, id, status string, paths []string, prohibitions ...string) sidecar.Pair {
	t.Helper()
	p := mkPair(t, root, id+"-record", "register", []sidecar.Directive{{Text: id + " SHOULD retain guidance. (ref: " + id + ")"}})
	p.Kind = sidecar.KindADR
	p.Sidecar.Paths = paths
	for _, text := range prohibitions {
		p.Sidecar.Prohibitions = append(p.Sidecar.Prohibitions, sidecar.Prohibition{Text: text})
	}
	if err := os.WriteFile(p.ParentPath, []byte("---\nstatus: "+status+"\n---\n# Record\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func registerCore(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".claude/rules/governance.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func registerScoped(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".claude/rules/governance/retired.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRegister_Pointers(t *testing.T) {
	root := t.TempDir()
	for id, body := range map[string]string{
		"ADR-101": "---\nstatus: superseded-by-ADR-201\n---\n# Retired\n",
		"ADR-102": "---\nstatus: superseded\nsuperseded_by: ADR-202\n---\n# Retired\n",
		"ADR-103": "# Retired\n\n**Status:** Superseded by ADR-203\n",
	} {
		p := registerPair(t, root, id, "accepted", nil, "MUST NOT leak a retired rejection.")
		if err := os.WriteFile(p.ParentPath, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pairs, err := sidecar.Discover(root, []string{"docs/architecture/decisions"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Merge(root, nil, Options{RetiredPairs: pairs, RecordDirs: registerDirs})
	if err != nil {
		t.Fatal(err)
	}
	core := registerScoped(t, root)
	for n := 1; n <= 3; n++ {
		want := fmt.Sprintf("- ADR-10%d superseded by ADR-20%d; read ADR-20%d. (ref: ADR-10%d)", n, n, n, n)
		if strings.Count(core, want) != 1 {
			t.Errorf("want one %q in %s", want, core)
		}
	}
	if strings.Contains(core, "leak a retired rejection") || strings.Contains(core, "Do not reintroduce") {
		t.Fatal(core)
	}
	start := strings.Index(core, "[edikt:register:start]: #\n")
	end := strings.Index(core, "[edikt:register:end]: #")
	if start < 0 || end <= start {
		t.Fatal("missing Register region")
	}
	body := core[start+len("[edikt:register:start]: #\n") : end]
	if !strings.Contains(core, "[edikt:register:sha256]: # "+render.RegionSHA(body)) {
		t.Fatal("Register hash does not match its emitted bytes")
	}
	if strings.Contains(registerCore(t, root), "superseded by") || strings.Contains(registerCore(t, root), "[edikt:register:") {
		t.Fatal("pointer register reached ambient core")
	}
	for _, dir := range registerDirs {
		if !strings.Contains(core, "- "+dir+"/**") {
			t.Fatalf("record directory %q not scoped: %s", dir, core)
		}
	}
	if strings.Contains(core, "Rejected by") {
		t.Fatal("prohibitions entered pointer surface")
	}
	if _, err := ReadCompiledRegister(filepath.Join(root, ".claude/rules/governance/retired.md")); err != nil {
		t.Fatal(err)
	}
}

func TestRegister_RejectedOptions(t *testing.T) {
	for _, status := range []string{"accepted", "Accepted (amends ADR-064; amended by ADR-999)", "Accepted, with amendments"} {
		t.Run(status, func(t *testing.T) {
			root := t.TempDir()
			text := "MUST NOT erase the original reason — it explains the rejection."
			p := registerPair(t, root, "ADR-101", status, nil, text)
			p.Sidecar.SuppressedProhibitions = []string{"MUST NOT deliver a suppressed option."}
			p.Sidecar.Prohibitions = append(p.Sidecar.Prohibitions, sidecar.Prohibition{Text: p.Sidecar.SuppressedProhibitions[0]})
			_, err := Merge(root, []sidecar.Pair{p}, Options{})
			if err != nil {
				t.Fatal(err)
			}
			core := registerCore(t, root)
			if strings.Contains(core, text) || strings.Contains(core, "Rejected by") {
				t.Fatal(core)
			}
			skill, err := os.ReadFile(filepath.Join(root, ".claude/skills/edikt-register/SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(skill), "- "+text+"\n") != 1 || strings.Contains(string(skill), "suppressed option") {
				t.Fatalf("rejected option must appear once in its topic skill: %s", skill)
			}
			if _, err := os.Stat(filepath.Join(root, ".claude/rules/governance/retired.md")); !os.IsNotExist(err) {
				t.Fatalf("no pointers, register must be absent: %v", err)
			}

		})
	}
}

func TestRegister_ScopedStays(t *testing.T) {
	root := t.TempDir()
	p := registerPair(t, root, "ADR-101", "accepted", []string{"src/**"}, "MUST NOT remove scoped protection. (ref: ADR-101)")
	if _, err := Merge(root, []sidecar.Pair{p}, Options{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(registerCore(t, root), "Rejected by") {
		t.Fatal("scoped rejection reached core")
	}
	body, err := os.ReadFile(filepath.Join(root, ".claude/rules/governance/register.md"))
	if err != nil || !strings.Contains(string(body), p.Sidecar.Prohibitions[0].Text) {
		t.Fatalf("scoped prohibition absent: %s %v", body, err)
	}
}

func TestRegister_MissingSuccessorReported(t *testing.T) {
	root := t.TempDir()
	p := registerPair(t, root, "ADR-101", "superseded", nil)
	res, err := Merge(root, nil, Options{RetiredPairs: []sidecar.Pair{p}, RecordDirs: registerDirs})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.RegisterMissingSuccessors, []string{"ADR-101"}) {
		t.Fatalf("missing successor not reported: %+v", res)
	}
	if strings.Contains(registerCore(t, root), "ADR-101 superseded") {
		t.Fatal("successor-less pointer rendered")
	}
}

func TestRegister_BrownfieldIDs(t *testing.T) {
	for _, id := range []string{"0001-old-logging", "logging", "Logging_1", "1"} {
		t.Run(id, func(t *testing.T) {
			root := t.TempDir()
			p := registerPair(t, root, "ADR-101", "superseded-by-0002-new-logging", nil)
			p.ArtifactID = id
			if _, err := Merge(root, nil, Options{RetiredPairs: []sidecar.Pair{p}, RecordDirs: registerDirs}); err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("- %s superseded by 0002-new-logging; read 0002-new-logging. (ref: %s)", id, id)
			if strings.Count(registerScoped(t, root), want) != 1 {
				t.Fatalf("brownfield pointer absent: want %q", want)
			}
		})
	}
}

func TestRegister_UnsafePointerSkippedAndReported(t *testing.T) {
	for _, unsafe := range []string{"bad id", "bad\tid", "bad\nid", `bad"id`, "bad'id", "bad`id", "bad/id", "..", "bad..id", "bad;id", "bad\x00id", "é-id", "-bad", "bad-"} {
		for _, field := range []string{"artifact", "successor"} {
			t.Run(field+"/"+fmt.Sprintf("%q", unsafe), func(t *testing.T) {
				root := t.TempDir()
				p := registerPair(t, root, "ADR-101", "superseded", nil)
				successor := "ADR-201"
				if field == "artifact" {
					p.ArtifactID = unsafe
				} else {
					successor = unsafe
				}
				body := fmt.Sprintf("---\nstatus: superseded\nsuperseded_by: %q\n---\n# Retired\n", successor)
				if err := os.WriteFile(p.ParentPath, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				reg, err := CollectRegister([]sidecar.Pair{p})
				if err != nil {
					t.Fatalf("unsafe pointer stopped collection: %v", err)
				}
				if len(reg.Lines) != 0 || len(reg.Diagnostics) != 1 || !strings.Contains(reg.Diagnostics[0], fmt.Sprintf("%q", unsafe)) {
					t.Fatalf("unsafe pointer was not withheld and reported: %+v", reg)
				}
				if _, err := Merge(root, nil, Options{RetiredPairs: []sidecar.Pair{p}, RecordDirs: registerDirs}); err != nil {
					t.Fatalf("unsafe pointer stopped merge: %v", err)
				}
				if _, err := os.Stat(filepath.Join(root, ".claude/rules/governance/retired.md")); !os.IsNotExist(err) {
					t.Fatal("unsafe pointer reached compiled Register")
				}
			})
		}
	}
}

func TestRegister_StableDiagnosticOrder(t *testing.T) {
	root := t.TempDir()
	unsafe := registerPair(t, root, "ADR-103", "superseded-by-../unsafe", nil)
	badID := registerPair(t, root, "ADR-102", "superseded-by-ADR-202", nil)
	badID.ArtifactID = "unsafe id"
	pairs := []sidecar.Pair{
		unsafe, badID,
		registerPair(t, root, "ADR-101", "superseded", nil),
		registerPair(t, root, "ADR-104", "superseded-by-ADR-204", nil),
	}
	want := []string{
		`"unsafe id" invalid artifact id — no pointer rendered`,
		"ADR-101 superseded without a successor — no pointer rendered",
		`ADR-103 invalid successor "../unsafe" — no pointer rendered`,
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 8 {
		rng.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
		reg, err := CollectRegister(pairs)
		if err != nil || !reflect.DeepEqual(reg.Diagnostics, want) {
			t.Fatalf("diagnostics = %q, want %q; error: %v", reg.Diagnostics, want, err)
		}
		if len(reg.Lines) != 1 || reg.Lines[0] != "- ADR-104 superseded by ADR-204; read ADR-204. (ref: ADR-104)" {
			t.Fatalf("invalid pointer affected valid record: %q", reg.Lines)
		}
	}
}

func TestRegister_AmendmentAndUnacceptedProduceNoEntries(t *testing.T) {
	for _, status := range []string{"proposed", "rejected", "deprecated", "accepted"} {
		t.Run(status, func(t *testing.T) {
			root := t.TempDir()
			p := registerPair(t, root, "ADR-101", status, nil)
			if err := os.WriteFile(p.ParentPath, []byte("---\nstatus: "+status+"\namended_by: ADR-202\n---\n# Record\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			reg, err := CollectRegister([]sidecar.Pair{p})
			if err != nil || len(reg.Lines) != 0 {
				t.Fatalf("amendment became a pointer: %+v %v", reg, err)
			}
			if status != "accepted" {
				p.Sidecar.Prohibitions = []sidecar.Prohibition{{Text: "MUST NOT deliver an unaccepted rejection."}}
				reg, err = CollectRegister([]sidecar.Pair{p})
				if err != nil || len(reg.Lines) != 0 {
					t.Fatalf("unaccepted rejection rendered: %+v %v", reg, err)
				}
			}
		})
	}
}

func TestRegister_IntegrityBeforeOverwrite(t *testing.T) {
	for _, fault := range []string{"body", "missing hash", "duplicate start", "missing end", "missing region"} {
		t.Run(fault, func(t *testing.T) {
			root := t.TempDir()
			p := registerPair(t, root, "ADR-101", "superseded-by-ADR-201", nil)
			if _, err := Merge(root, nil, Options{RetiredPairs: []sidecar.Pair{p}, RecordDirs: registerDirs}); err != nil {
				t.Fatal(err)
			}
			body := registerScoped(t, root)
			switch fault {
			case "body":
				body = strings.Replace(body, "read ADR-201", "read ADR-999", 1)
			case "missing hash":
				body = strings.Replace(body, "[edikt:register:sha256]", "[removed]", 1)
			case "duplicate start":
				body = strings.Replace(body, "[edikt:register:start]: #", "[edikt:register:start]: #\n[edikt:register:start]: #", 1)
			case "missing end":
				body = strings.Replace(body, "[edikt:register:end]: #", "", 1)
			case "missing region":
				body = "---\npaths: [records/**]\n---\n"
			}
			path := filepath.Join(root, ".claude/rules/governance/retired.md")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Merge(root, nil, Options{}); err == nil {
				t.Fatal("tampered Register overwritten")
			}
			if got := registerScoped(t, root); got != body {
				t.Fatal("failed integrity check changed scoped register")
			}
		})
	}
}

func TestRegister_PerEntryScopeAndExistingReference(t *testing.T) {
	root := t.TempDir()
	p := registerPair(t, root, "ADR-101", "accepted", nil, "MUST NOT repeat the reference. (ref: ADR-101)", "MUST NOT promote a scoped entry.")
	p.Sidecar.Prohibitions[1].Paths = []string{"src/**"}
	if _, err := Merge(root, []sidecar.Pair{p}, Options{}); err != nil {
		t.Fatal(err)
	}
	core := registerCore(t, root)
	if strings.Contains(core, "scoped entry") || strings.Contains(core, "(ref: ADR-101) (ref: ADR-101)") {
		t.Fatal(core)
	}
	body, err := os.ReadFile(filepath.Join(root, ".claude/skills/edikt-register/SKILL.md"))
	if err != nil || !strings.Contains(string(body), "MUST NOT promote a scoped entry.") || strings.Count(string(body), "MUST NOT repeat the reference. (ref: ADR-101)") != 1 || strings.Contains(string(body), "(ref: ADR-101) (ref: ADR-101)") {
		t.Fatalf("scoped entry lost: %s %v", body, err)
	}
}

func TestRegister_StableOrder(t *testing.T) {
	root := t.TempDir()
	pairs := []sidecar.Pair{
		registerPair(t, root, "ADR-103", "superseded-by-ADR-203", nil),
		registerPair(t, root, "ADR-101", "superseded-by-ADR-201", nil),
		registerPair(t, root, "ADR-102", "superseded-by-ADR-202", nil),
	}
	if _, err := Merge(root, nil, Options{RetiredPairs: pairs, RecordDirs: registerDirs}); err != nil {
		t.Fatal(err)
	}
	want := registerScoped(t, root)
	rng := rand.New(rand.NewPCG(1, 2))
	for range 8 {
		rng.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
		for i := range pairs {
			rng.Shuffle(len(pairs[i].Sidecar.Prohibitions), func(a, b int) { p := pairs[i].Sidecar.Prohibitions; p[a], p[b] = p[b], p[a] })
		}
		if _, err := Merge(root, nil, Options{RetiredPairs: pairs, RecordDirs: registerDirs}); err != nil {
			t.Fatal(err)
		}
		if got := registerScoped(t, root); got != want {
			t.Fatal("shuffled inputs changed compiled core")
		}
	}
}

func TestRegister_ConservesDeliveredTotal(t *testing.T) {
	root := t.TempDir()
	pairs := []sidecar.Pair{
		registerPair(t, root, "ADR-101", "accepted", nil, "MUST NOT choose the first option. (ref: ADR-101)"),
		registerPair(t, root, "ADR-102", "accepted", []string{"src/**"}, "MUST NOT choose the second option. (ref: ADR-102)"),
		registerPair(t, root, "ADR-103", "accepted", nil, "SHOULD avoid the third option. (ref: ADR-103)"),
	}
	pairs[0].Sidecar.Prohibitions[0].Enforcement = "deny"
	pairs[1].Sidecar.Prohibitions[0].Enforcement = "deny"
	pairs[1].Sidecar.Topic = "scoped"
	// The control renders the same effective rules through the previous topic
	// route. Only record acceptance changes; no text, grade or scope changes.
	for _, p := range pairs {
		if err := os.WriteFile(p.ParentPath, []byte("# No acceptance metadata\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	measure := func() [3]int {
		t.Helper()
		if _, err := Merge(root, pairs, Options{}); err != nil {
			t.Fatal(err)
		}
		var counts [3]int
		for _, p := range pairs {
			type rule struct{ text, grade string }
			var rules []rule
			for _, d := range p.Sidecar.Directives {
				rules = append(rules, rule{d.Text, gradeFor(classFor(p.ArtifactID), false, d.Enforcement)})
			}
			for _, pr := range p.Sidecar.Prohibitions {
				rules = append(rules, rule{pr.Text, gradeFor(classFor(p.ArtifactID), true, pr.Enforcement)})
			}
			for _, pr := range rules {
				n := 0
				for _, base := range []string{".claude/rules", ".claude/skills"} {
					err := filepath.WalkDir(filepath.Join(root, base), func(path string, d os.DirEntry, err error) error {
						if err != nil {
							return err
						}
						if d.IsDir() || !strings.HasSuffix(path, ".md") {
							return nil
						}
						body, err := os.ReadFile(path)
						if err != nil {
							return err
						}
						for _, line := range strings.Split(string(body), "\n") {
							if strings.HasPrefix(line, "- ") && strings.Contains(line, pr.text) {
								n++
							}
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				if n != 1 {
					t.Fatalf("%q delivered %d times", pr.text, n)
				}
				counts[0] += n
				if pr.grade == gradeMust {
					counts[1] += n
				} else {
					counts[2] += n
				}
			}
		}
		return counts
	}
	before := measure()
	for _, p := range pairs {
		if err := os.WriteFile(p.ParentPath, []byte("---\nstatus: accepted\n---\n# Record\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	after := measure()
	for _, p := range pairs {
		if strings.Contains(registerCore(t, root), p.Sidecar.Prohibitions[0].Text) {
			t.Fatal("rejected option escaped its topic")
		}
	}

	if before != after || before[0] != 6 || before[1] != 2 || before[2] != 4 {
		t.Fatalf("delivered/must/advisory: before=%v after=%v", before, after)
	}
}

func TestRegister_UpgradesLegacyCore(t *testing.T) {
	legacy, err := os.ReadFile("../../../../test/fixtures/retired-register/legacy-core.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, tamper := range []bool{false, true} {
		t.Run(fmt.Sprintf("tampered-%t", tamper), func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, ".claude/rules/governance.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			body := string(legacy)
			if tamper {
				body = strings.Replace(body, "read ADR-016", "read ADR-999", 1)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			old := registerPair(t, root, "ADR-013", "superseded-by-ADR-016", nil)
			active := registerPair(t, root, "ADR-101", "accepted", nil, "MUST NOT lose a rejected option.")
			_, err := Merge(root, []sidecar.Pair{active}, Options{RetiredPairs: []sidecar.Pair{old}, RecordDirs: registerDirs})
			if tamper {
				if err == nil || !strings.Contains(err.Error(), "integrity hash mismatch") {
					t.Fatalf("legacy tamper accepted: %v", err)
				}
				if got := registerCore(t, root); got != body {
					t.Fatal("tampered core changed on refusal")
				}
				if _, err := os.Stat(filepath.Join(root, ".claude/skills")); !os.IsNotExist(err) {
					t.Fatal("refusal wrote skill outputs")
				}
				if _, err := os.Stat(filepath.Join(root, ".claude/rules/governance")); !os.IsNotExist(err) {
					t.Fatal("refusal wrote scoped outputs")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			core := registerCore(t, root)
			if strings.Contains(core, "[edikt:register:") || strings.Contains(core, "superseded by") || strings.Contains(core, "Rejected by") {
				t.Fatalf("stale register survived in core: %s", core)
			}
			reg, err := ReadCompiledRegister(filepath.Join(root, ".claude/rules/governance/retired.md"))
			if err != nil || strings.Count(reg, "ADR-013 superseded by ADR-016") != 1 {
				t.Fatalf("scoped pointer: %s %v", reg, err)
			}
			// With no pointers on the next compile, even the scoped file is retired.
			if _, err := Merge(root, []sidecar.Pair{active}, Options{}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, ".claude/rules/governance/retired.md")); !os.IsNotExist(err) {
				t.Fatalf("empty register not removed: %v", err)
			}
		})
	}
}

func TestRegister_RejectsUnsafeRecordDirectories(t *testing.T) {
	for _, dir := range []string{"", ".", "..", "../records", "records/../other", "**", "records/*", "records\npaths: **", "records;command", "/records"} {
		t.Run(fmt.Sprintf("%q", dir), func(t *testing.T) {
			root := t.TempDir()
			p := registerPair(t, root, "ADR-101", "superseded-by-ADR-201", nil)
			if _, err := Merge(root, nil, Options{RetiredPairs: []sidecar.Pair{p}, RecordDirs: []string{dir}}); err == nil {
				t.Fatal("unsafe record glob accepted")
			}
			if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
				t.Fatal("invalid scope wrote output")
			}
		})
	}
}

func TestRegister_TopicNameCollision(t *testing.T) {
	root := t.TempDir()
	p := registerPair(t, root, "ADR-101", "accepted", []string{"src/**"})
	p.Sidecar.Topic = "retired"
	if _, err := Merge(root, []sidecar.Pair{p}, Options{}); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("topic colliding with pointer file accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Fatal("collision wrote output")
	}
}
