package reextract

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/diktahq/edikt/tools/edikt/internal/phasea"
)

func TestReextract_PlanCarriesRetranslate(t *testing.T) {
	root := newCorpus(t, 2)
	out, err := Run(baseOpts(root))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(phasea.PlanFilePath(root, out.PlanID))
	if err != nil {
		t.Fatal(err)
	}
	var plan phasea.DispatchPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 2 || plan.SchemaVersion != 4 {
		t.Fatalf("plan: %+v", plan)
	}
	for _, item := range plan.Items {
		if !item.Retranslate {
			t.Fatalf("%s is not a retranslation", item.ItemID)
		}
	}
}
