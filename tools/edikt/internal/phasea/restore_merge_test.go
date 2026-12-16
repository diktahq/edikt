package phasea

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/migrate"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func mergeRule(text string, quotes ...string) sidecar.Directive {
	d := sidecar.Directive{Text: text}
	for _, q := range quotes {
		d.SourceExcerpts = append(d.SourceExcerpts, sidecar.SourceExcerpt{LineStart: 999, LineEnd: 1000, Quote: q})
	}
	return d
}

func mergeSnapshot(ds ...sidecar.Directive) *sidecar.Sidecar {
	s := &sidecar.Sidecar{SchemaVersion: 3, NextRuleSeq: 1, NextManualSeq: 1,
		Topic: "testing", Path: "docs/architecture/decisions/ADR-900-test.md"}
	for _, d := range ds {
		d.ID = sidecar.MintRuleID(s)
		s.Directives = append(s.Directives, d)
	}
	return s
}

func mergeFixture(t *testing.T, body string, before *sidecar.Sidecar) *verifyFixture {
	t.Helper()
	root := t.TempDir()
	isolate(t)
	writeExtractorAgent(t, root, 3)
	md := writeADR(t, root, "ADR-900", body)
	sc := sidecarPathFor(md)
	if before != nil {
		writeMarshalledSidecar(t, sc, before)
	}
	p, err := Plan(PlanOptions{ProjectRoot: root, Artifact: md, Bootstrap: before == nil})
	if err != nil || p.Plan == nil || len(p.Plan.Items) != 1 {
		t.Fatalf("plan: %+v, %v", p, err)
	}
	return &verifyFixture{root: root, planID: p.Plan.PlanID, plan: p.Plan, mdPath: md, scPath: sc, itemID: p.Plan.Items[0].ItemID}
}

func mergeDraft(t *testing.T, f *verifyFixture, ds []sidecar.Directive, ps ...sidecar.Prohibition) {
	t.Helper()
	writeMarshalledSidecar(t, f.scPath, &sidecar.Sidecar{SchemaVersion: 2, Topic: "testing",
		Path: "docs/architecture/decisions/ADR-900-test.md", Directives: ds, Prohibitions: ps})
}

func merged(t *testing.T, f *verifyFixture) *sidecar.Sidecar {
	t.Helper()
	s, err := sidecar.Load(f.scPath)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func requireMergedOK(t *testing.T, f *verifyFixture) {
	t.Helper()
	if v := f.verify(t); v.ExitCode != ExitVerifyOK {
		t.Fatalf("verify merged output: %s", v.Message)
	}
}

func TestRestoreMerge_CurrentRuleKeepsBytes(t *testing.T) {
	d := mergeRule("Original declarative. (ref: ADR-900)", "The stored sentence.", "Its exception remains.")
	d.Verify, d.VerifyKind, d.HumanApprovedAt = "test -f README.md", "structural", "2026-10-01T00:00:00Z"
	d.Intent, d.FalsifyingObservation = "Keep this intent.", "A changed sentence."
	d.Paths, d.Enforcement, d.ActorScope, d.Carried = []string{"src/**"}, "advisory", true, true
	snap := mergeSnapshot(d)
	snap.ManualDirectives, snap.ManualDirectiveIDs, snap.NextManualSeq = []string{"Manual text."}, []string{"ADR-900.M1"}, 2
	snap.Paths, snap.SuppressedDirectives, snap.SuppressedProhibitions = []string{"src/**"}, []string{d.Text}, []string{"Old prohibition."}
	p := sidecar.Prohibition{ID: sidecar.MintRuleID(snap), Text: "Original rejection. (ref: ADR-900)", DerivedFrom: "Direct calls", SourceExcerpts: mergeRule("", "Direct calls are rejected.").Anchors(), Verify: "test -f README.md", VerifyKind: "structural", HumanApprovedAt: d.HumanApprovedAt}
	snap.Prohibitions = []sidecar.Prohibition{p}
	f := mergeFixture(t, "Inserted paragraph.\n\nThe stored sentence.\nIts exception remains.\nDirect calls are rejected.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Reworded MUST do something. (ref: ADR-900)", "The stored sentence.")}, sidecar.Prohibition{Text: "New rejection. (ref: ADR-900)", SourceExcerpts: p.Anchors()})
	r := f.restore(t)
	if len(r.Quarantined) != 0 {
		t.Fatal(r.Message)
	}
	got := merged(t, f)
	want := snap.Directives[0]
	want.SourceExcerpts = append([]sidecar.SourceExcerpt(nil), want.SourceExcerpts...)
	for i := range want.SourceExcerpts {
		want.SourceExcerpts[i].LineStart = 7 + i
		want.SourceExcerpts[i].LineEnd = 7 + i
	}
	if len(got.Directives) != 1 || !reflect.DeepEqual(got.Directives[0], want) || got.NextRuleSeq != 3 {
		t.Fatalf("kept rule changed or id minted: %+v", got)
	}
	p.SourceExcerpts[0].LineStart, p.SourceExcerpts[0].LineEnd = 9, 9
	if !reflect.DeepEqual(got.Prohibitions, []sidecar.Prohibition{p}) {
		t.Fatalf("prohibition changed: %+v", got.Prohibitions)
	}
	if !reflect.DeepEqual(got.ManualDirectiveIDs, snap.ManualDirectiveIDs) || got.NextManualSeq != 2 || !reflect.DeepEqual(got.Paths, snap.Paths) || !reflect.DeepEqual(got.SuppressedDirectives, snap.SuppressedDirectives) || !reflect.DeepEqual(got.SuppressedProhibitions, snap.SuppressedProhibitions) {
		t.Fatalf("record pins changed: %+v", got)
	}
	requireMergedOK(t, f)
}

