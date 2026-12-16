package sidecar

import (
	"strings"
	"testing"
)

// Whitespace collapses across list indentation; markdown markers remain literal.

const indentedParentFixture = `# ADR-901 — Indentation is part of the line, not part of the quote

## Decision

- The gate is byte-exact within a frame:
  Body drift reports THAT something changed, never WHAT.
  It cannot distinguish an added MUST from a fixed typo.

> The recorded digest MUST NOT be relocated out of the sidecar,
> because a digest that travels separately is a digest nothing checks.

  - An indented single-line rule MUST verify exactly as it does today.

- A rule with a paragraph break:

  First half of the sentence sits here,

  and the second half sits after a blank line.
`

// acceptedAnchor runs the shipped gate over one anchor and fails loudly with
// the gate's own message, which is the part a reader needs when a legitimate
// quote is refused.
func acceptedAnchor(t *testing.T, a SourceExcerpt) {
	t.Helper()
	v := VerifyAnchors(scWithAnchors(a), indentedParentFixture)
	if v.Anchors != 1 {
		t.Fatalf("examined %d anchors, want 1 — the denominator must reflect what was checked", v.Anchors)
	}
	if !v.OK() {
		for _, f := range v.Faults {
			t.Errorf("a quote the parent contains was rejected: %s", f)
		}
	}
}

// rejectedAnchor asserts the gate refused, and (when wantReason is non-empty)
// that it refused for the stated reason. A rejection for the wrong reason is a
// gate that got the right answer by accident.
func rejectedAnchor(t *testing.T, a SourceExcerpt, wantReason string) {
	t.Helper()
	v := VerifyAnchors(scWithAnchors(a), indentedParentFixture)
	if v.OK() {
		t.Fatal("a quote absent after whitespace normalization was accepted")
	}
	if wantReason != "" && !strings.Contains(v.Faults[0].String(), wantReason) {
		t.Errorf("fault does not name %q as the cause:\n%s", wantReason, v.Faults[0])
	}
}

// TestVerifyAnchors_IndentedMultiline — AC-3.3, clauses 1 and 3: a multi-line
// quote inside a markdown list item verifies, and a single-line quote inside a
// list still verifies exactly as it did before the ruling.
func TestVerifyAnchors_IndentedMultiline(t *testing.T) {
	t.Run("multi line quote inside a list item", func(t *testing.T) {
		// Lines 6-7 carry two spaces of list-item continuation indent; the
		// extractor recorded the sentence without it. This is the exact shape
		// bok hit, and it was RED before D361.
		acceptedAnchor(t, SourceExcerpt{
			LineStart: 6, LineEnd: 7,
			Quote: "Body drift reports THAT something changed, never WHAT.\n" +
				"It cannot distinguish an added MUST from a fixed typo.",
		})
	})

	t.Run("quote spanning a blank line inside a list item", func(t *testing.T) {
		// A blank line carries no gutter. If it counted toward the shared run
		// the frame would collapse to "" and this quote would be refused, so
		// the paragraph-break case is the one that pins blank-line handling.
		acceptedAnchor(t, SourceExcerpt{
			LineStart: 16, LineEnd: 18,
			Quote: "First half of the sentence sits here,\n\n" +
				"and the second half sits after a blank line.",
		})
	})

	t.Run("single line quote inside a list verifies as it does today", func(t *testing.T) {
		q := "An indented single-line rule MUST verify exactly as it does today."
		acceptedAnchor(t, SourceExcerpt{LineStart: 12, LineEnd: 12, Quote: q})

		// "As it does today" is asserted, not asserted-by-implication: raw
		// containment already accepts this, so the frame is inert here and a
		// future change to the frame cannot be what keeps this case green.
		line12 := strings.Split(indentedParentFixture, "\n")[11]
		if !strings.Contains(line12, q) {
			t.Fatalf("fixture drift: line 12 %q no longer contains the single-line quote", line12)
		}
		if got := anchorGutterFrame(line12); got != "  " {
			t.Errorf("frame for line 12 = %q, want %q — the fixture must keep the leading indent this clause is about", got, "  ")
		}
	})
}

