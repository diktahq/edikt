package phasea

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

func TestTryAutoRepair_V3LeavesRanges(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent.md")
	body := "prefix\nA rule\n MUST hold."
	if err := os.WriteFile(parent, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, quote := range []string{"A rule MUST hold.", "missing quote"} {
		sc := &sidecar.Sidecar{SchemaVersion: 3, Path: parent, NextRuleSeq: 2, NextManualSeq: 1,
			Directives: []sidecar.Directive{{ID: "ADR-900.R1", Text: "rule", SourceExcerpts: []sidecar.SourceExcerpt{{LineStart: 99, LineEnd: 100, Quote: quote}}}}}
		before, err := sidecar.Marshal(sc)
		if err != nil {
			t.Fatal(err)
		}
		out, err := TryAutoRepair(sc, root, parent)
		if err != nil {
			t.Fatal(err)
		}
		after, err := sidecar.Marshal(sc)
		if err != nil {
			t.Fatal(err)
		}
		if out.AnchorsRepaired != 0 || len(out.Repaired) != 0 || !bytes.Equal(before, after) {
			t.Fatalf("v3 repaired: %+v", out)
		}
		if out.StillStale != (quote == "missing quote") {
			t.Fatalf("staleness: %+v", out)
		}
	}
}

func TestClassifyDefects_LocatedReaders(t *testing.T) {
	dir := t.TempDir()
	md := filepath.Join(dir, "parent.md")
	if err := os.WriteFile(md, []byte("prefix\nThe rule\n MUST hold.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sc := filepath.Join(dir, "parent.edikt.yaml")
	writeMarshalledSidecar(t, sc, &sidecar.Sidecar{SchemaVersion: 2, Topic: "testing", Path: "parent.md",
		Directives: []sidecar.Directive{anchoredAt("binding rule", 99, 100, "The rule MUST hold.")}})
	rep := ClassifyDefects(sc, md)
	if rep.Axis != DefectAxisNone || rep.AnchorsValid != 1 || rep.AnchorsBroken != 0 {
		t.Fatalf("located quote: %+v", rep)
	}
	writeMarshalledSidecar(t, sc, &sidecar.Sidecar{SchemaVersion: 2, Topic: "testing", Path: "parent.md",
		Directives: []sidecar.Directive{anchoredAt("binding rule", 99, 100, "The missing rule MUST hold.")}})
	rep = ClassifyDefects(sc, md)
	if rep.Axis != DefectAxisAnchor || rep.AnchorsBroken != 1 {
		t.Fatalf("missing quote: %+v", rep)
	}
	if !strings.Contains(rep.Summary, "not uniquely located") || !strings.Contains(rep.CorrectionPrompt(), "whitespace") || strings.Contains(rep.CorrectionPrompt(), "at the lines it records") {
		t.Fatalf("outdated location diagnostic: %+v\n%s", rep, rep.CorrectionPrompt())
	}
}