func testRetirement(t *testing.T, secondary bool) {
	t.Helper()
	quotes := []string{"Old sentence MUST be followed."}
	body := "New sentence MUST be followed."
	if secondary {
		quotes = []string{"Primary sentence MUST remain.", "An exception that vanished."}
		body = "Primary sentence MUST remain.\nNew sentence MUST be followed."
	}
	d := mergeRule("Old rule. (ref: ADR-900)", quotes...)
	d.Verify, d.VerifyKind, d.HumanApprovedAt = "test -f README.md", "structural", "2026-10-01T00:00:00Z"
	d.Paths, d.Enforcement, d.ActorScope = []string{"src/**"}, "deny", true
	f := mergeFixture(t, body, mergeSnapshot(d))
	ds := []sidecar.Directive{mergeRule("New rule MUST hold. (ref: ADR-900)", "New sentence MUST be followed.")}
	if secondary {
		ds = append(ds, mergeRule("Primary MUST remain. (ref: ADR-900)", "Primary sentence MUST remain."))
	}
	mergeDraft(t, f, ds)
	r := f.restore(t)
	s := merged(t, f)
	if len(s.Directives) != len(ds) || s.Directives[0].ID != "ADR-900.R2" || s.Directives[0].HumanApprovedAt != "" {
		t.Fatalf("retirement/mint: %+v", s)
	}
	for _, text := range []string{"retired ADR-900.R1: sentence no longer found", "verify=", "verify_kind=", "human_approved_at=", "paths=", "enforcement=", "actor_scope="} {
		if !strings.Contains(r.Message, text) {
			t.Errorf("missing %q: %s", text, r.Message)
		}
	}
	if _, err := os.Stat(filepath.Join(f.root, ".edikt/governance-removals.yaml")); !os.IsNotExist(err) {
		t.Fatalf("restore wrote removal authority: %v", err)
	}
	requireMergedOK(t, f)
}

func TestRestoreMerge_EditedSentenceRetires(t *testing.T)         { testRetirement(t, false) }
func TestRestoreMerge_MissingSecondaryAnchorRetires(t *testing.T) { testRetirement(t, true) }

func TestRestoreMerge_MissingSecondaryAnchorPreservesLossGate(t *testing.T) {
	for _, onLoss := range []string{"", "accept"} {
		t.Run("on-loss="+onLoss, func(t *testing.T) {
			d := mergeRule("Primary MUST remain. (ref: ADR-900)", "Primary sentence MUST remain.", "An exception that vanished.")
			d.HumanApprovedAt = "2026-10-01T00:00:00Z"
			f := mergeFixture(t, "Primary sentence MUST remain.\nNew sentence MUST be followed.", mergeSnapshot(d))
			mergeDraft(t, f, []sidecar.Directive{mergeRule("New rule MUST hold. (ref: ADR-900)", "New sentence MUST be followed.")})
			f.restore(t)
			it, out := verifyItem(t, f, onLoss)
			if onLoss == "accept" {
				if it.Status != StatusOK || out.ExitCode != ExitVerifyOK || !strings.Contains(it.Diagnostic, "loss accepted (--on-loss=accept)") {
					t.Fatalf("loss not recorded as accepted: %+v; %s", it, out.Message)
				}
				return
			}
			assertLoss(t, it, out, d.Text)
			if !strings.Contains(it.CorrectionPrompt, "Primary sentence MUST remain.") || out.Receipt.Consumed {
				t.Fatalf("loss needs a correction before consumption: %+v", it)
			}
		})
	}
}

