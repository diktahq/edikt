package adapter

import (
	"path/filepath"
	"testing"
)

func isolateReviewEnvelope(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "EDIKT_HOME", "EDIKT_ROOT"} {
		t.Setenv(key, home)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
}

func TestReviewEnvelope_Reply(t *testing.T) {
	isolateReviewEnvelope(t)
	got, err := ReviewEnvelope("claude", []byte(`{"result":"{\"run_id\":\"issued\"}","is_error":false,"usage":{}}`))
	if err != nil || string(got) != `{"run_id":"issued"}` {
		t.Fatal(string(got), err)
	}
}
func TestReviewEnvelope_Invalid(t *testing.T) {
	isolateReviewEnvelope(t)
	for _, input := range []string{`garbage`, `{}`, `{"result":""}`, `{"result":"   "}`, `{"result":{}}`, `{"result":"{}","is_error":true}`, `null`} {
		if _, err := ReviewEnvelope("claude", []byte(input)); err == nil {
			t.Fatal(input)
		}
	}
	for _, host := range []string{"bogus", ""} {
		if _, err := ReviewEnvelope(host, []byte(`{"result":"{}"}`)); err == nil {
			t.Fatal(host)
		}
	}
}
