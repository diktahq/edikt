package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/phasea"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// A wrapped quote is accepted through the built binary without correction.
func TestPhaseaBlackbox_WrappedQuoteNeedsNoCorrection(t *testing.T) {
	testPhaseaBlackboxQuote(t,
		"The extractor MUST quote the artifact byte-exactly at the recorded range.",
		phasea.StatusOK, "none", phasea.ExitVerifyOK)
}

func TestPhaseaBlackbox_SplicedQuoteCarriesAnchorCorrection(t *testing.T) {
	testPhaseaBlackboxQuote(t,
		"The extractor MUST quote the artifact. It MUST NOT splice two sentences together.",
		phasea.StatusAnchorInvalid, "anchor", phasea.ExitVerifyIncomplete)
}

func testPhaseaBlackboxQuote(t *testing.T, quote, wantStatus, wantAxis string, wantExit int) {
	t.Helper()
	p := &bbProject{root: t.TempDir(), home: t.TempDir()}
	bbWriteExtractorAgent(t, p.root, 11)
	bbWriteConfig(t, p.root, "")
	// Lines 5-7 of the ADR bbWriteADR writes.
	p.adr = bbWriteADR(t, p.root, "ADR-900", "The extractor MUST quote the artifact\nbyte-exactly at the recorded range.\nIt MUST NOT splice two sentences together.")

	id, msg, code := p.planArtifact(t, "--bootstrap")
	if code != 0 || id == "" {
		t.Fatalf("bootstrap plan: exit %d\n%s", code, msg)
	}
	body, err := sidecar.Marshal(&sidecar.Sidecar{
		SchemaVersion: 2,
		Topic:         "testing",
		Path:          "docs/architecture/decisions/" + filepath.Base(p.adr),
		Directives: []sidecar.Directive{{
			Text:           "The extractor MUST quote the artifact byte-exactly. (ref: ADR-900)",
			SourceExcerpts: []sidecar.SourceExcerpt{{LineStart: 5, LineEnd: 7, Quote: quote}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bbSidecarPath(p.adr), body, 0o644); err != nil {
		t.Fatal(err)
	}

	p.mustExit(t, phasea.ExitRestoreOK, "phasea", "restore", "--plan", id)
	out := p.mustExit(t, wantExit, "phasea", "verify", "--plan", id)

	raw, err := os.ReadFile(filepath.Join(p.root, ".edikt", "state", "phasea", id+".receipt.json"))
	if err != nil {
		t.Fatalf("no receipt after verify: %v\n%s", err, out)
	}
	var rec struct {
		Items []struct {
			Status           string `json:"status"`
			DefectAxis       string `json:"defect_axis"`
			CorrectionPrompt string `json:"correction_prompt"`
			AnchorsBroken    int    `json:"anchors_broken"`
			Diagnostic       string `json:"diagnostic"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil || len(rec.Items) != 1 {
		t.Fatalf("receipt: %v %s", err, raw)
	}
	it := rec.Items[0]
	if it.Status != wantStatus || it.DefectAxis != wantAxis {
		t.Fatalf("status/defect_axis = %q/%q, want %s/%s\n%s", it.Status, it.DefectAxis, wantStatus, wantAxis, out)
	}
	if wantStatus == phasea.StatusOK && it.CorrectionPrompt != "" {
		t.Fatalf("valid wrapped quote requested for correction: %s", it.CorrectionPrompt)
	}
	if wantStatus == phasea.StatusAnchorInvalid {
		if it.AnchorsBroken != 1 || !strings.Contains(it.Diagnostic, "quarantined by restore") {
			t.Errorf("anchor fault did not reach receipt from quarantine: %+v", it)
		}
		for _, want := range []string{"CORRECTION PASS", "lines 5-7", "never splice"} {
			if !strings.Contains(it.CorrectionPrompt, want) {
				t.Errorf("correction_prompt omits %q:\n%s", want, it.CorrectionPrompt)
			}
		}
	}
}