func TestRestoreMerge_LiftedV3KeepsLosslessGate(t *testing.T) {
	const preserved = "Preserved thing MUST hold. (ref: ADR-900)"
	for _, tc := range []struct {
		name, onLoss string
		keep         bool
	}{
		{name: "omitted baseline stays retryable"},
		{name: "preserved baseline passes", keep: true},
		{name: "accepted loss is recorded", onLoss: "accept"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			isolate(t)
			writeExtractorAgent(t, root, 3)
			md := writeADR(t, root, "ADR-900", "Other MUST hold.\nPreserved thing MUST hold.")
			snap := mergeSnapshot()
			snap.MigrationPreserved = &sidecar.MigrationPreserved{Directives: []string{preserved}}
			writeMarshalledSidecar(t, sidecarPathFor(md), snap)
			p, err := Plan(PlanOptions{ProjectRoot: root})
			if err != nil || p.Plan == nil || len(p.Plan.Items) != 1 {
				t.Fatalf("plan: %+v, %v", p, err)
			}
			if p.Plan.Items[0].Reason != ReasonStaleMigrationPreserved {
				t.Fatalf("reason = %q, want %q", p.Plan.Items[0].Reason, ReasonStaleMigrationPreserved)
			}
			f := &verifyFixture{root: root, planID: p.Plan.PlanID, plan: p.Plan, mdPath: md, scPath: sidecarPathFor(md), itemID: p.Plan.Items[0].ItemID}
			ds := []sidecar.Directive{mergeRule("Other MUST hold. (ref: ADR-900)", "Other MUST hold.")}
			if tc.keep {
				ds = append(ds, mergeRule(preserved, "Preserved thing MUST hold."))
			}
			mergeDraft(t, f, ds)
			if r := f.restore(t); len(r.Quarantined) != 0 {
				t.Fatal(r.Message)
			}
			if s := merged(t, f); s.SchemaVersion != 3 || s.MigrationPreserved != nil || len(s.Directives) != len(ds) {
				t.Fatalf("expected restored v3 extraction: %+v", s)
			}
			it, out := verifyItem(t, f, tc.onLoss)
			if !tc.keep && tc.onLoss == "" {
				assertLoss(t, it, out, preserved)
				return
			}
			if it.Status != StatusOK || out.ExitCode != ExitVerifyOK || !out.Receipt.Consumed {
				t.Fatalf("expected successful verification: %+v; %s", it, out.Message)
			}
			if tc.onLoss == "accept" && (!strings.Contains(it.Diagnostic, "loss accepted (--on-loss=accept)") || !strings.Contains(it.Diagnostic, preserved)) {
				t.Fatalf("accepted baseline loss was not recorded: %+v", it)
			}
		})
	}
}

func TestRestoreMerge_OverlapOnAnyAnchorDiscards(t *testing.T) {
	snap := mergeSnapshot(mergeRule("Keep this rule. (ref: ADR-900)", "First MUST hold.", "Second MUST hold."))
	f := mergeFixture(t, "First MUST hold.\nSecond MUST hold.\nThird MUST hold.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Drop draft. (ref: ADR-900)", "Third MUST hold.", "Second MUST hold.")})
	f.restore(t)
	s := merged(t, f)
	if len(s.Directives) != 1 || s.Directives[0].Text != snap.Directives[0].Text || s.NextRuleSeq != 2 {
		t.Fatalf("overlapping draft survived: %+v", s)
	}
}

