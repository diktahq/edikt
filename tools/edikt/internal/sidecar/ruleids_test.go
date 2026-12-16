package sidecar

import (
	"bytes"
	"strings"
	"testing"
)

func TestCheckRuleIDs_DuplicateAcrossKinds(t *testing.T) {
	sc := &Sidecar{SchemaVersion: 3, NextRuleSeq: 4, NextManualSeq: 3,
		Directives: []Directive{{ID: "ADR-900.R3"}}, Prohibitions: []Prohibition{{ID: "ADR-900.R3"}},
		ManualDirectiveIDs: []string{"ADR-900.M1", "ADR-900.M1"}}
	findings := CheckRuleIDs(sc)
	if len(findings) != 2 || !strings.Contains(findings[0].String(), "rule-id-duplicate ADR-900.R3") || !strings.Contains(findings[1].String(), "rule-id-duplicate ADR-900.M1") {
		t.Fatalf("findings: %+v", findings)
	}
	sc.SchemaVersion = 2
	if got := CheckRuleIDs(sc); len(got) != 0 {
		t.Fatalf("legacy findings: %+v", got)
	}
}

func TestCheckRuleIDs_StaleCounter(t *testing.T) {
	sc := &Sidecar{SchemaVersion: 3, NextRuleSeq: 2, NextManualSeq: 1,
		Directives: []Directive{{ID: "ADR-900.R8"}}, ManualDirectiveIDs: []string{"ADR-900.M4"}}
	findings := CheckRuleIDs(sc)
	if len(findings) != 2 || !strings.Contains(findings[0].String(), "next_rule_seq") || !strings.Contains(findings[1].String(), "next_manual_seq") {
		t.Fatalf("findings: %+v", findings)
	}
}

func TestCheckRuleIDs_CounterAtMaxIsStale(t *testing.T) {
	for _, manual := range []bool{false, true} {
		sc := &Sidecar{SchemaVersion: 3, NextRuleSeq: 1, NextManualSeq: 1}
		if manual {
			sc.ManualDirectiveIDs = []string{"ADR-900.M7"}
			sc.NextManualSeq = 7
		} else {
			sc.Directives = []Directive{{ID: "ADR-900.R7"}}
			sc.NextRuleSeq = 7
		}
		if len(CheckRuleIDs(sc)) != 1 {
			t.Fatal("counter == max must fail")
		}
		if manual {
			sc.NextManualSeq++
		} else {
			sc.NextRuleSeq++
		}
		if len(CheckRuleIDs(sc)) != 0 {
			t.Fatal("counter == max+1 must pass")
		}
	}
}

func TestCheckRuleIDs_RepairKeepsFirstCopy(t *testing.T) {
	// Prohibitions deliberately precede directives: preserve actual YAML order.
	raw := []byte(`# retained header
schema_version: 3
path: docs/ADR-900-test.md
next_rule_seq: 2 # stale
next_manual_seq: 1
prohibitions:
  - id: 'ADR-900.R3' # first
    text: 'Keep this formatting.'
directives:
  - id: ADR-900.R3 # later
    text: "Keep this too."
  - id: ADR-900.R4
manual_directives:
  - {id: ADR-900.M1, text: first}
  - {id: ADR-900.M1, text: later}
`)
	out, changes, err := RepairRuleIDs(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(string(raw), "next_rule_seq: 2", "next_rule_seq: 6", 1)
	want = strings.Replace(want, "next_manual_seq: 1", "next_manual_seq: 3", 1)
	want = strings.Replace(want, "id: ADR-900.R3 # later", "id: ADR-900.R5 # later", 1)
	want = strings.Replace(want, "id: ADR-900.M1, text: later", "id: ADR-900.M2, text: later", 1)
	if string(out) != want || len(changes) != 2 {
		t.Fatalf("changes %+v\ngot:\n%s\nwant:\n%s", changes, out, want)
	}
	again, changes, err := RepairRuleIDs(out)
	if err != nil || len(changes) != 0 || !bytes.Equal(out, again) {
		t.Fatalf("second repair changed bytes: %+v %v\n%s", changes, err, again)
	}
}
