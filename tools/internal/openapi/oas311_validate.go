package openapi

import (
	"bytes"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed testdata/oas311-schema.json
var embeddedOAS311Schema []byte

const oas311SchemaID = "https://spec.openapis.org/oas/3.1/schema/2025-02-13"

var compileOAS311Once = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(embeddedOAS311Schema))
	if err != nil {
		return nil, fmt.Errorf("unmarshal embedded OAS 3.1.1 schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(oas311SchemaID, doc); err != nil {
		return nil, fmt.Errorf("add OAS 3.1.1 schema resource: %w", err)
	}
	sch, err := c.Compile(oas311SchemaID)
	if err != nil {
		return nil, fmt.Errorf("compile OAS 3.1.1 schema: %w", err)
	}
	return sch, nil
})

// ValidateOAS311Bytes validates raw JSON bytes offline against the pinned official OAS 3.1.1 meta-schema.
func ValidateOAS311Bytes(raw []byte) error {
	sch, err := compileOAS311Once()
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("unmarshal OpenAPI JSON: %w", err)
	}
	if err := sch.Validate(inst); err != nil {
		return fmt.Errorf("OAS 3.1.1 meta-schema validation failed: %w", err)
	}
	return nil
}

// ValidateNoExternalRefs rejects any non-local $ref, $id, $dynamicRef, or path-traversal
// reference in a projected OpenAPI JSON document while permitting normal Problem Details
// type URIs and prose URLs.
func ValidateNoExternalRefs(raw []byte) error {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return fmt.Errorf("parse OpenAPI JSON for ref check: %w", err)
	}
	return walkNoExternalRefs(root, "")
}

func walkNoExternalRefs(v any, jsonPath string) error {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			childPath := jsonPath + "." + k
			switch k {
			case "$ref", "$dynamicRef":
				s, ok := val.(string)
				if !ok {
					return fmt.Errorf("%s must be a string", childPath)
				}
				if !strings.HasPrefix(s, "#/") || strings.Contains(s, "..") {
					return fmt.Errorf("forbidden external or non-local %s %q at %s", k, s, childPath)
				}
			case "$id":
				return fmt.Errorf("forbidden $id keyword at %s", childPath)
			}
			if err := walkNoExternalRefs(val, childPath); err != nil {
				return err
			}
		}
	case []any:
		for i, elem := range x {
			if err := walkNoExternalRefs(elem, fmt.Sprintf("%s[%d]", jsonPath, i)); err != nil {
				return err
			}
		}
	}
	return nil
}