func TestRestoreMerge_SharedLineEditMinted(t *testing.T) {
	snap := mergeSnapshot(mergeRule("Keep first. (ref: ADR-900)", "First MUST hold."), mergeRule("Retire old. (ref: ADR-900)", "Old MUST hold."))
	f := mergeFixture(t, "First MUST hold. New MUST hold.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("New rule. (ref: ADR-900)", "New MUST hold.")})
	f.restore(t)
	s := merged(t, f)
	if len(s.Directives) != 2 || s.Directives[0].ID != "ADR-900.R1" || s.Directives[1].ID != "ADR-900.R3" || s.Directives[0].Anchors()[0].LineStart != s.Directives[1].Anchors()[0].LineStart {
		t.Fatalf("shared line lost: %+v", s)
	}
}

func TestRestoreMerge_ModalFilter(t *testing.T) {
	for _, tc := range []struct {
		name, body                   string
		quotes                       []string
		keep, prohibition, bootstrap bool
		count                        int
	}{
		{"no word outside Statement/Decision not minted and printed", "Context sentence.", []string{"Context sentence."}, false, false, false, 0},
		{"under Decision minted", "## Decision\nContext sentence.\n### Detail\nNested sentence.\n## Consequences\nOther sentence.", []string{"Context sentence."}, false, false, false, 1},
		{"nested Decision minted", "## Decision\n### Detail\nNested sentence.", []string{"Nested sentence."}, false, false, false, 1},
		{"after Decision not minted", "## Decision\nChosen sentence.\n## Consequences\nOther sentence.", []string{"Other sentence."}, false, false, false, 0},
		{"word only in later anchor minted", "Context sentence.\nIt MUST hold.", []string{"Context sentence.", "It MUST hold."}, false, false, false, 1},
		{"prohibition minted", "Context sentence.", []string{"Context sentence."}, false, true, false, 1},
		{"kept declarative stays", "Context sentence.", []string{"Context sentence."}, true, false, false, 1},
		{"first extraction with no rule prints its zero count", "Context sentence.", []string{"Context sentence."}, false, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var snap *sidecar.Sidecar
			if !tc.bootstrap {
				snap = mergeSnapshot()
				if tc.keep {
					snap = mergeSnapshot(mergeRule("Kept declarative. (ref: ADR-900)", tc.quotes...))
				}
			}
			f := mergeFixture(t, tc.body, snap)
			d := mergeRule("Draft MUST hold. (ref: ADR-900)", tc.quotes...)
			d.Paths, d.Enforcement, d.ActorScope = []string{"injected/**"}, "deny", true
			if tc.prohibition {
				mergeDraft(t, f, nil, sidecar.Prohibition{Text: d.Text, SourceExcerpts: d.Anchors()})
			} else {
				mergeDraft(t, f, []sidecar.Directive{d})
			}
			r := f.restore(t)
			s := merged(t, f)
			if len(s.Directives)+len(s.Prohibitions) != tc.count {
				t.Fatalf("filter: %+v; %s", s, r.Message)
			}
			if tc.count == 0 && (!strings.Contains(r.Message, "not-a-rule (not a rule sentence): "+tc.quotes[0]) || !strings.Contains(r.Message, "ADR-900") || !strings.Contains(r.Message, "0") || !strings.Contains(r.Message, "candidate")) {
				t.Fatalf("missing measured zero: %s", r.Message)
			}
			if tc.count > 0 && s.SchemaVersion != 3 {
				t.Fatal("rules lack binary identities")
			}
			if tc.keep && s.Directives[0].Text != "Kept declarative. (ref: ADR-900)" {
				t.Fatal("kept declarative reworded")
			}
			if tc.count > 0 && !tc.keep && len(s.Directives) > 0 && (len(s.Directives[0].Paths) > 0 || s.Directives[0].Enforcement != "" || s.Directives[0].ActorScope) {
				t.Fatal("minted owner-only fields")
			}
		})
	}
}

func testDraftQuarantine(t *testing.T, quote, body string, approval bool) (*verifyFixture, *VerifyOutcome) {
	t.Helper()
	f := mergeFixture(t, body, mergeSnapshot(mergeRule("Old rule. (ref: ADR-900)", "Old MUST hold.")))
	pin, _ := os.ReadFile(PinSnapshotPath(f.root, f.planID, f.itemID))
	d := mergeRule("Draft MUST hold. (ref: ADR-900)", quote)
	if approval {
		d.HumanApprovedAt = "2026-10-01T00:00:00Z"
	}
	mergeDraft(t, f, []sidecar.Directive{d})
	draft, _ := os.ReadFile(f.scPath)
	r := f.restore(t)
	if len(r.Quarantined) != 1 {
		t.Fatalf("not quarantined: %s", r.Message)
	}
	q, _ := os.ReadFile(QuarantinePath(f.root, f.planID, f.itemID))
	after, _ := os.ReadFile(PinSnapshotPath(f.root, f.planID, f.itemID))
	if !bytes.Equal(q, draft) || !bytes.Equal(after, pin) {
		t.Fatal("quarantine changed draft or pin")
	}
	if _, err := os.Stat(f.scPath); !os.IsNotExist(err) {
		t.Fatal("draft survived in corpus")
	}
	v := f.verify(t)
	it := onlyItem(t, v)
	if v.ExitCode != ExitVerifyIncomplete || it.CorrectionPrompt == "" || IsTerminalStatus(it.Status) {
		t.Fatalf("not retryable: %+v; %s", it, v.Message)
	}
	return f, v
}

