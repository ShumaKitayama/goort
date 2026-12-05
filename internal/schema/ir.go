package schema

import jsonv2 "encoding/json/v2"

// Source identifies where a field originates or is emitted.
type Source string

const (
	SourcePath   Source = "path"
	SourceQuery  Source = "query"
	SourceHeader Source = "header"
	SourceBody   Source = "body"
	SourceOutput Source = "output"
)

// WireFormat defines the canonical wire representation of a field.
type WireFormat string

const (
	WireString          WireFormat = "string"
	WireBool            WireFormat = "bool"
	WireInt32           WireFormat = "int32"
	WireInt64String     WireFormat = "int64_string"
	WireInt64Text       WireFormat = "int64_text"
	WireFloat64         WireFormat = "float64"
	WireRFC3339         WireFormat = "rfc3339"
	WireArray           WireFormat = "array"
	WireObject          WireFormat = "object"
	WireSensitiveString WireFormat = "sensitive_string"
)

// OutputOmission defines when an output field may be omitted from JSON.
type OutputOmission string

const (
	OmitNever    OutputOmission = "never"
	OmitOmitzero OutputOmission = "omitzero"
)

// PrivacyClass classifies field sensitivity.
type PrivacyClass string

const (
	// PrivacyNone is the legacy (goort.schema/v1) value. It is retained only so that
	// legacy data can be recognized; it is NEVER produced by v2 extraction and is
	// NEVER implicitly reinterpreted as PrivacyNonSensitive.
	PrivacyNone PrivacyClass = "none"
	// PrivacySensitive marks a field explicitly declared Sensitive[T].
	PrivacySensitive PrivacyClass = "sensitive"
	// PrivacyNonSensitive marks a leaf field explicitly declared non-sensitive via
	// `goort:"non_sensitive"`. Container fields (object/array) carry the structural
	// value PrivacyNonSensitive because their leaves carry the real classification.
	PrivacyNonSensitive PrivacyClass = "non_sensitive"
	// PrivacyUnknown marks a leaf field whose sensitivity has not been classified.
	// A plain Go type is never assumed to be non-sensitive.
	PrivacyUnknown PrivacyClass = "unknown"
)

// IsUnclassified reports whether p represents an unconfirmed classification
// (unknown, empty, or the legacy "none" value).
func (p PrivacyClass) IsUnclassified() bool {
	return p == PrivacyUnknown || p == "" || p == PrivacyNone
}

// Constraints holds validated field constraints without float64 precision loss for integers.
type Constraints struct {
	MinInt   *int64   `json:"minInt,omitzero"`
	MaxInt   *int64   `json:"maxInt,omitzero"`
	MinFloat *float64 `json:"minFloat,omitzero"`
	MaxFloat *float64 `json:"maxFloat,omitzero"`
	MinLen   *int     `json:"minLen,omitzero"`
	MaxLen   *int     `json:"maxLen,omitzero"`
	UUID     bool     `json:"uuid,omitzero"`
	Email    bool     `json:"email,omitzero"`
}

// FieldSchema is the canonical IR for a single input or output field,
// shared between runtime reflection and static go/types parity verification.
type FieldSchema struct {
	Name                    string         `json:"name"`
	Source                  Source         `json:"source"`
	InputRequired           bool           `json:"inputRequired"`
	InputNullable           bool           `json:"inputNullable"`
	PresenceDistinguishable bool           `json:"presenceDistinguishable"`
	OutputNullable          bool           `json:"outputNullable"`
	OutputOmission          OutputOmission `json:"outputOmission"`
	WireFormat              WireFormat     `json:"wireFormat"`
	Constraints             Constraints    `json:"constraints"`
	Privacy                 PrivacyClass   `json:"privacy"`
	Children                []FieldSchema  `json:"children,omitzero"`
	Element                 *FieldSchema   `json:"element,omitzero"`
}

// InputSchema groups normalized input fields by transport source.
type InputSchema struct {
	Path    []FieldSchema `json:"path,omitzero"`
	Query   []FieldSchema `json:"query,omitzero"`
	Headers []FieldSchema `json:"headers,omitzero"`
	Body    []FieldSchema `json:"body,omitzero"`
}

// OperationSchema is the canonical contract IR for a single DTO pair (Input + Output).
type OperationSchema struct {
	Input  InputSchema   `json:"input"`
	Output []FieldSchema `json:"output,omitzero"`
}

// CanonicalJSON serializes any schema IR value deterministically via encoding/json/v2.
func CanonicalJSON(v any) ([]byte, error) {
	return jsonv2.Marshal(v, jsonv2.Deterministic(true))
}
