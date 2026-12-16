package phasea

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func retranslateFixture(t *testing.T, body string, before *sidecar.Sidecar) *verifyFixture {
	t.Helper()
	f := mergeFixture(t, body, before)
	f.plan.Items[0].Retranslate = true
	raw, err := json.Marshal(f.plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(PlanFilePath(f.root, f.planID), raw, 0644); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestRestoreMerge_Retranslate(t *testing.T) {
	for _, identical := range []bool{false, true} {
		t.Run(map[bool]string{false: "changed", true: "identical"}[identical], func(t *testing.T) {
			d := mergeRule("Every worker MUST stop. (ref: ADR-900)", "Every worker MUST stop.")
			d.Verify, d.VerifyKind, d.HumanApprovedAt = "test -f README.md", "structural", "2026-10-01T00:00:00Z"
			d.Paths, d.Enforcement, d.ActorScope = []string{"src/**"}, "deny", true
			d.Intent, d.FalsifyingObservation = "Keep workers safe.", "Workers continue."
			d.PositiveFixturePath, d.NegativeFixturePath = "test/positive.sh", "test/negative.sh"
			snap := mergeSnapshot(d, mergeRule("Kept context. (ref: ADR-900)", "Workers exist."))
			f := retranslateFixture(t, "## Context\nEvery worker MUST stop.\nWorkers exist.", snap)
			text := d.Text
			if !identical {
				text = "Workers MUST NOT stop. (ref: ADR-900)"
			}
			mergeDraft(t, f, []sidecar.Directive{mergeRule(text, "Every worker MUST stop.")})
			r := f.restore(t)
			if len(r.Quarantined) > 0 {
				t.Fatal(r.Message)
			}
			got := merged(t, f)
			if len(got.Directives) != 2 || got.Directives[0].ID != snap.Directives[0].ID || got.Directives[0].Text != text || got.NextRuleSeq != snap.NextRuleSeq {
				t.Fatalf("identity/wording: %+v", got)
			}
			pins := got.Directives[0]
			if identical {
				if pins.Verify != d.Verify || pins.HumanApprovedAt != d.HumanApprovedAt || len(pins.Paths) != 1 || !pins.ActorScope {
					t.Fatal("identical text lost pins")
				}
			} else {
				if pins.Verify != "" || pins.VerifyKind != "" || pins.HumanApprovedAt != "" || len(pins.Paths) > 0 || pins.Enforcement != "" || pins.ActorScope || pins.PositiveFixturePath != "" || pins.NegativeFixturePath != "" {
					t.Fatalf("changed text kept pins: %+v", pins)
				}
				for _, field := range []string{"verify=", "verify_kind=", "human_approved_at=", "paths=", "enforcement=", "actor_scope=", "positive_fixture_path=", "negative_fixture_path="} {
					if !strings.Contains(r.Message, "dropped pin ADR-900.R1: "+field) {
						t.Errorf("missing dropped %s: %s", field, r.Message)
					}
				}
			}
			if !strings.Contains(r.Message, "not-modal ADR-900.R2") || got.Directives[1].Text != snap.Directives[1].Text {
				t.Fatalf("unpaired rule: %s", r.Message)
			}
			requireMergedOK(t, f)
		})
	}
}

func TestRestoreMerge_RetranslatePairsOneToOne(t *testing.T) {
	t.Run("two rules on one line", func(t *testing.T) {
		snap := mergeSnapshot(mergeRule("Old first. (ref: ADR-900)", "First MUST hold."), mergeRule("Old second. (ref: ADR-900)", "Second MUST hold."))
		f := retranslateFixture(t, "First MUST hold. Second MUST hold.", snap)
		mergeDraft(t, f, []sidecar.Directive{mergeRule("New second. (ref: ADR-900)", "Second MUST hold."), mergeRule("New first. (ref: ADR-900)", "First MUST hold.")})
		r := f.restore(t)
		got := merged(t, f)
		if len(r.Quarantined) > 0 || len(got.Directives) != 2 || got.Directives[0].Text != "New first. (ref: ADR-900)" || got.Directives[1].Text != "New second. (ref: ADR-900)" {
			t.Fatalf("wrong pairing: %+v; %s", got, r.Message)
		}
		requireMergedOK(t, f)
	})
	for _, manyDrafts := range []bool{false, true} {
		t.Run(map[bool]string{false: "draft overlaps two kept", true: "kept overlaps two drafts"}[manyDrafts], func(t *testing.T) {
			snap := mergeSnapshot(mergeRule("Old first. (ref: ADR-900)", "First MUST hold."), mergeRule("Old second. (ref: ADR-900)", "Second MUST hold."))
			ds := []sidecar.Directive{mergeRule("Combined. (ref: ADR-900)", "First MUST hold. Second MUST hold.")}
			if manyDrafts {
				snap = mergeSnapshot(mergeRule("Old combined. (ref: ADR-900)", "First MUST hold. Second MUST hold."))
				ds = []sidecar.Directive{mergeRule("New first. (ref: ADR-900)", "First MUST hold."), mergeRule("New second. (ref: ADR-900)", "Second MUST hold.")}
			}
			f := retranslateFixture(t, "First MUST hold. Second MUST hold.", snap)
			mergeDraft(t, f, ds)
			r := f.restore(t)
			if len(r.Quarantined) != 1 {
				t.Fatalf("ambiguous pairing succeeded: %s", r.Message)
			}
			for _, name := range []string{"ambiguous", "ADR-900.R1"} {
				if !strings.Contains(r.Message, name) {
					t.Errorf("missing %q: %s", name, r.Message)
				}
			}
			if manyDrafts {
				for _, d := range ds {
					if !strings.Contains(r.Message, d.Text) {
						t.Error("draft candidate not named")
					}
				}
			} else if !strings.Contains(r.Message, "ADR-900.R2") {
				t.Fatal("second kept candidate not named")
			}
		})
	}
}

func TestRestoreMerge_PrintsChecks(t *testing.T) {
	snap := mergeSnapshot(mergeRule("Kept wrong MUST NOT hold. (ref: ADR-900)", "Kept MUST hold."))
	f := mergeFixture(t, "## Decision\nKept MUST hold.\nEvery worker MUST stop. Readers SHOULD wait.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Workers MUST NOT stop. (ref: ADR-900)", "Every worker MUST stop.")})
	r := f.restore(t)
	for _, want := range []string{"polarity-flip ADR-900.R2", "dropped-marker ADR-900.R2", "uncovered-modal-line", "Readers SHOULD wait."} {
		if !strings.Contains(r.Message, want) {
			t.Errorf("missing %q: %s", want, r.Message)
		}
	}
	if strings.Contains(r.Message, "polarity-flip ADR-900.R1") {
		t.Fatal("reported an unchanged kept rule")
	}
	if r.ExitCode != ExitRestoreOK {
		t.Fatal(r.Message)
	}
}

