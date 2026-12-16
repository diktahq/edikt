package phasea

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func planV4Schema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	repo := filepath.Join("..", "..", "..", "..")
	name := "phasea-dispatch-plan.v4.schema.json"
	raw, err := os.ReadFile(filepath.Join(repo, "templates/schemas", name))
	if err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(filepath.Join(repo, ".edikt/schemas", name))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, installed) {
		t.Fatal("installed plan contract differs from template")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("plan.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("plan.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func TestPhaseaPlan_V4ContractFixtures(t *testing.T) {
	schema := planV4Schema(t)
	for _, class := range []string{"valid", "invalid"} {
		files, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "test/fixtures/phasea-dispatch-plan", class, "*.json"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no %s fixtures: %v", class, err)
		}
		for _, file := range files {
			t.Run(class+"_"+filepath.Base(file), func(t *testing.T) {
				raw, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
				if err != nil {
					t.Fatal(err)
				}
				err = schema.Validate(doc)
				if (err == nil) != (class == "valid") {
					t.Fatalf("contract: %v", err)
				}
			})
		}
	}
}

func TestPhaseaPlan_Retranslate(t *testing.T) {
	f := mergeFixture(t, "Every worker MUST stop.", mergeSnapshot(mergeRule("Old wording. (ref: ADR-900)", "Every worker MUST stop.")))
	out, err := Plan(PlanOptions{ProjectRoot: f.root, Artifact: f.mdPath, Retranslate: true})
	if err != nil || out.Plan == nil {
		t.Fatalf("plan: %+v %v", out, err)
	}
	if !out.Plan.Items[0].Retranslate || out.Plan.PlanID == f.planID {
		t.Fatal("retranslation missing or collides with ordinary plan")
	}
	raw, err := json.Marshal(out.Plan)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := planV4Schema(t).Validate(doc); err != nil {
		t.Fatal(err)
	}
}

func TestPhaseaPlan_BootstrapV4Contract(t *testing.T) {
	f := mergeFixture(t, "Every worker MUST stop.", nil)
	if !f.plan.Items[0].BootstrapNoPin {
		t.Fatal("bootstrap declaration missing")
	}
	raw, err := json.Marshal(f.plan)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := planV4Schema(t).Validate(doc); err != nil {
		t.Fatal(err)
	}
}