func TestRestoreMerge_UnlocatableQuarantines(t *testing.T) {
	_, v := testDraftQuarantine(t, "Missing MUST hold.", "Present MUST hold.", false)
	if !strings.Contains(onlyItem(t, v).CorrectionPrompt, "Missing MUST hold.") {
		t.Fatal("missing quote not named")
	}
}
func TestRestoreMerge_AmbiguousQuarantines(t *testing.T) {
	_, v := testDraftQuarantine(t, "Repeated MUST hold.", "Repeated MUST hold.\n\nRepeated MUST hold.", false)
	if !strings.Contains(onlyItem(t, v).CorrectionPrompt, "longer quote") {
		t.Fatal("ambiguous quarantine gives no remedy")
	}
}
func TestVerify_AmbiguousQuoteCorrectionNamesRanges(t *testing.T) {
	_, v := testDraftQuarantine(t, "Repeated MUST hold.", "Repeated MUST hold.\n\nRepeated MUST hold.", false)
	p := onlyItem(t, v).CorrectionPrompt
	for _, want := range []string{"Repeated MUST hold.", "5-5", "7-7", "longer quote"} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q: %s", want, p)
		}
	}
}
func TestRestoreMerge_DraftApprovalRejected(t *testing.T) {
	_, v := testDraftQuarantine(t, "Present MUST hold.", "Present MUST hold.", true)
	it := onlyItem(t, v)
	if it.DefectAxis != "approval" || !strings.Contains(it.CorrectionPrompt, "remove human_approved_at; only the owner approves") {
		t.Fatalf("approval defect: %+v", it)
	}
}

func TestRestoreMerge_Deterministic(t *testing.T) {
	f := mergeFixture(t, "First MUST hold.\nSecond MUST hold.\nThird MUST hold.", mergeSnapshot(mergeRule("Original. (ref: ADR-900)", "First MUST hold.")))
	ds := []sidecar.Directive{mergeRule("Third. (ref: ADR-900)", "Third MUST hold."), mergeRule("Second. (ref: ADR-900)", "Second MUST hold.")}
	mergeDraft(t, f, ds)
	f.restore(t)
	a, _ := os.ReadFile(f.scPath)
	mergeDraft(t, f, ds)
	f.restore(t)
	b, _ := os.ReadFile(f.scPath)
	if !bytes.Equal(a, b) {
		t.Fatalf("same draft changed bytes:\n%s\n%s", a, b)
	}
	s := merged(t, f)
	if s.SchemaVersion != 3 || len(s.Directives) != 3 || s.Directives[0].ID != "ADR-900.R1" || s.Directives[1].ID != "ADR-900.R2" || s.Directives[1].Text != ds[0].Text {
		t.Fatalf("order: %+v", s)
	}
	f.restore(t)
	c, _ := os.ReadFile(f.scPath)
	if !bytes.Equal(b, c) {
		t.Fatal("restore merged output is not idempotent")
	}
}

func TestRestore_FirstExtractionSchemaFollowsCorpus(t *testing.T) {
	for _, tc := range []struct {
		filename string
		version  int
		id       string
	}{
		{"api-design.md", 3, "GL-api-design.R1"},
		{"GL-001-api-design.md", 3, "GL-001.R1"},
	} {
		t.Run(tc.filename, func(t *testing.T) {
			root := t.TempDir()
			isolate(t)
			writeExtractorAgent(t, root, 3)
			md := writeGuideline(t, root, tc.filename, "# API design\n\nAPIs MUST use explicit errors.\n")
			p, err := Plan(PlanOptions{ProjectRoot: root, Artifact: md, Bootstrap: true})
			if err != nil || p.Plan == nil || len(p.Plan.Items) != 1 {
				t.Fatalf("plan: %+v, %v", p, err)
			}
			f := &verifyFixture{root: root, planID: p.Plan.PlanID, plan: p.Plan, mdPath: md, scPath: sidecarPathFor(md), itemID: p.Plan.Items[0].ItemID}
			d := mergeRule("APIs MUST use explicit errors.", "APIs MUST use explicit errors.")
			d.SourceExcerpts[0].LineStart, d.SourceExcerpts[0].LineEnd = 3, 3
			writeMarshalledSidecar(t, f.scPath, &sidecar.Sidecar{SchemaVersion: 2, Topic: "testing", Path: "docs/guidelines/" + tc.filename, Directives: []sidecar.Directive{d}})
			if r := f.restore(t); len(r.Quarantined) != 0 {
				t.Fatal(r.Message)
			}
			s := merged(t, f)
			if s.SchemaVersion != tc.version || len(s.Directives) != 1 || s.Directives[0].ID != tc.id {
				t.Fatalf("guideline schema/identity: %+v", s)
			}
			requireMergedOK(t, f)
		})
	}
	t.Run("configured v2 sidecar without parent", func(t *testing.T) {
		f := mergeFixture(t, "New MUST hold.", nil)
		path := filepath.Join(filepath.Dir(f.scPath), "ADR-901-orphan.edikt.yaml")
		writeMarshalledSidecar(t, path, &sidecar.Sidecar{SchemaVersion: 2, Topic: "testing", Path: "docs/architecture/decisions/ADR-901-orphan.md", Directives: []sidecar.Directive{mergeRule("Other. (ref: ADR-901)", "Other MUST hold.")}})
		mergeDraft(t, f, []sidecar.Directive{mergeRule("New. (ref: ADR-900)", "New MUST hold.")})
		f.restore(t)
		if s := merged(t, f); s.SchemaVersion != 2 {
			t.Fatalf("v2 sidecar ignored: schema %d", s.SchemaVersion)
		}
	})
	for _, v := range []int{0, 2, 3} {
		t.Run(string(rune('0'+v)), func(t *testing.T) {
			f := mergeFixture(t, "New MUST hold.", nil)
			if v != 0 {
				md := writeADR(t, f.root, "ADR-901", "Other MUST hold.")
				s := mergeSnapshot(mergeRule("Other. (ref: ADR-901)", "Other MUST hold."))
				s.Path = "docs/architecture/decisions/ADR-901-test.md"
				s.Directives[0].ID = "ADR-901.R1"
				s.SchemaVersion = v
				if v == 2 {
					s.NextRuleSeq, s.NextManualSeq = 0, 0
					s.Directives[0].ID = ""
				}
				writeMarshalledSidecar(t, sidecarPathFor(md), s)
			}
			mergeDraft(t, f, []sidecar.Directive{mergeRule("New. (ref: ADR-900)", "New MUST hold.")})
			f.restore(t)
			want := 3
			if v == 2 {
				want = 2
			}
			if s := merged(t, f); s.SchemaVersion != want {
				t.Fatalf("schema=%d want %d", s.SchemaVersion, want)
			}
		})
	}
}

