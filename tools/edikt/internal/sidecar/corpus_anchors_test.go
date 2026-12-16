package sidecar

import (
	"os"
	"strings"
	"testing"
)

// TestCorpusAnchors replays the extraction gate on the independent inventory
// supplied by test/test-corpus-gates.sh. The public module omits that corpus.
func TestCorpusAnchors(t *testing.T) {
	list, ok := os.LookupEnv("EDIKT_TEST_ANCHOR_PARENTS")
	if !ok {
		t.Skip("run test/test-corpus-gates.sh with the live corpus")
	}
	if list == "" {
		t.Fatal("no parents measured")
	}
	parents := strings.Split(list, "\n")
	anchors, faults := 0, 0
	for _, md := range parents {
		sc, err := Load(strings.TrimSuffix(md, ".md") + ".edikt.yaml")
		if err != nil {
			t.Error(err)
			continue
		}
		body, err := os.ReadFile(md)
		if err != nil {
			t.Error(err)
			continue
		}
		v := VerifyAnchors(sc, string(body))
		anchors += v.Anchors
		faults += len(v.Faults)
		for _, f := range v.Faults {
			t.Errorf("%s: %s", md, f.String())
		}
	}
	t.Logf("%d parents, %d anchors, %d faults", len(parents), anchors, faults)
}
