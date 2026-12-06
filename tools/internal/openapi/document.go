package openapi

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
)

const (
	OpenAPIVersion    = "3.1.1"
	ProjectionVersion = "goort.openapi/v1"
)

// Document is the minimal deterministic OpenAPI 3.1.1 representation emitted by GOort.
type Document struct {
	OpenAPI           string               `json:"openapi"`
	Info              Info                 `json:"info"`
	Paths             map[string]*PathItem `json:"paths"`
	Components        *Components          `json:"components,omitempty"`
	ProjectionVersion string               `json:"x-goort-projection-version"`
	EntrypointID      string               `json:"x-goort-entrypoint-id"`
	EntrypointDigest  string               `json:"x-goort-entrypoint-digest"`
	Entrypoint        *EntrypointExtension `json:"x-goort-entrypoint,omitempty"`
	AuthAssumption    *AuthAssumption      `json:"x-goort-auth-assumption,omitempty"`
}

type Info struct {
	Title   string `json:"title"`
	Version string `json:"version"`
}

type EntrypointExtension struct {
	GlobalConcurrency *string        `json:"globalConcurrency"`
	CSRF              *CSRFExtension `json:"csrf,omitempty"`
}

type CSRFExtension struct {
	Mechanism           string   `json:"mechanism"`
	TrustedOriginsState string   `json:"trustedOriginsState"`
	TrustedOrigins      []string `json:"trustedOrigins"`
	BypassPatterns      []string `json:"bypassPatterns"`
	Preconditions       []string `json:"preconditions"`
	Scope               string   `json:"scope"`
}

type AuthAssumption struct {
	Scheme     string `json:"scheme"`
	CookieName string `json:"cookieName,omitzero"`
	Status     string `json:"status"`
}

type PathItem struct {
	Get    *Operation `json:"get,omitempty"`
	Post   *Operation `json:"post,omitempty"`
	Put    *Operation `json:"put,omitempty"`
	Patch  *Operation `json:"patch,omitempty"`
	Delete *Operation `json:"delete,omitempty"`
}

type Operation struct {
	OperationID    string                `json:"operationId"`
	Parameters     []Parameter           `json:"parameters,omitempty"`
	RequestBody    *RequestBody          `json:"requestBody,omitempty"`
	Responses      map[string]Response   `json:"responses"`
	Security       []map[string][]string `json:"security"`
	ImplicitHead   bool                  `json:"x-goort-implicit-head,omitzero"`
	Access         AccessExtension       `json:"x-goort-access"`
	Reliability    ReliabilityExtension  `json:"x-goort-reliability"`
	SensitiveInput []string              `json:"x-goort-sensitive-inputs,omitempty"`
	SchemaFidelity []string              `json:"x-goort-schema-fidelity,omitempty"`
}

type AccessExtension struct {
	Level      string `json:"level"`
	Permission string `json:"permission,omitzero"`
}

type ReliabilityExtension struct {
	Profile               string `json:"profile"`
	DeadlineNs            string `json:"deadlineNs"`
	MaxBodyBytes          string `json:"maxBodyBytes"`
	MaxResponseBytes      string `json:"maxResponseBytes"`
	MaxProfileConcurrency string `json:"maxProfileConcurrency"`
	MaxGlobalConcurrency  string `json:"maxGlobalConcurrency"`
}

type Parameter struct {
	Name            string  `json:"name"`
	In              string  `json:"in"`
	Required        bool    `json:"required"`
	Style           string  `json:"style,omitzero"`
	Explode         *bool   `json:"explode,omitempty"`
	Schema          *Schema `json:"schema"`
	DuplicatePolicy string  `json:"x-goort-duplicate-policy,omitzero"`
}

type RequestBody struct {
	Required bool                 `json:"required"`
	Content  map[string]MediaType `json:"content"`
}

type MediaType struct {
	Schema *Schema `json:"schema"`
}

type Response struct {
	Description string               `json:"description"`
	Content     map[string]MediaType `json:"content,omitempty"`
}

type Components struct {
	Schemas         map[string]*Schema         `json:"schemas,omitempty"`
	SecuritySchemes map[string]*SecurityScheme `json:"securitySchemes,omitempty"`
}

type SecurityScheme struct {
	Type        string `json:"type"`
	Scheme      string `json:"scheme,omitzero"`
	In          string `json:"in,omitzero"`
	Name        string `json:"name,omitzero"`
	Description string `json:"description,omitzero"`
}

type Int64RangeExtension struct {
	Minimum string `json:"minimum"`
	Maximum string `json:"maximum"`
}

// Schema represents an OpenAPI 3.1 / JSON Schema 2020-12 Schema Object.
type Schema struct {
	Ref                  string               `json:"$ref,omitempty"`
	Type                 any                  `json:"type,omitempty"`
	Format               string               `json:"format,omitzero"`
	Pattern              string               `json:"pattern,omitzero"`
	Const                any                  `json:"const,omitempty"`
	Enum                 []any                `json:"enum,omitempty"`
	WriteOnly            bool                 `json:"writeOnly,omitzero"`
	Minimum              *float64             `json:"minimum,omitempty"`
	Maximum              *float64             `json:"maximum,omitempty"`
	MinLength            *int                 `json:"minLength,omitempty"`
	MaxLength            *int                 `json:"maxLength,omitempty"`
	Properties           map[string]*Schema   `json:"properties,omitempty"`
	Required             []string             `json:"required,omitempty"`
	AdditionalProperties *bool                `json:"additionalProperties,omitempty"`
	Items                *Schema              `json:"items,omitempty"`
	AllOf                []*Schema            `json:"allOf,omitempty"`
	OneOf                []*Schema            `json:"oneOf,omitempty"`
	AnyOf                []*Schema            `json:"anyOf,omitempty"`
	WireFormat           string               `json:"x-goort-wire-format,omitzero"`
	Int64Range           *Int64RangeExtension `json:"x-goort-int64-range,omitempty"`
	Privacy              string               `json:"x-goort-privacy,omitzero"`
	Validation           string               `json:"x-goort-validation,omitzero"`
	Omission             string               `json:"x-goort-omission,omitzero"`
}

// MarshalCanonicalJSON produces deterministic, indented UTF-8 JSON with a single trailing newline.
func MarshalCanonicalJSON(doc Document) ([]byte, error) {
	b, err := jsonv2.Marshal(doc, jsonv2.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