func TestRuleSourceMissing_ResolvedByPerArtifactCompile(t *testing.T) {
	snap := mergeSnapshot(mergeRule("Old rule. (ref: ADR-900)", "It MUST hold."))
	f := mergeFixture(t, "First: It MUST hold.\nSecond: It MUST hold.", snap)
	p, err := Plan(PlanOptions{ProjectRoot: f.root})
	if err != nil || p.ExitCode != ExitNothingToPlan {
		t.Fatalf("ambiguous rule planned: %+v %v", p, err)
	}
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Specific rule. (ref: ADR-900)", "First: It MUST hold.")})
	r := f.restore(t)
	s := merged(t, f)
	if len(s.Directives) != 1 || s.Directives[0].ID != "ADR-900.R2" || sidecar.RuleState(s.Directives[0], "First: It MUST hold.\nSecond: It MUST hold.") != sidecar.Current || !strings.Contains(r.Message, "retired ADR-900.R1") {
		t.Fatalf("source still missing: %+v; %s", s, r.Message)
	}
	requireMergedOK(t, f)
}

func TestRestoreMerge_VerifyChecksManualIdentity(t *testing.T) {
	for _, field := range []string{"identity", "counter"} {
		t.Run(field, func(t *testing.T) {
			snap := mergeSnapshot(mergeRule("Keep original. (ref: ADR-900)", "First MUST hold."))
			snap.ManualDirectives, snap.ManualDirectiveIDs, snap.NextManualSeq = []string{"Owner text."}, []string{"ADR-900.M1"}, 2
			f := mergeFixture(t, "First MUST hold.", snap)
			mergeDraft(t, f, []sidecar.Directive{mergeRule("Draft. (ref: ADR-900)", "First MUST hold.")})
			f.restore(t)
			s := merged(t, f)
			if field == "identity" {
				s.ManualDirectiveIDs[0] = "ADR-900.M9"
			} else {
				s.NextManualSeq = 7
			}
			writeMarshalledSidecar(t, f.scPath, s)
			before, _ := os.ReadFile(f.scPath)
			v := f.verify(t)
			if it := onlyItem(t, v); it.Status != StatusPinsUnrestorable {
				t.Fatalf("changed manual %s passed: %+v", field, it)
			}
			after, _ := os.ReadFile(f.scPath)
			if !bytes.Equal(before, after) {
				t.Fatal("verify wrote record pins")
			}
		})
	}
}

