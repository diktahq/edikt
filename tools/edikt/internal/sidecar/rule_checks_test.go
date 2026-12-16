package sidecar

import (
	"os"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCheckRules_Golden(t *testing.T) {
	raw, err := os.ReadFile("testdata/rule_checks_golden.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string   `yaml:"name"`
		Path  string   `yaml:"path"`
		Body  string   `yaml:"body"`
		Text  string   `yaml:"text"`
		Quote string   `yaml:"quote"`
		Want  []string `yaml:"want"`
	}
	if err := yaml.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 10 {
		t.Fatal("golden cases missing")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			sc := &Sidecar{SchemaVersion: 3, Path: tc.Path, Directives: []Directive{{ID: "test.R1", Text: tc.Text, SourceExcerpts: []SourceExcerpt{{Quote: tc.Quote}}}}}
			findings := CheckRules(sc, tc.Body)
			got := []string{}
			for _, f := range findings {
				got = append(got, f.Class)
			}
			want := tc.Want
			if want == nil {
				want = []string{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("classes=%v want %v: %+v", got, want, findings)
			}
		})
	}
}

func TestCheckRules_NoModalCountedPerRecord(t *testing.T) {
	sc := &Sidecar{SchemaVersion: 3, Path: "docs/architecture/decisions/ADR-900-test.md"}
	for range 2 {
		sc.Directives = append(sc.Directives, Directive{Text: "It exists.", SourceExcerpts: []SourceExcerpt{{Quote: "It exists."}}})
	}
	fs := CheckRules(sc, "## Context\nIt exists.")
	if len(fs) != 1 || fs[0].Class != "no-modal-source" || fs[0].Count != 2 || fs[0].RuleID != "" {
		t.Fatalf("not aggregated: %+v", fs)
	}
}