// Blockquote markers are literal; whitespace normalization does not remove them.
func TestVerifyAnchors_Blockquote(t *testing.T) {
	t.Run("multi line quote inside a blockquote", func(t *testing.T) {
		rejectedAnchor(t, SourceExcerpt{
			LineStart: 9, LineEnd: 10,
			Quote: "The recorded digest MUST NOT be relocated out of the sidecar,\n" +
				"because a digest that travels separately is a digest nothing checks.",
		}, "quote does not appear in the parent")
	})

	t.Run("quote that kept the blockquote gutter still verifies", func(t *testing.T) {
		// The extractor is not required to strip the gutter — a byte-exact
		// copy of the range is still a byte-exact copy. Stripping the frame
		// from both sides must not break the case that never needed it.
		acceptedAnchor(t, SourceExcerpt{
			LineStart: 9, LineEnd: 10,
			Quote: "> The recorded digest MUST NOT be relocated out of the sidecar,\n" +
				"> because a digest that travels separately is a digest nothing checks.",
		})
	})
}

// TestVerifyAnchors_StillRejectsWrongQuote — AC-3.3, clause 4, and the clause
// the first three are bought with if it is not written. The gate must not be
// loosened into one that accepts a quote the parent does not contain.
func TestVerifyAnchors_StillRejectsWrongQuote(t *testing.T) {
	t.Run("prose absent from the parent at an indented range", func(t *testing.T) {
		rejectedAnchor(t, SourceExcerpt{
			LineStart: 6, LineEnd: 7,
			Quote: "Body drift reports THAT nothing changed, never WHY.\n" +
				"It cannot distinguish a removed MUST from a fixed typo.",
		}, "quote does not appear in the parent")
	})

	t.Run("re wrapped inside a list item", func(t *testing.T) {
		// Joining lines with a space preserves the normalized quote.
		acceptedAnchor(t, SourceExcerpt{
			LineStart: 6, LineEnd: 7,
			Quote: "Body drift reports THAT something changed, never WHAT. " +
				"It cannot distinguish an added MUST from a fixed typo.",
		})
	})

	t.Run("internal whitespace is not gutter", func(t *testing.T) {
		// Interior whitespace also collapses.
		acceptedAnchor(t, SourceExcerpt{
			LineStart: 6, LineEnd: 7,
			Quote: "Body drift reports THAT something  changed, never WHAT.\n" +
				"It cannot distinguish an added MUST from a fixed typo.",
		})
	})

	t.Run("blockquote marker invented on the quote side", func(t *testing.T) {
		// Lines 6-7 are a list item, not a blockquote. Stripping the frame
		// must not let the quote assert a container the parent does not have —
		// which is precisely what a per-line dedent would allow.
		rejectedAnchor(t, SourceExcerpt{
			LineStart: 6, LineEnd: 7,
			Quote: "> Body drift reports THAT something changed, never WHAT.\n" +
				"> It cannot distinguish an added MUST from a fixed typo.",
		}, "quote does not appear in the parent")
	})

	t.Run("real prose recorded at the wrong container", func(t *testing.T) {
		// A unique quote is accepted despite its recorded container.
		acceptedAnchor(t, SourceExcerpt{
			LineStart: 9, LineEnd: 10,
			Quote: "Body drift reports THAT something changed, never WHAT.\n" +
				"It cannot distinguish an added MUST from a fixed typo.",
		})
	})
}

// The legacy gutter helper remains unchanged; the reader normalizes whitespace.
func TestVerifyAnchors_FrameIsCommonNotPerLine(t *testing.T) {
	if got := anchorGutterFrame("- The gate is byte-exact within a frame:\n  Body drift reports THAT something changed, never WHAT."); got != "" {
		t.Errorf("frame = %q, want \"\" — a bullet line and its continuation share no leading gutter", got)
	}
	acceptedAnchor(t, SourceExcerpt{
		LineStart: 5, LineEnd: 7,
		Quote: "The gate is byte-exact within a frame:\n" +
			"Body drift reports THAT something changed, never WHAT.\n" +
			"It cannot distinguish an added MUST from a fixed typo.",
	})
}
