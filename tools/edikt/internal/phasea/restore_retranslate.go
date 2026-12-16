package phasea

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/pinpreserve"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

type translationCandidate struct {
	id, text string
	anchors  []sidecar.SourceExcerpt
}

// Suppressions apply by exact text. Changing the wording can silently
// enable a rejected rule or hide an active one. Neither change is safe to
// infer from an extractor proposal.
func checkSuppression(id, oldText, newText, field string, suppressed []string) error {
	if slices.Contains(suppressed, oldText) != slices.Contains(suppressed, newText) {
		return fmt.Errorf("retranslation of %s changes whether %s applies. Keep the original wording or have the owner review the suppression", id, field)
	}
	return nil
}

func retranslateRules(merged *sidecar.Sidecar, ds []sidecar.Directive, ps []sidecar.Prohibition, body, kind string, notes *[]string) error {
	var kept, drafts []translationCandidate
	for _, d := range merged.Directives {
		kept = append(kept, translationCandidate{d.ID, d.Text, d.Anchors()})
	}
	for _, p := range merged.Prohibitions {
		kept = append(kept, translationCandidate{p.ID, p.Text, p.Anchors()})
	}
	for i, d := range ds {
		drafts = append(drafts, translationCandidate{fmt.Sprintf("draft directive %d (%s)", i+1, d.Text), d.Text, d.Anchors()})
	}
	for i, p := range ps {
		drafts = append(drafts, translationCandidate{fmt.Sprintf("draft prohibition %d (%s)", i+1, p.Text), p.Text, p.Anchors()})
	}
	matches := make([][]int, len(kept))
	reverse := make([][]int, len(drafts))
	for i, k := range kept {
		_, spans := locatedAnchors(k.anchors, body)
		for j, d := range drafts {
			if overlapsKept(d.anchors, body, spans) {
				matches[i] = append(matches[i], j)
				reverse[j] = append(reverse[j], i)
			}
		}
	}
	// Validate the entire graph before changing any rule or emitting pin drops.
	for i, js := range matches {
		if len(js) > 1 {
			names := []string{kept[i].id}
			for _, j := range js {
				names = append(names, drafts[j].id)
			}
			return fmt.Errorf("ambiguous retranslation candidates: %s", strings.Join(names, "; "))
		}
	}
	for j, is := range reverse {
		if len(is) > 1 {
			names := []string{drafts[j].id}
			for _, i := range is {
				names = append(names, kept[i].id)
			}
			return fmt.Errorf("ambiguous retranslation candidates: %s", strings.Join(names, "; "))
		}
	}
	for i, js := range matches {
		if len(js) == 0 {
			if !sidecar.IsRuleSentence(sidecar.Directive{SourceExcerpts: kept[i].anchors}, body, kind) {
				*notes = append(*notes, "not-modal "+kept[i].id)
			}
			continue
		}
		replacement := drafts[js[0]]
		anchors, _ := locatedAnchors(replacement.anchors, body)
		if i < len(merged.Directives) {
			d := &merged.Directives[i]
			if d.Text != replacement.text {
				if err := checkSuppression(d.ID, d.Text, replacement.text, "suppressed_directives", merged.SuppressedDirectives); err != nil {
					return err
				}
				droppedPins(d.ID, pinpreserve.EntryPins(*d), notes)
				d.Verify, d.VerifyKind, d.HumanApprovedAt = "", "", ""
				d.PositiveFixturePath, d.NegativeFixturePath = "", ""
				d.Paths, d.Enforcement, d.ActorScope = nil, "", false
			}
			d.Text, d.SourceExcerpts = replacement.text, anchors
		} else {
			p := &merged.Prohibitions[i-len(merged.Directives)]
			if p.Text != replacement.text {
				if err := checkSuppression(p.ID, p.Text, replacement.text, "suppressed_prohibitions", merged.SuppressedProhibitions); err != nil {
					return err
				}
				droppedPins(p.ID, pinpreserve.ProhibitionPins(*p), notes)
				p.Verify, p.VerifyKind, p.HumanApprovedAt = "", "", ""
				p.PositiveFixturePath, p.NegativeFixturePath = "", ""
				p.Paths, p.Enforcement, p.ActorScope = nil, "", false
			}
			p.Text, p.SourceExcerpts = replacement.text, anchors
		}
	}
	return nil
}

func droppedPins(id string, pins []pinpreserve.PinnedField, notes *[]string) {
	for _, p := range pins {
		*notes = append(*notes, "dropped pin "+id+": "+p.Field+"="+p.Value)
	}
}

// Verification asserts resolved identities, source continuity and pin outcomes;
// it does not reconstruct the pairing graph used by the merge.
func verifyRetranslatedDirective(before, after sidecar.Directive, body string) error {
	_, old := locatedAnchors(before.Anchors(), body)
	if before.ID != after.ID {
		return fmt.Errorf("current rule %s disappeared", before.ID)
	}
	if before.Text == after.Text {
		before.SourceExcerpts = after.SourceExcerpts
		if !reflect.DeepEqual(before, after) {
			return fmt.Errorf("identical rule %s changed fields", before.ID)
		}
	} else if pins := pinpreserve.EntryPins(after); len(pins) > 0 {
		return fmt.Errorf("retranslated rule %s retained pins: %v", before.ID, pins)
	}
	if !overlapsKept(after.Anchors(), body, old) {
		return fmt.Errorf("retranslated rule %s lost its source span", before.ID)
	}
	return nil
}

func verifyRetranslatedProhibition(before, after sidecar.Prohibition, body string) error {
	_, old := locatedAnchors(before.Anchors(), body)
	if before.ID != after.ID {
		return fmt.Errorf("current rule %s disappeared", before.ID)
	}
	if before.Text == after.Text {
		before.SourceExcerpts = after.SourceExcerpts
		if !reflect.DeepEqual(before, after) {
			return fmt.Errorf("identical rule %s changed fields", before.ID)
		}
	} else if pins := pinpreserve.ProhibitionPins(after); len(pins) > 0 {
		return fmt.Errorf("retranslated rule %s retained pins: %v", before.ID, pins)
	}
	if !overlapsKept(after.Anchors(), body, old) {
		return fmt.Errorf("retranslated rule %s lost its source span", before.ID)
	}
	return nil
}
