package schema

const (
	SchemaVersion = "goort.graph/v1"
	PolicyVersion = "goort.policy/v1"
)

// Graph is the normalized Application Graph IR shared by static analysis (AGC),
// runtime reflect parity checks, OpenAPI 3.1 generation, and Contract Ratchet.
type Graph struct {
	SchemaVersion string      `json:"schemaVersion"`
	PolicyVersion string      `json:"policyVersion"`
	Operations    []Operation `json:"operations"`
}

// Operation describes a single canonical GOort route and its wire/security/SRE contract.
type Operation struct {
	ID            string        `json:"id"`
	Method        string        `json:"method"`
	Path          string        `json:"path"`
	SuccessStatus int           `json:"successStatus"`
	Access        AccessSpec    `json:"access"`
	Limits        LimitsSpec    `json:"limits"`
	Input         InputSchema   `json:"input"`
	Output        []FieldSchema `json:"output"`
	Errors        []ErrorSpec   `json:"errors"`
}

// AccessSpec captures the statically declared authorization level and permission.
type AccessSpec struct {
	Level      string `json:"level"` // "public", "auth", "tenant"
	Permission string `json:"permission,omitzero"`
}

// LimitsSpec captures the effective SRE profile limits for an operation.
type LimitsSpec struct {
	Profile        string `json:"profile"`
	DeadlineMs     int64  `json:"deadlineMs"`
	MaxBodyBytes   int64  `json:"maxBodyBytes"`
	MaxRespBytes   int64  `json:"maxRespBytes"`
	MaxConcurrency int    `json:"maxConcurrency"`
}

// InputSchema separates input fields by transport source.
type InputSchema struct {
	Path    []FieldSchema `json:"path"`
	Query   []FieldSchema `json:"query"`
	Headers []FieldSchema `json:"headers"`
	Body    []FieldSchema `json:"body"`
}

// FieldSchema is the normalized wire representation of a struct field.
type FieldSchema struct {
	GoName        string          `json:"goName"`
	WireName      string          `json:"wireName"`
	Type          string          `json:"type"` // "string", "bool", "int32", "int64", "sensitive_string"
	Nullable      bool            `json:"nullable"`
	Optional      bool            `json:"optional"`
	StringEncoded bool            `json:"stringEncoded"`
	Sensitive     bool            `json:"sensitive"`
	Rules         ValidationRules `json:"rules"`
}

// ValidationRules holds supported v0.1 goort validation constraints.
type ValidationRules struct {
	Required bool   `json:"required"`
	UUID     bool   `json:"uuid"`
	Email    bool   `json:"email"`
	Min      *int64 `json:"min,omitzero"`
	Max      *int64 `json:"max,omitzero"`
}

// ErrorSpec represents a declared RFC 9457 Problem Details error contract.
type ErrorSpec struct {
	Code   string `json:"code"`
	Status int    `json:"status"`
	Type   string `json:"type"`
	Title  string `json:"title"`
}
