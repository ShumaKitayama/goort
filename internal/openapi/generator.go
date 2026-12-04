package openapi

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/goort-dev/goort/internal/schema"
)

// GenerateOpenAPI31 produces a deterministic OpenAPI 3.1.0 JSON document from
// the normalized Application Graph IR.
func GenerateOpenAPI31(g schema.Graph) ([]byte, error) {
	paths := make(map[string]map[string]any)
	schemas := make(map[string]any)

	schemas["ProblemDetails"] = map[string]any{
		"type": "object",
		"required": []string{
			"type", "title", "status",
		},
		"properties": map[string]any{
			"type":   map[string]any{"type": "string"},
			"title":  map[string]any{"type": "string"},
			"status": map[string]any{"type": "integer", "format": "int32"},
			"detail": map[string]any{"type": "string"},
			"code":   map[string]any{"type": "string"},
		},
	}

	ops := slices.Clone(g.Operations)
	slices.SortFunc(ops, func(a, b schema.Operation) int {
		return strings.Compare(a.ID, b.ID)
	})

	for _, op := range ops {
		methodKey := strings.ToLower(op.Method)
		if _, ok := paths[op.Path]; !ok {
			paths[op.Path] = make(map[string]any)
		}

		params := make([]map[string]any, 0, len(op.Input.Path)+len(op.Input.Query)+len(op.Input.Headers))
		for _, p := range op.Input.Path {
			params = append(params, map[string]any{
				"name":     p.WireName,
				"in":       "path",
				"required": true,
				"schema":   fieldToJSONSchema(p),
			})
		}
		for _, q := range op.Input.Query {
			params = append(params, map[string]any{
				"name":     q.WireName,
				"in":       "query",
				"required": q.Rules.Required,
				"schema":   fieldToJSONSchema(q),
			})
		}
		for _, h := range op.Input.Headers {
			params = append(params, map[string]any{
				"name":     h.WireName,
				"in":       "header",
				"required": h.Rules.Required,
				"schema":   fieldToJSONSchema(h),
			})
		}

		opObj := map[string]any{
			"operationId": sanitizeSchemaName(op.ID),
		}
		if len(params) > 0 {
			opObj["parameters"] = params
		}

		if len(op.Input.Body) > 0 {
			bodySchemaName := sanitizeSchemaName(op.ID) + "RequestBody"
			schemas[bodySchemaName] = fieldsToObjectSchema(op.Input.Body)
			opObj["requestBody"] = map[string]any{
				"required": true,
				"content": map[string]any{
					"application/json": map[string]any{
						"schema": map[string]any{
							"$ref": "#/components/schemas/" + bodySchemaName,
						},
					},
				},
			}
		}

		responses := make(map[string]any)
		outSchemaName := sanitizeSchemaName(op.ID) + "Response"
		schemas[outSchemaName] = fieldsToObjectSchema(op.Output)
		responses[strconv.Itoa(op.SuccessStatus)] = map[string]any{
			"description": "Success",
			"content": map[string]any{
				"application/json": map[string]any{
					"schema": map[string]any{
						"$ref": "#/components/schemas/" + outSchemaName,
					},
				},
			},
		}

		for _, es := range op.Errors {
			responses[strconv.Itoa(es.Status)] = map[string]any{
				"description": fmt.Sprintf("%s (%s)", es.Title, es.Code),
				"content": map[string]any{
					"application/problem+json": map[string]any{
						"schema": map[string]any{
							"$ref": "#/components/schemas/ProblemDetails",
						},
					},
				},
			}
		}

		for _, status := range []string{"400", "401", "403", "413", "500", "503"} {
			if _, exists := responses[status]; !exists {
				responses[status] = map[string]any{
					"description": "Error response",
					"content": map[string]any{
						"application/problem+json": map[string]any{
							"schema": map[string]any{
								"$ref": "#/components/schemas/ProblemDetails",
							},
						},
					},
				}
			}
		}

		opObj["responses"] = responses
		paths[op.Path][methodKey] = opObj
	}

	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "GOort Phase 0 Verification API",
			"version": "0.1.0",
		},
		"paths": paths,
		"components": map[string]any{
			"schemas": schemas,
		},
	}
	return schema.CanonicalJSON(doc)
}

func sanitizeSchemaName(id string) string {
	parts := strings.FieldsFunc(id, func(r rune) bool {
		return r == '.' || r == '-' || r == '_'
	})
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]))
		if len(p) > 1 {
			b.WriteString(p[1:])
		}
	}
	return b.String()
}

func fieldsToObjectSchema(fields []schema.FieldSchema) map[string]any {
	props := make(map[string]any, len(fields))
	var required []string
	for _, f := range fields {
		props[f.WireName] = fieldToJSONSchema(f)
		if !f.Optional {
			required = append(required, f.WireName)
		}
	}
	obj := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		obj["required"] = required
	}
	return obj
}

func fieldToJSONSchema(f schema.FieldSchema) map[string]any {
	m := make(map[string]any)
	switch f.Type {
	case "string":
		if f.Nullable {
			m["type"] = []string{"string", "null"}
		} else {
			m["type"] = "string"
		}
	case "sensitive_string":
		m["type"] = "string"
		m["writeOnly"] = true
	case "bool":
		m["type"] = "boolean"
	case "int32":
		m["type"] = "integer"
		m["format"] = "int32"
		if f.Rules.Min != nil {
			m["minimum"] = *f.Rules.Min
		}
		if f.Rules.Max != nil {
			m["maximum"] = *f.Rules.Max
		}
	case "int64":
		// RFC v1.1 §8.1: int64 is represented on the wire as a JSON string.
		m["type"] = "string"
		m["format"] = "int64"
	}
	if f.Rules.UUID {
		m["format"] = "uuid"
	} else if f.Rules.Email {
		m["format"] = "email"
	}
	return m
}
