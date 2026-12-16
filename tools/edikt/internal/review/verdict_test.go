package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func schema(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../../../../templates/agents/review-verdict.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSchemaKeywordSubset(t *testing.T) {
	isolate(t)
	var walk func(map[string]any, bool)
	walk = func(s map[string]any, root bool) {
		for k, v := range s {
			if !slices.Contains([]string{"type", "enum", "required", "additionalProperties", "properties", "items", "description"}, k) && !(root && slices.Contains([]string{"$schema", "$id", "title"}, k)) {
				t.Errorf("keyword %s", k)
			}
			if k == "properties" {
				for _, child := range v.(map[string]any) {
					walk(child.(map[string]any), false)
				}
			}
			if k == "items" {
				walk(v.(map[string]any), false)
			}
		}
	}
	walk(schema(t), true)
	spec, err := os.ReadFile("../../../../docs/product/specs/SPEC-028-the-reviewer-sends-the-agent-back/review-verdict.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(spec), " (INV-011, INV-013)", "")
	want = strings.ReplaceAll(want, "for example INV-008 or ADR-083", "for example INV-942 or ADR-942")
	got, err := os.ReadFile("../../../../templates/agents/review-verdict.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("schema differs beyond permitted description edits")
	}
}

func validVerdict() map[string]any {
	return map[string]any{"run_id": "run-1", "status": "findings", "reason": nil, "parts_read": []any{"nonce-1"}, "records_opened_from_index": []any{}, "findings": []any{map[string]any{"record": "INV-942", "sentence": "S12", "class": "violation", "where": map[string]any{"file": "src/a.go", "line_range": "2-3"}, "problem": "problem", "fix": "fix"}}, "resolutions": []any{}, "summary": "summary"}
}

func TestRecordLineRangeJSON(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		code  int
	}{
		{"array", []int{1, 1}, 21},
		{"number", 1, 21},
		{"single line", "1", 20},
		{"inclusive span", "1-1", 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := sessionRepo(t, "")
			svc := Service{GovernanceRoot: root}
			if got := svc.Prepare(Request{}); got.Code != 10 {
				t.Fatal(got)
			}
			sessionVerdict(t, root, loadSession(t, root), "findings")
			data, err := os.ReadFile(filepath.Join(root, ".edikt/state/review/run/local/verdict.json"))
			if err != nil {
				t.Fatal(err)
			}
			var verdict map[string]any
			if err := json.Unmarshal(data, &verdict); err != nil {
				t.Fatal(err)
			}
			verdict["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = tc.value
			data, err = json.Marshal(verdict)
			if err != nil {
				t.Fatal(err)
			}
			got := svc.RecordData("local", "", data, nil)
			if got.Code != tc.code {
				t.Fatalf("record line_range %v: %+v; want exit %d", tc.value, got, tc.code)
			}
			if tc.code == 21 && (got.Outcome != "not-reviewed" || !strings.Contains(got.Text, "line_range")) {
				t.Fatalf("malformed line_range did not report not-reviewed with its cause: %+v", got)
			}
		})
	}
}

// Mutation checked: accepting S.* failed sentence while valid stayed green.
// Restored afterward.
func TestValidateVerdict(t *testing.T) {
	isolate(t)
	tests := []struct {
		name, rule string
		mutate     func(map[string]any)
	}{
		{"valid", "", func(v map[string]any) {}},
		{"clean handed", "", func(v map[string]any) { v["status"] = "clean"; v["findings"] = []any{} }},
		{"clean nothing handed", "parts_read", func(v map[string]any) { v["status"] = "clean"; v["findings"] = []any{}; v["parts_read"] = []any{} }},
		{"findings empty", "findings", func(v map[string]any) { v["findings"] = []any{} }},
		{"no reason", "reason", func(v map[string]any) { v["status"] = "not_reviewed"; v["findings"] = []any{} }},
		{"empty reason", "reason", func(v map[string]any) {
			v["status"] = "not_reviewed"
			v["findings"] = []any{}
			v["reason"] = " \u0001 "
		}},
		{"force", "unknown field", func(v map[string]any) { v["findings"].([]any)[0].(map[string]any)["force"] = "must" }},
		{"rule_id", "unknown field", func(v map[string]any) { v["findings"].([]any)[0].(map[string]any)["rule_id"] = "R1" }},
		{"status enum", "status", func(v map[string]any) { v["status"] = "pass" }},
		{"class enum", "class", func(v map[string]any) { v["findings"].([]any)[0].(map[string]any)["class"] = "warning" }},
		{"resolution enum", "state", func(v map[string]any) { v["resolutions"] = []any{map[string]any{"finding_id": "F1", "state": "gone"}} }},
		{"sentence", "sentence", func(v map[string]any) { v["findings"].([]any)[0].(map[string]any)["sentence"] = "S-1" }},
		{"record", "record", func(v map[string]any) { v["findings"].([]any)[0].(map[string]any)["record"] = "oops/escape" }},
		{"range", "line_range", func(v map[string]any) {
			v["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = "3-2"
		}},
		{"range syntax", "line_range", func(v map[string]any) {
			v["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = "-1"
		}},
		{"range array", "line_range", func(v map[string]any) {
			v["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = []int{1, 1}
		}},
		{"range number", "line_range", func(v map[string]any) {
			v["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = 1
		}},
		{"range single line", "", func(v map[string]any) {
			v["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = "1"
		}},
		{"range inclusive span", "", func(v map[string]any) {
			v["findings"].([]any)[0].(map[string]any)["where"].(map[string]any)["line_range"] = "1-1"
		}},
		{"fence", "fence", func(v map[string]any) { v["summary"] = "```bad" }},
		{"cap", "summary", func(v map[string]any) { v["summary"] = strings.Repeat("x", MaxSummaryBytes+1) }},
		{"null parts", "parts_read", func(v map[string]any) { v["parts_read"] = nil }},
		{"empty run", "run_id", func(v map[string]any) { v["run_id"] = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := validVerdict()
			tt.mutate(v)
			b, _ := json.Marshal(v)
			got := DecodeVerdict(b)
			if tt.rule == "" {
				if got.Status != v["status"] {
					t.Fatalf("valid rejected: %+v", got)
				}
			} else if got.Status != "not_reviewed" || got.Reason == nil || !strings.Contains(*got.Reason, tt.rule) {
				t.Fatalf("want rejection naming %s: %+v", tt.rule, got)
			}
		})
	}
	for _, b := range []string{"", "not json", "null", "{}", "[]"} {
		got := DecodeVerdict([]byte(b))
		if got.Status != "not_reviewed" || got.Reason == nil || *got.Reason == "" {
			t.Fatalf("accepted %q: %+v", b, got)
		}
	}
	b, _ := json.Marshal(validVerdict())
	if got := DecodeVerdict(append(b, b...)); got.Status != "not_reviewed" {
		t.Fatal("accepted trailing JSON")
	}
	v := validVerdict()
	v["summary"] = "a\u0001b\nc"
	b, _ = json.Marshal(v)
	if got := DecodeVerdict(b); got.Summary != "abc" {
		t.Fatalf("controls not stripped: %q", got.Summary)
	}
	// Compare every struct field to schema properties and required keys in both directions,
	// and exercise absence of every required field at every object depth.
	var parity func(reflect.Type, map[string]any, func(map[string]any) map[string]any)
	parity = func(typ reflect.Type, s map[string]any, loc func(map[string]any) map[string]any) {
		props := s["properties"].(map[string]any)
		req := s["required"].([]any)
		if typ.NumField() != len(props) || len(req) != len(props) {
			t.Fatalf("parity %s", typ)
		}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			key := f.Tag.Get("json")
			child, ok := props[key].(map[string]any)
			if !ok || !slices.Contains(req, any(key)) {
				t.Fatalf("field parity %s.%s", typ, key)
			}
			v := validVerdict()
			delete(loc(v), key)
			b, _ := json.Marshal(v)
			got := DecodeVerdict(b)
			if got.Status != "not_reviewed" || got.Reason == nil || !strings.Contains(*got.Reason, key) {
				t.Fatalf("absent %s accepted: %+v", key, got)
			}
			switch f.Type.Kind() {
			case reflect.Struct:
				parity(f.Type, child, func(v map[string]any) map[string]any { return loc(v)[key].(map[string]any) })
			case reflect.Slice:
				if f.Type.Elem().Kind() == reflect.Struct {
					parity(f.Type.Elem(), child["items"].(map[string]any), func(v map[string]any) map[string]any {
						if key == "resolutions" {
							v[key] = []any{map[string]any{"finding_id": "F1", "state": "fixed"}}
						}
						return loc(v)[key].([]any)[0].(map[string]any)
					})
				}
			}
		}
	}
	parity(reflect.TypeOf(Verdict{}), schema(t), func(v map[string]any) map[string]any { return v })
}