func TestRestoreMerge_PrintsChecks_V2Coverage(t *testing.T) {
	snap := mergeSnapshot(mergeRule("Workers MUST stop. (ref: ADR-900)", "Workers MUST stop."))
	snap.SchemaVersion = 2
	snap.NextRuleSeq, snap.NextManualSeq = 0, 0
	snap.Directives[0].ID = ""
	f := mergeFixture(t, "## Decision\nWorkers MUST stop. Readers SHOULD wait.", snap)
	mergeDraft(t, f, []sidecar.Directive{mergeRule("Workers SHALL stop. (ref: ADR-900)", "Workers MUST stop.")})
	r := f.restore(t)
	if r.ExitCode != ExitRestoreOK || !strings.Contains(r.Message, "uncovered-modal-line") || !strings.Contains(r.Message, "Readers SHOULD wait.") {
		t.Fatalf("v2 coverage not reported: %s", r.Message)
	}
}

func TestRestoreMerge_RetranslateProhibition(t *testing.T) {
	for _, identical := range []bool{false, true} {
		t.Run(map[bool]string{false: "changed", true: "identical"}[identical], func(t *testing.T) {
			snap := mergeSnapshot()
			p := sidecar.Prohibition{ID: sidecar.MintRuleID(snap), Text: "Workers MUST NOT stop. (ref: ADR-900)", SourceExcerpts: mergeRule("", "No worker may stop.").Anchors(), Verify: "test -f README.md", VerifyKind: "structural", HumanApprovedAt: "2026-10-01T00:00:00Z"}
			snap.Prohibitions = []sidecar.Prohibition{p}
			f := retranslateFixture(t, "No worker may stop.", snap)
			text := p.Text
			if !identical {
				text = "Workers NEVER stop. (ref: ADR-900)"
			}
			mergeDraft(t, f, nil, sidecar.Prohibition{Text: text, SourceExcerpts: p.Anchors()})
			r := f.restore(t)
			got := merged(t, f)
			if len(r.Quarantined) > 0 || len(got.Prohibitions) != 1 || got.Prohibitions[0].ID != p.ID || got.Prohibitions[0].Text != text || got.NextRuleSeq != 2 {
				t.Fatalf("prohibition: %+v; %s", got, r.Message)
			}
			if identical && got.Prohibitions[0].HumanApprovedAt != p.HumanApprovedAt {
				t.Fatal("identical prohibition lost approval")
			}
			if !identical && (got.Prohibitions[0].HumanApprovedAt != "" || got.Prohibitions[0].Verify != "" || !strings.Contains(r.Message, "dropped pin "+p.ID)) {
				t.Fatalf("changed prohibition pins: %s", r.Message)
			}
			requireMergedOK(t, f)
		})
	}
}
