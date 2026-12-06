package openapi

import (
	"errors"
	"fmt"
	"strings"
)

// ValidateDocument performs fail-closed structural self-checks on a projected OpenAPI 3.1.1 Document.
// It checks operation uniqueness, local-only $ref resolution, OAS 3.1 constraints, and absence of external URIs.
func ValidateDocument(doc Document) error {
	if doc.OpenAPI != OpenAPIVersion {
		return fmt.Errorf("openapi version must be %q, got %q", OpenAPIVersion, doc.OpenAPI)
	}
	if strings.TrimSpace(doc.Info.Title) == "" || strings.TrimSpace(doc.Info.Version) == "" {
		return errors.New("info.title and info.version are required")
	}
	if len(doc.Paths) == 0 {
		return errors.New("document paths must not be empty")
	}
	seenOpIDs := make(map[string]bool)
	for path, pi := range doc.Paths {
		if pi == nil {
			return fmt.Errorf("path %q has nil PathItem", path)
		}
		for _, op := range []*Operation{pi.Get, pi.Post, pi.Put, pi.Patch, pi.Delete} {
			if op == nil {
				continue
			}
			if seenOpIDs[op.OperationID] {
				return fmt.Errorf("duplicate operationId %q", op.OperationID)
			}
			seenOpIDs[op.OperationID] = true
			for _, p := range op.Parameters {
				if err := validateLocalRefs(p.Schema, doc.Components); err != nil {
					return fmt.Errorf("operation %s param %s: %w", op.OperationID, p.Name, err)
				}
			}
			if op.RequestBody != nil {
				for mt, mc := range op.RequestBody.Content {
					if err := validateLocalRefs(mc.Schema, doc.Components); err != nil {
						return fmt.Errorf("operation %s requestBody %s: %w", op.OperationID, mt, err)
					}
				}
			}
			for status, resp := range op.Responses {
				if strings.TrimSpace(resp.Description) == "" {
					return fmt.Errorf("operation %s response %s missing description", op.OperationID, status)
				}
				for mt, mc := range resp.Content {
					if err := validateLocalRefs(mc.Schema, doc.Components); err != nil {
						return fmt.Errorf("operation %s response %s %s: %w", op.OperationID, status, mt, err)
					}
				}
			}
		}
	}
	return nil
}

func validateLocalRefs(s *Schema, comps *Components) error {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/")
		if !ok || name == "" {
			return fmt.Errorf("forbidden non-local or external $ref %q", s.Ref)
		}
		if comps == nil || comps.Schemas == nil || comps.Schemas[name] == nil {
			return fmt.Errorf("unresolved local $ref %q", s.Ref)
		}
	}
	for _, prop := range s.Properties {
		if err := validateLocalRefs(prop, comps); err != nil {
			return err
		}
	}
	if err := validateLocalRefs(s.Items, comps); err != nil {
		return err
	}
	for _, sub := range s.AllOf {
		if err := validateLocalRefs(sub, comps); err != nil {
			return err
		}
	}
	for _, sub := range s.OneOf {
		if err := validateLocalRefs(sub, comps); err != nil {
			return err
		}
	}
	for _, sub := range s.AnyOf {
		if err := validateLocalRefs(sub, comps); err != nil {
			return err
		}
	}
	return nil
}