func TestRestoreMerge_TerminalItemKeepsApprovalsOnRetry(t *testing.T) {
	d := mergeRule("Owner rule. (ref: ADR-900)", "First MUST hold.")
	d.HumanApprovedAt = "2026-10-01T00:00:00Z"
	f := mergeFixture(t, "First MUST hold.", mergeSnapshot(d))
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Draft. (ref: ADR-900)", "First MUST hold.")})
	f.restore(t)
	before, _ := os.ReadFile(f.scPath)
	// A sibling is still retryable, so the successful item remains in an
	// open plan while the next restore handles that sibling's new output.
	if err := writeReceipt(f.root, &Receipt{SchemaVersion: SchemaVersionReceipt, PlanID: f.planID,
		Items: []ReceiptItem{{ItemID: f.itemID, Status: StatusOK, Attempts: 1}, {ItemID: "ADR-901", Status: StatusOutputMissing, Attempts: 1}}}); err != nil {
		t.Fatal(err)
	}
	r := f.restore(t)
	after, _ := os.ReadFile(f.scPath)
	if len(r.Quarantined) > 0 || !bytes.Equal(before, after) {
		t.Fatalf("terminal item re-gated as draft: %s", r.Message)
	}
}

func TestRestoreMerge_LiftedAuthoredLists(t *testing.T) {
	for _, version := range []int{2, 3} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			const rule = "A ledger MUST persist. (ref: ADR-900)"
			snap := mergeSnapshot()
			snap.SchemaVersion = version
			snap.NextManualSeq = 8
			if version == 2 {
				snap.NextManualSeq, snap.NextRuleSeq = 0, 0
			}
			legacy := &sidecar.MigrationPreserved{
				Directives:           []string{rule},
				ManualDirectives:     []string{"An owner MUST sign.", "An owner MUST retain the receipt."},
				SuppressedDirectives: []string{rule},
			}
			snap.MigrationPreserved = legacy
			f := mergeFixture(t, "A ledger MUST persist.", snap)
			d := mergeRule(rule, "A ledger MUST persist.")
			d.SourceExcerpts[0].LineStart, d.SourceExcerpts[0].LineEnd = 5, 5
			mergeDraft(t, f, []sidecar.Directive{d})
			if r := f.restore(t); len(r.Quarantined) != 0 {
				t.Fatal(r.Message)
			}
			got := merged(t, f)
			if !reflect.DeepEqual(got.ManualDirectives, legacy.ManualDirectives) || !reflect.DeepEqual(got.SuppressedDirectives, legacy.SuppressedDirectives) {
				t.Fatalf("lifted authored lists lost: %+v", got)
			}
			if version == 3 && (!reflect.DeepEqual(got.ManualDirectiveIDs, []string{"ADR-900.M8", "ADR-900.M9"}) || got.NextManualSeq != 10) {
				t.Fatalf("lifted manual identities: %+v", got)
			}
			requireMergedOK(t, f)
		})
	}
}

func TestRestoreMerge_UpgradeThenRegroup(t *testing.T) {
	root := t.TempDir()
	isolate(t)
	writeExtractorAgent(t, root, 3)
	const first, second, third = "Workers MUST stop.", "Readers MUST wait.", "Workers MUST NOT restart."
	md := writeADR(t, root, "ADR-900", first+" "+second+" "+third)
	path := sidecarPathFor(md)
	d := survDirective(first, 5, first)
	d.Verify, d.VerifyKind, d.HumanApprovedAt = "test -f README.md", "structural", "2026-10-01T00:00:00Z"
	p := survProhibition(third, 5, third)
	p.Verify, p.VerifyKind, p.HumanApprovedAt = "test -f check.md", "structural", "2026-10-02T00:00:00Z"
	old := &sidecar.Sidecar{
		SchemaVersion: 2, Topic: "testing", Path: "docs/architecture/decisions/ADR-900-test.md",
		Directives:           []sidecar.Directive{d, survDirective(second, 5, second)},
		Prohibitions:         []sidecar.Prohibition{p},
		ManualDirectives:     []string{"An owner MUST sign.\n  \nA delegate MUST countersign.", "An owner MUST retain the receipt."},
		SuppressedDirectives: []string{second}, SuppressedProhibitions: []string{third},
		Paths: []string{"src/**"},
	}
	old.PathsApproval = &sidecar.PathsApproval{ApprovedAt: d.HumanApprovedAt, GlobsSHA256: sidecar.HashGlobs(old.Paths)}
	writeMarshalledSidecar(t, path, old)
	if report, err := migrate.ToV3(path); err != nil || !report.Changed {
		t.Fatalf("migrate: %+v, %v", report, err)
	}
	out, err := Plan(PlanOptions{ProjectRoot: root, Artifact: md})
	if err != nil || out.Plan == nil || len(out.Plan.Items) != 1 {
		t.Fatalf("plan: %+v, %v", out, err)
	}
	f := &verifyFixture{root: root, planID: out.Plan.PlanID, plan: out.Plan, mdPath: md, scPath: path, itemID: out.Plan.Items[0].ItemID}
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Workers and readers MUST pause.", first+" "+second+" "+third)})
	if r := f.restore(t); len(r.Quarantined) > 0 {
		t.Fatal(r.Message)
	}
	got := merged(t, f)
	old.Directives[0].ID, old.Directives[1].ID, old.Prohibitions[0].ID = "ADR-900.R1", "ADR-900.R2", "ADR-900.R3"
	if !reflect.DeepEqual(got.Directives, old.Directives) || !reflect.DeepEqual(got.Prohibitions, old.Prohibitions) ||
		!reflect.DeepEqual(got.PathsApproval, old.PathsApproval) || !reflect.DeepEqual(got.Paths, old.Paths) ||
		!reflect.DeepEqual(got.SuppressedDirectives, old.SuppressedDirectives) || !reflect.DeepEqual(got.SuppressedProhibitions, old.SuppressedProhibitions) ||
		!reflect.DeepEqual(got.ManualDirectives, old.ManualDirectives) || !reflect.DeepEqual(got.ManualDirectiveIDs, []string{"ADR-900.M1", "ADR-900.M2"}) ||
		got.NextRuleSeq != 4 || got.NextManualSeq != 3 {
		t.Fatalf("upgrade and regroup changed owner state: %+v", got)
	}
	requireMergedOK(t, f)
}

