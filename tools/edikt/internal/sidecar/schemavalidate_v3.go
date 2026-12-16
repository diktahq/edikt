package sidecar

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

// govSidecarSchemaV3 mirrors templates/schemas/gov-sidecar.v3.schema.json for the
// same reason the v1 mirror exists: go:embed cannot reach outside the module.
// TestSchemaV3_Fixtures fails the build the moment they diverge.
//
//go:embed schema/gov-sidecar.v3.schema.json
var govSidecarSchemaV3 []byte

var (
	compiledSchemaV3 *jsonschema.Schema
	compileOnceV3    sync.Once
	compileErrV3     error
)

func schemaValidatorV3() (*jsonschema.Schema, error) {
	compileOnceV3.Do(func() {
		var doc any
		if err := json.Unmarshal(govSidecarSchemaV3, &doc); err != nil {
			compileErrV3 = fmt.Errorf("embedded gov-sidecar v3 schema is not valid JSON: %w", err)
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource("gov-sidecar.v3.schema.json", doc); err != nil {
			compileErrV3 = fmt.Errorf("add gov-sidecar v3 schema: %w", err)
			return
		}
		compiledSchemaV3, compileErrV3 = c.Compile("gov-sidecar.v3.schema.json")
	})
	return compiledSchemaV3, compileErrV3
}

// ValidateRawAgainstSchemaV3 checks a document against the embedded v3 contract.
func ValidateRawAgainstSchemaV3(raw []byte) error {
	sch, err := schemaValidatorV3()
	if err != nil {
		return fmt.Errorf("v3 schema validation unavailable: %w", err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("decode for v3 schema validation: %s", formatYAMLError(err))
	}
	j, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("normalise for v3 schema validation: %w", err)
	}
	var norm any
	if err := json.Unmarshal(j, &norm); err != nil {
		return fmt.Errorf("normalise for v3 schema validation: %w", err)
	}
	if err := sch.Validate(norm); err != nil {
		return fmt.Errorf("gov-sidecar v3 schema: %s", formatSchemaErrors(err))
	}
	return nil
}
