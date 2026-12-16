package phaseb

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// Red before the change: skillpackage.go:189 renders the checklist heading.
func TestSkillPackage_NoChecklistSection(t *testing.T) {
	out := RenderSkill(SkillView{Topic: "testing", Verification: []string{"unique verification item"}, Reminders: []string{"inspect failure output"}})
	for _, unwanted := range []string{"## Verification Checklist", "unique verification item"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("skill carries verification %q", unwanted)
		}
	}
	if !strings.Contains(out, "## Before you act\n\n- inspect failure output") {
		t.Fatal("skill lost its non-restating reminder")
	}
}

// Red before the change: merge.go:476/488 gathers reminders without filtering.
// Exercise the threshold, ASCII token sets, reference stripping, same-record
// isolation, and pathless records through both actual delivery surfaces.
func TestReminder_RestatingDropped(t *testing.T) {
	for _, mode := range []string{"scoped", "pathless-in-file-topic", "skill-only"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			pair := mkPair(t, root, "ADR-001-test", "testing", []sidecar.Directive{{Text: "alpha beta gamma delta"}})
			other := mkPair(t, root, "ADR-002-test", "testing", []sidecar.Directive{{Text: "keep other record distinct"}})
			if mode != "scoped" {
				pair.Sidecar.Paths = nil
			}
			if mode == "pathless-in-file-topic" {
				pair.ArtifactID = "INV-001"
				pair.Kind = "invariant"
			}
			if mode == "skill-only" {
				other.Sidecar.Paths = nil
			}
			dropped := []string{"alpha beta", "ALPHA beta gamma (ref: unique suffix)", "alpha alpha beta-beta (ref: unique suffix)", "alpha beta (ref: unique suffix)\u00a0\x1c"}
			kept := []string{"alpha beta epsilon", "keep other record distinct", "!!! (ref: nothing)"}
			pair.Sidecar.Reminders = append(append([]string{}, dropped...), kept...)
			original := append([]string{}, pair.Sidecar.Reminders...)
			if _, err := Merge(root, []sidecar.Pair{pair, other}, Options{}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, ".claude", "rules", "governance", "testing.md")
			heading := "## Reminders\n"
			if mode == "skill-only" {
				path = filepath.Join(root, ".claude", "skills", "edikt-testing", "SKILL.md")
				heading = "## Before you act\n"
			}
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			_, reminders, ok := strings.Cut(string(body), heading)
			if !ok {
				t.Fatalf("missing reminder section in %s", path)
			}
			lines := strings.Split(reminders, "\n")
			for _, reminder := range dropped {
				for _, line := range lines {
					if line == "- "+reminder {
						t.Errorf("restating reminder retained: %q", reminder)
					}
				}
			}
			for _, reminder := range kept {
				if !strings.Contains(reminders, "- "+reminder+"\n") {
					t.Errorf("non-restating reminder dropped: %q", reminder)
				}
			}
			if !reflect.DeepEqual(pair.Sidecar.Reminders, original) {
				t.Fatal("merge mutated the source reminders")
			}
		})
	}
}

// Python's reference tokenizer yields these token sets; whitespace and
// dotted-I cases distinguish its behavior from Go's default regexp/casing.
func TestReminder_Tokenizer(t *testing.T) {
	for _, tc := range []struct {
		text string
		want map[string]struct{}
	}{
		{"İHTTP K (REF: ignored)\u2003\x1f", map[string]struct{}{"i": {}, "http": {}, "k": {}}},
		{"ALPHA alpha-beta_42", map[string]struct{}{"alpha": {}, "beta": {}, "42": {}}},
		{"!!! (ref: ignored)", map[string]struct{}{}},
		{"alpha (ref: retained) after", map[string]struct{}{"alpha": {}, "ref": {}, "retained": {}, "after": {}}},
	} {
		if got := reminderTokens(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("tokens(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
	record := &sidecar.Sidecar{Directives: []sidecar.Directive{{Text: "!!!"}}, Reminders: []string{"???"}}
	if got := writerReminders(record); !reflect.DeepEqual(got, record.Reminders) {
		t.Fatal("empty token unions must score zero and keep the reminder")
	}
}
