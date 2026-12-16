package sidecar

import "fmt"

// SourceMissingRuleIDs names every rule requiring source review. Older
// sidecars without identities are named by their record and item position.
func (s *Sidecar) SourceMissingRuleIDs(body string) []string {
	var ids []string
	add := func(id, kind string, index int) {
		if id == "" {
			id = fmt.Sprintf("%s.%s[%d]", recordID(s), kind, index)
		}
		ids = append(ids, id)
	}
	for i, d := range s.Directives {
		if RuleState(d, body) == SourceMissing {
			add(d.ID, "directives", i)
		}
	}
	for i, p := range s.Prohibitions {
		if RuleState(p, body) == SourceMissing {
			add(p.ID, "prohibitions", i)
		}
	}
	return ids
}

// CompileCommand is the per-artifact extraction command for a discovered pair.
func (p Pair) CompileCommand() string {
	kind := "adr"
	switch p.Kind {
	case KindInvariant:
		kind = "invariant"
	case KindGuideline:
		kind = "guideline"
	}
	return fmt.Sprintf("/edikt:%s:compile %s", kind, p.ArtifactID)
}

// HasShiftedQuote detects a located quote outside its recorded range. It does
// not call an unmeasured body clean just because all quotes still exist.
func (s *Sidecar) HasShiftedQuote(body string) bool {
	shifted := func(anchors []SourceExcerpt) bool {
		for _, a := range anchors {
			for _, span := range Locate(a.Quote, body) {
				if span.LineStart != a.LineStart || span.LineEnd != a.LineEnd {
					return true
				}
			}
		}
		return false
	}
	for _, d := range s.Directives {
		if shifted(d.Anchors()) {
			return true
		}
	}
	for _, p := range s.Prohibitions {
		if shifted(p.Anchors()) {
			return true
		}
	}
	return false
}
