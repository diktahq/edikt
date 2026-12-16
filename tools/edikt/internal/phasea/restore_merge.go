package phasea

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/pinpreserve"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// firstExtractionVersion reads the pre-dispatch corpus, ignoring extractor
// drafts at planned output paths. Snapshots, when present, are authoritative.
func firstExtractionVersion(root string, plan *DispatchPlan) (int, error) {
	cfg, err := LoadConfig(root)
	if err != nil {
		return 0, err
	}
	planned := map[string]bool{}
	for _, item := range plan.Items {
		planned[filepath.Clean(underRoot(root, item.ExpectedOutput.Path))] = true
		s, err := sidecar.Load(PinSnapshotPath(root, plan.PlanID, item.ItemID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("read pre-dispatch corpus: %w", err)
		}
		if s.SchemaVersion == sidecar.SchemaVersionV2 {
			return sidecar.SchemaVersionV2, nil
		}
	}
	for _, dir := range cfg.Dirs() {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(underRoot(root, dir))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".edikt.yaml") {
				continue
			}
			path := underRoot(root, filepath.Join(dir, entry.Name()))
			if planned[filepath.Clean(path)] {
				continue
			}
			s, err := sidecar.Load(path)
			if err != nil {
				return 0, err
			}
			if s.SchemaVersion == sidecar.SchemaVersionV2 {
				return sidecar.SchemaVersionV2, nil
			}
		}
	}
	return sidecar.SchemaVersionV3, nil
}

func locatedAnchors(anchors []sidecar.SourceExcerpt, body string) ([]sidecar.SourceExcerpt, []sidecar.Span) {
	out := append([]sidecar.SourceExcerpt(nil), anchors...)
	var spans []sidecar.Span
	for i := range out {
		found := sidecar.Locate(out[i].Quote, body)
		if len(found) != 1 {
			// The raw draft gate, or RuleState, already checked this.
			continue
		}
		out[i].LineStart, out[i].LineEnd = found[0].LineStart, found[0].LineEnd
		spans = append(spans, found[0])
	}
	return out, spans
}

func overlapsKept(anchors []sidecar.SourceExcerpt, body string, kept []sidecar.Span) bool {
	_, spans := locatedAnchors(anchors, body)
	for _, a := range spans {
		for _, b := range kept {
			if a.CharStart < b.CharEnd && b.CharStart < a.CharEnd {
				return true
			}
		}
	}
	return false
}

func retiredRule(id string, pins []pinpreserve.PinnedField, notes *[]string) {
	line := "retired " + id + ": sentence no longer found"
	for _, p := range pins {
		line += "; " + p.Field + "=" + p.Value
	}
	*notes = append(*notes, line)
}

// A lifted sidecar stores authored lists under migration_preserved until
// the first extraction. Use only the snapshot as authority, even when the
// extractor copies the lists. This changes the in-memory baseline only.
func projectLiftedLists(before *sidecar.Sidecar) error {
	if before == nil || before.MigrationPreserved == nil {
		return nil
	}
	legacy := before.MigrationPreserved
	if len(legacy.ManualDirectives) > 0 {
		switch {
		case len(before.ManualDirectives) == 0:
			before.ManualDirectives = legacy.ManualDirectives
			if before.SchemaVersion == sidecar.SchemaVersionV3 {
				for range before.ManualDirectives {
					before.ManualDirectiveIDs = append(before.ManualDirectiveIDs, sidecar.MintManualID(before))
				}
			}
		case !slices.Equal(before.ManualDirectives, legacy.ManualDirectives):
			return fmt.Errorf("manual_directives conflict with migration_preserved.manual_directives")
		}
	}
	if len(legacy.SuppressedDirectives) > 0 {
		if len(before.SuppressedDirectives) > 0 && !slices.Equal(before.SuppressedDirectives, legacy.SuppressedDirectives) {
			return fmt.Errorf("suppressed_directives conflict with migration_preserved.suppressed_directives")
		}
		before.SuppressedDirectives = legacy.SuppressedDirectives
	}
	return nil
}