func TestRestoreMerge_ConflictingLiftedLists(t *testing.T) {
	snap := mergeSnapshot()
	snap.ManualDirectives, snap.ManualDirectiveIDs, snap.NextManualSeq = []string{"Owners MUST sign."}, []string{"ADR-900.M1"}, 2
	snap.MigrationPreserved = &sidecar.MigrationPreserved{ManualDirectives: []string{"Owners MUST wait."}}
	f := mergeFixture(t, "A ledger MUST persist.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("A ledger MUST persist.", "A ledger MUST persist.")})
	if r := f.restore(t); len(r.Quarantined) != 1 || !strings.Contains(r.Message, "migration_preserved.manual_directives") {
		t.Fatal(r.Message)
	}
	if v := f.verify(t); v.ExitCode == ExitVerifyOK || v.Receipt.Consumed {
		t.Fatalf("conflicting manual rules consumed: %+v", v)
	}
}

func TestRestoreMerge_SuppressedWordingNeedsOwner(t *testing.T) {
	const quote, original = "Workers MUST stop.", "Every worker MUST stop. (ref: ADR-900)"
	for _, tc := range []string{"directive", "prohibition"} {
		t.Run(tc, func(t *testing.T) {
			d := mergeRule(original, quote)
			snap := mergeSnapshot()
			if tc == "directive" {
				snap = mergeSnapshot(d)
				snap.SuppressedDirectives = []string{original}
			} else {
				snap.Prohibitions = []sidecar.Prohibition{{ID: sidecar.MintRuleID(snap), Text: original, SourceExcerpts: d.Anchors()}}
				snap.SuppressedProhibitions = []string{original}
			}
			f := retranslateFixture(t, quote, snap)
			mergeDraft(t, f, []sidecar.Directive{mergeRule("Workers MUST stop. (ref: ADR-900)", quote)})
			if r := f.restore(t); len(r.Quarantined) != 1 || !strings.Contains(r.Message, "suppressed_"+tc+"s") || !strings.Contains(r.Message, "ADR-900.R1") {
				t.Fatalf("changed wording silently bypassed suppression: %s", r.Message)
			}
			if it, v := verifyItem(t, f, "accept"); it.Status == StatusOK || v.Receipt.Consumed {
				t.Fatalf("accepted a changed suppression: %+v", it)
			}
		})
	}
}

func TestRestoreMerge_VerifyProtectsReceiptTimestamp(t *testing.T) {
	snap := mergeSnapshot(mergeRule("Keep. (ref: ADR-900)", "Workers MUST stop."))
	snap.Paths = []string{"src/**"}
	snap.PathsApproval = &sidecar.PathsApproval{ApprovedAt: "2026-10-01T00:00:00Z", GlobsSHA256: sidecar.HashGlobs(snap.Paths)}
	f := mergeFixture(t, "Workers MUST stop.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Draft. (ref: ADR-900)", "Workers MUST stop.")})
	f.restore(t)
	got := merged(t, f)
	got.PathsApproval.ApprovedAt = "2026-10-02T00:00:00Z"
	writeMarshalledSidecar(t, f.scPath, got)
	if it, v := verifyItem(t, f, "accept"); it.Status != StatusPinsUnrestorable || !strings.Contains(it.Diagnostic, "paths_approval") || v.Receipt.Consumed {
		t.Fatalf("changed receipt accepted: %+v", it)
	}
}
