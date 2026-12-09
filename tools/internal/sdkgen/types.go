package sdkgen

import (
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

const (
	ManifestVersion        = "goort.sdk/v1"
	ReportVersion          = "goort.sdk-generation/v1"
	PinnedHeyAPIPackage    = "@hey-api/openapi-ts"
	PinnedHeyAPIVersion    = "0.99.0"
	PinnedTypeScriptVer    = "6.0.3"
	PinnedValidatorPackage = "valibot"
	PinnedValidatorVersion = "1.6.0"
	DefaultProfile         = "goort-heyapi-ts-valibot-v1"
	DefaultGenerateTimeout = 2 * time.Minute
	DefaultCmdTimeout      = 60 * time.Second
	RuntimeReqValidation   = "ENFORCED"
	RuntimeRespValidation  = "ENFORCED"

	// Pinned SHA-256 digests for the approved sdkgen + TypeScript toolchain (Issue #21).
	PinnedLockfileSHA256        = "e95994e57232762894608abe121bb64adad1cd86aeb4a500167516b6549cd577"
	PinnedConfigSHA256          = "9fd60edf0529207d7d18630a3693f4e5939733cf54424ad4c6b67e1712aac7a8"
	PinnedScriptSHA256          = "6f3a1eae976b7ce292ecdca55c359ab8eb13b23c63d6cbf0985578267c6e9da8"
	PinnedTSCEntrySHA256        = "8d5fa5bd883fec0979fc2004f1fe1d99aef40570155d550eadc0b03b55513bf0"
	PinnedTSCLibSHA256          = "2cffde0b8c6760dfb0b5b0382bbb7e00ba6a8b2d981b9205b256a700a481d983"
	PinnedNodeModulesTreeSHA256 = "6314f16485328972a3a1be3eaa153f49fe8f1b5bc92c2af4a77ad2f3391f6782"
)

// Request configures deterministic TypeScript SDK generation or drift checking.
type Request struct {
	Dir            string
	Entrypoint     string
	Patterns       []string
	OutDir         string
	Check          bool
	Title          string
	APIVersion     string
	AuthScheme     string
	AuthCookieName string
	BuildFlags     []string
	ToolchainDir   string
	NodeBin        string
	Runner         ToolchainRunner
}

// GeneratorMeta records the pinned external TS generator identity and digests.
type GeneratorMeta struct {
	Package           string `json:"package"`
	Version           string `json:"version"`
	TypeScriptVersion string `json:"typescriptVersion"`
	ValidatorPackage  string `json:"validatorPackage"`
	ValidatorVersion  string `json:"validatorVersion"`
	NodeVersion       string `json:"nodeVersion"`
	Profile           string `json:"profile"`
	LockfileSHA256    string `json:"lockfileSha256"`
	ConfigSHA256      string `json:"configSha256"`
	ScriptSHA256      string `json:"scriptSha256"`
	ToolchainDigest   string `json:"toolchainDigest"`
}

// ValidationCoverageEntry records per-constraint runtime enforcement coverage.
type ValidationCoverageEntry struct {
	OperationID string `json:"operationId"`
	Section     string `json:"section"`
	Status      int    `json:"status,omitzero"`
	Path        string `json:"path"`
	Constraint  string `json:"constraint"`
	Enforcement string `json:"enforcement"`
	Notes       string `json:"notes"`
}

// ValidatorBindingSummary records the generated validator binding metadata.
type ValidatorBindingSummary struct {
	OperationCount  int    `json:"operationCount"`
	ValidatorFile   string `json:"validatorFile"`
	ValidatorDigest string `json:"validatorDigest"`
}

// DecoderPolicy records the runtime wire decoding and error redaction policy.
type DecoderPolicy struct {
	UTF8                    string `json:"utf8"`
	DuplicateJSONMembers    string `json:"duplicateJsonMembers"`
	DefaultMaxResponseBytes int    `json:"defaultMaxResponseBytes"`
	UnknownOutputFields     string `json:"unknownOutputFields"`
	UnknownInputFields      string `json:"unknownInputFields"`
	ErrorRedaction          string `json:"errorRedaction"`
}

// ProjectionOptions records the OpenAPI projection options used for SDK generation.
type ProjectionOptions struct {
	Title          string   `json:"title,omitzero"`
	APIVersion     string   `json:"apiVersion,omitzero"`
	AuthScheme     string   `json:"authScheme,omitzero"`
	AuthCookieName string   `json:"authCookieName,omitzero"`
	BuildFlags     []string `json:"buildFlags"`
}

// OperationMapping maps a GOort operation to its deterministic TypeScript SDK export.
type OperationMapping struct {
	OperationID string `json:"operationId"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	ExportName  string `json:"exportName"`
	AuthMode    string `json:"authMode"`
}

// ManagedFile records a deterministic generated file managed by goort-sdk.manifest.json.
type ManagedFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// SDKManifest is written to <out>/goort-sdk.manifest.json and used for drift checks.
type SDKManifest struct {
	ManifestVersion           string                    `json:"manifestVersion"`
	EntrypointID              string                    `json:"entrypointId"`
	EntrypointDigest          string                    `json:"entrypointDigest"`
	GraphVersion              string                    `json:"graphVersion"`
	SchemaIRVersion           string                    `json:"schemaIRVersion"`
	ProjectionVersion         string                    `json:"projectionVersion"`
	OpenAPIVersion            string                    `json:"openapiVersion"`
	OpenAPISHA256             string                    `json:"openapiSha256"`
	ProjectionOptions         ProjectionOptions         `json:"projectionOptions"`
	Generator                 GeneratorMeta             `json:"generator"`
	RuntimeRequestValidation  string                    `json:"runtimeRequestValidation"`
	RuntimeResponseValidation string                    `json:"runtimeResponseValidation"`
	ValidatorBinding          ValidatorBindingSummary   `json:"validatorBinding"`
	ValidationCoverage        []ValidationCoverageEntry `json:"validationCoverage"`
	DecoderPolicy             DecoderPolicy             `json:"decoderPolicy"`
	Operations                []OperationMapping        `json:"operations"`
	Files                     []ManagedFile             `json:"files"`
	AggregateDigest           string                    `json:"aggregateDigest"`
}

// OutputSummary summarizes generated SDK files without host paths.
type OutputSummary struct {
	AggregateDigest string   `json:"aggregateDigest,omitzero"`
	FileCount       int      `json:"fileCount"`
	OperationCount  int      `json:"operationCount"`
	ManagedPaths    []string `json:"managedPaths"`
}

// DriftSummary records added/removed/changed files during --check mode.
type DriftSummary struct {
	Detected bool     `json:"detected"`
	Added    []string `json:"added"`
	Removed  []string `json:"removed"`
	Changed  []string `json:"changed"`
	Reasons  []string `json:"reasons"`
}

// VerificationSummary explicitly bounds what SDK generation verifies vs leaves to CI/runtime.
type VerificationSummary struct {
	StaticAnalysis            string `json:"staticAnalysis"`
	RuntimeRequestValidation  string `json:"runtimeRequestValidation"`
	RuntimeResponseValidation string `json:"runtimeResponseValidation"`
	RuntimeRegistryParity     string `json:"runtimeRegistryParity"`
	BusinessAuthorization     string `json:"businessAuthorization"`
	TrustTier                 string `json:"trustTier"`
	Note                      string `json:"note"`
}

// ExecutionMeta holds non-deterministic timing and step diagnostics.
type ExecutionMeta struct {
	TotalMS      float64 `json:"totalMs"`
	FreshAGCMS   float64 `json:"freshAgcMs"`
	ProjectionMS float64 `json:"projectionMs"`
	GenerateMS   float64 `json:"generateMs"`
	PublishMS    float64 `json:"publishMs"`
	FailedStage  string  `json:"failedStage,omitzero"`
}

// GenerationReport is the deterministic structured payload for `goort gen sdk`.
type GenerationReport struct {
	ReportVersion     string              `json:"reportVersion"`
	Mode              string              `json:"mode"` // "generate" | "check"
	Status            string              `json:"status"`
	EntrypointID      string              `json:"entrypointId,omitzero"`
	EntrypointDigest  string              `json:"entrypointDigest,omitzero"`
	OpenAPISHA256     string              `json:"openapiSha256,omitzero"`
	ProjectionVersion string              `json:"projectionVersion,omitzero"`
	Generator         GeneratorMeta       `json:"generator"`
	Output            OutputSummary       `json:"output"`
	Drift             DriftSummary        `json:"drift"`
	Verification      VerificationSummary `json:"verification"`
	NextAction        agc.NextAction      `json:"nextAction"`
}

// Result wraps GenerationReport, ExecutionMeta, and intermediate artifacts.
type Result struct {
	Report      GenerationReport
	Execution   ExecutionMeta
	Manifest    SDKManifest
	OpenAPIJSON []byte
	AGCResult   agc.CheckResult
}