// mergeRules keeps complete current entries and allocates identities only to
// non-overlapping proposals. Extractor fields are explicitly projected: owner
// scope overrides, carried state and approvals cannot enter a minted entry.
func mergeRules(item PlanItem, before, draft *sidecar.Sidecar, body, kind string, notes *[]string) (*pinpreserve.PreserveResult, error) {
	ds, ps := draft.Directives, draft.Prohibitions
	draft.SchemaVersion = sidecar.SchemaVersionV3
	draft.NextRuleSeq, draft.NextManualSeq = 1, 1
	draft.Directives, draft.Prohibitions = nil, nil
	draft.ManualDirectives, draft.ManualDirectiveIDs = nil, nil
	draft.SuppressedDirectives, draft.SuppressedProhibitions = nil, nil
	draft.Paths, draft.PathsApproval = nil, nil
	res := &pinpreserve.PreserveResult{}
	var kept []sidecar.Span
	if before != nil {
		draft.NextRuleSeq, draft.NextManualSeq = before.NextRuleSeq, before.NextManualSeq
		for _, d := range before.Directives {
			if sidecar.RuleState(d, body) != sidecar.Current {
				retiredRule(d.ID, pinpreserve.EntryPins(d), notes)
				continue
			}
			a, spans := locatedAnchors(d.Anchors(), body)
			d.SourceExcerpts = a
			draft.Directives = append(draft.Directives, d)
			kept = append(kept, spans...)
		}
		for _, p := range before.Prohibitions {
			if sidecar.RuleState(p, body) != sidecar.Current {
				retiredRule(p.ID, pinpreserve.ProhibitionPins(p), notes)
				continue
			}
			a, spans := locatedAnchors(p.Anchors(), body)
			p.SourceExcerpts = a
			draft.Prohibitions = append(draft.Prohibitions, p)
			kept = append(kept, spans...)
		}
		res, _, _ = pinpreserve.RestoreRecordPins(item.ItemID, before, draft)
	}
	if item.Retranslate {
		if err := retranslateRules(draft, ds, ps, body, kind, notes); err != nil {
			return nil, err
		}
	}
	minted := 0
	for _, d := range ds {
		if overlapsKept(d.Anchors(), body, kept) {
			continue
		}
		if !sidecar.IsRuleSentence(d, body, kind) {
			quote := ""
			if a := d.Anchors(); len(a) > 0 {
				quote = a[0].Quote
			}
			*notes = append(*notes, "not-a-rule (not a rule sentence): "+quote)
			continue
		}
		a, _ := locatedAnchors(d.Anchors(), body)
		draft.Directives = append(draft.Directives, sidecar.Directive{
			ID: sidecar.MintRuleID(draft), Text: d.Text, SourceExcerpts: a, NeedsReview: d.NeedsReview,
			Verify: d.Verify, VerifyKind: d.VerifyKind, Intent: d.Intent, FalsifyingObservation: d.FalsifyingObservation,
			PositiveFixturePath: d.PositiveFixturePath, NegativeFixturePath: d.NegativeFixturePath,
		})
		minted++
	}
	for _, p := range ps {
		if overlapsKept(p.Anchors(), body, kept) {
			continue
		}
		a, _ := locatedAnchors(p.Anchors(), body)
		draft.Prohibitions = append(draft.Prohibitions, sidecar.Prohibition{
			ID: sidecar.MintRuleID(draft), Text: p.Text, SourceExcerpts: a, NeedsReview: p.NeedsReview, DerivedFrom: p.DerivedFrom,
			Verify: p.Verify, VerifyKind: p.VerifyKind, Intent: p.Intent, FalsifyingObservation: p.FalsifyingObservation,
			PositiveFixturePath: p.PositiveFixturePath, NegativeFixturePath: p.NegativeFixturePath,
		})
		minted++
	}
	if minted == 0 {
		*notes = append(*notes, fmt.Sprintf("%s: 0 rules minted from %d candidate(s)", item.ItemID, len(ds)+len(ps)))
	}
	return res, nil
}

func restoreRuleMerge(root string, item PlanItem, before *sidecar.Sidecar, path, parent string, notes *[]string) (*pinpreserve.PreserveResult, error) {
	draft, err := sidecar.Load(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(parent)
	if err != nil {
		return nil, err
	}
	cfg, err := LoadConfig(root)
	if err != nil {
		return nil, err
	}
	kind := ""
	for i, dir := range cfg.Dirs() {
		rel, e := filepath.Rel(underRoot(root, dir), parent)
		if e == nil && safeRelPath(rel) {
			kind = []string{sidecar.KindADR, sidecar.KindInvariant, sidecar.KindGuideline}[i]
			break
		}
	}
	var mergeNotes []string
	res, err := mergeRules(item, before, draft, string(raw), kind, &mergeNotes)
	if err != nil {
		return nil, err
	}
	if err := draft.Validate(); err != nil {
		return res, err
	}
	encoded, err := sidecar.Marshal(draft)
	if err != nil {
		return res, err
	}
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return res, err
	}

	// Only newly minted and retranslated rules need wording findings. Coverage
	// still sees every anchor in the complete merged record.
	checked := map[string]bool{}
	if before != nil {
		for _, d := range before.Directives {
			checked[d.ID] = true
		}
		for _, p := range before.Prohibitions {
			checked[p.ID] = true
		}
	}
	checkedRules, findingCount := 0, 0
	for _, d := range draft.Directives {
		if !checked[d.ID] || item.Retranslate {
			checkedRules++
		}
	}
	for _, p := range draft.Prohibitions {
		if !checked[p.ID] || item.Retranslate {
			checkedRules++
		}
	}
	for _, f := range sidecar.CheckRules(draft, string(raw)) {
		if f.Class == "no-modal-source" {
			continue
		}
		if f.Class == "uncovered-modal-line" || !checked[f.RuleID] || item.Retranslate {
			mergeNotes = append(mergeNotes, item.ItemID+": "+f.String())
			findingCount += f.Count
		}
	}
	mergeNotes = append(mergeNotes, fmt.Sprintf("%s: checked %d restored rules and record coverage: %d findings", item.ItemID, checkedRules, findingCount))

	res.SidecarRewritten = true
	*notes = append(*notes, mergeNotes...)
	return res, nil
}

