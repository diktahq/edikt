package permits

import (
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"testing"
)

func TestReviewVerbPermitted(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "EDIKT_HOME", "EDIKT_ROOT"} {
		t.Setenv(k, home)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	for _, p := range []string{"tier2-verbs.yaml", filepath.Join("../../../../templates/permits/tier2-verbs.yaml")} {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		var f permitFile
		if e = yaml.Unmarshal(b, &f); e != nil {
			t.Fatal(e)
		}
		n := 0
		for _, v := range f.Verbs {
			if v.Verb == "review" && v.Audience == "user" {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%s: review user rows=%d", p, n)
		}
	}
}
