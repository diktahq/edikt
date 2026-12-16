package modal

import "testing"

func TestHas_Words(t *testing.T) {
	for _, s := range []string{"MUST NOT emit", "SHALL pass", "REQUIRED", "forbidden", "never", "always", "cannot", "don't", "DON’T", "do\n\t not", "should", "may"} {
		if !Has(s) {
			t.Errorf("Has(%q) = false", s)
		}
	}
	for _, s := range []string{"mayor", "mustard", "requiredness", "ordinary prose", "", "do nothing"} {
		if Has(s) {
			t.Errorf("Has(%q) = true", s)
		}
	}
	want := []string{"must", "shall", "should", "may", "required", "forbidden", "never", "always", "cannot", "don't", "do not"}
	if len(Words) != len(want) {
		t.Fatalf("Words = %v", Words)
	}
	for i := range want {
		if Words[i] != want[i] {
			t.Errorf("Words[%d] = %q", i, Words[i])
		}
	}
}

func TestClass_Force(t *testing.T) {
	for _, tc := range []struct{ sentence, want string }{
		{"MUST NOT", "MUST"}, {"SHALL", "MUST"}, {"REQUIRED", "MUST"},
		{"No hook may emit", "MUST"}, {"NO untrusted hook MAY emit", "MUST"},
		{"may not emit", "MUST"}, {"may\nnot emit", "MUST"}, {"may", "MAY"},
		{"should", "SHOULD"}, {"may and should", "SHOULD"}, {"should and must", "MUST"},
		{"don't", "MUST"}, {"don’t", "MUST"}, {"do\t not", "MUST"},
		{"forbidden", "MUST"}, {"never", "MUST"}, {"always", "MUST"}, {"cannot", "MUST"},
		{"mayor", ""}, {"ordinary prose", ""}, {"", ""},
		{"No hook emits. Other hooks may proceed.", "MAY"},
		{"No hook emits; other hooks may proceed.", "MAY"},
		{"No hook emits, but other hooks may proceed.", "MAY"},
		{"Hooks may proceed, not block.", "MAY"},
	} {
		if got := Class(tc.sentence); got != tc.want {
			t.Errorf("Class(%q) = %q, want %q", tc.sentence, got, tc.want)
		}
	}
}