// verifyRuleMerge independently proves the complete current entries survived.
// Retired entries are intentionally absent; their pins are reported by restore.
func verifyRuleMerge(before, after *sidecar.Sidecar, body string, allowWording bool) error {
	if after.SchemaVersion != sidecar.SchemaVersionV3 || after.NextRuleSeq < before.NextRuleSeq {
		return fmt.Errorf("merged sidecar lost schema or sequence")
	}
	ds := map[string]sidecar.Directive{}
	ps := map[string]sidecar.Prohibition{}
	for _, d := range after.Directives {
		ds[d.ID] = d
	}
	for _, p := range after.Prohibitions {
		ps[p.ID] = p
	}
	for _, d := range before.Directives {
		if sidecar.RuleState(d, body) != sidecar.Current {
			continue
		}
		d.SourceExcerpts, _ = locatedAnchors(d.Anchors(), body)
		if allowWording {
			if err := checkSuppression(d.ID, d.Text, ds[d.ID].Text, "suppressed_directives", before.SuppressedDirectives); err != nil {
				return err
			}
			if err := verifyRetranslatedDirective(d, ds[d.ID], body); err != nil {
				return err
			}
			continue
		}
		if !reflect.DeepEqual(d, ds[d.ID]) {
			return fmt.Errorf("current rule %s changed or disappeared", d.ID)
		}
	}
	for _, p := range before.Prohibitions {
		if sidecar.RuleState(p, body) != sidecar.Current {
			continue
		}
		p.SourceExcerpts, _ = locatedAnchors(p.Anchors(), body)
		if allowWording {
			if err := checkSuppression(p.ID, p.Text, ps[p.ID].Text, "suppressed_prohibitions", before.SuppressedProhibitions); err != nil {
				return err
			}
			if err := verifyRetranslatedProhibition(p, ps[p.ID], body); err != nil {
				return err
			}
			continue
		}
		if !reflect.DeepEqual(p, ps[p.ID]) {
			return fmt.Errorf("current rule %s changed or disappeared", p.ID)
		}
	}
	if !reflect.DeepEqual(before.ManualDirectiveIDs, after.ManualDirectiveIDs) || before.NextManualSeq != after.NextManualSeq {
		return fmt.Errorf("manual_directives identities or next_manual_seq changed")
	}
	if !reflect.DeepEqual(before.PathsApproval, after.PathsApproval) {
		return fmt.Errorf("paths_approval changed")
	}
	clone := *after
	res, missing, _ := pinpreserve.RestoreRecordPins("", before, &clone)
	missing = append(missing, res.Unrestorable...)
	if len(missing) > 0 {
		var names []string
		for _, pin := range missing {
			names = append(names, pin.Field+"="+pin.Value)
		}
		return fmt.Errorf("record-level pins missing: %s", strings.Join(names, "; "))
	}
	return nil
}

// A v2 snapshot retains its existing pin restore path, but record coverage is
// still measured. No rule identities were minted on that path.
func reportUnmergedCoverage(root string, item PlanItem, notes *[]string) {
	sc, err := sidecar.Load(underRoot(root, item.ExpectedOutput.Path))
	if err != nil {
		*notes = append(*notes, item.ItemID+": wording checks not measured: "+err.Error())
		return
	}
	if sc.SchemaVersion == sidecar.SchemaVersionV3 {
		return
	}
	body, err := os.ReadFile(underRoot(root, item.ArtifactPath))
	if err != nil {
		*notes = append(*notes, item.ItemID+": record coverage not measured: "+err.Error())
		return
	}
	sc.SchemaVersion = sidecar.SchemaVersionV3
	count := 0
	for _, f := range sidecar.CheckRules(sc, string(body)) {
		if f.Class == "uncovered-modal-line" {
			*notes = append(*notes, item.ItemID+": "+f.String())
			count += f.Count
		}
	}
	*notes = append(*notes, fmt.Sprintf("%s: checked record coverage: %d findings (0 rule identities minted)", item.ItemID, count))
}
