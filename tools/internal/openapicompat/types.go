package openapicompat

import (
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

const (
	ReportVersion         = "goort.openapi-compat/v1"
	PinnedOASDiffVersion  = "1.42.0"
	DefaultRuleConfigID   = "oasdiff-default-fail-on-err"
	CompatModeBackward    = "backward"
	CompatModeRolling     = "rolling"
	BaselineSourceOnly    = "SOURCE_ONLY_UNVERIFIED"
	BaselineMatchSnapshot = "MATCH_LOCAL_SNAPSHOT"
	BaselineMismatch      = "MISMATCH"
	DecisionPass          = "PASS"
	DecisionReview        = "REVIEW"
	DecisionBlock         = "BLOCK"
	DecisionInvalid       = "INVALID"
)

// Request configures a bidirectional OpenAPI + Contract Ratchet compatibility check.
type Request struct {
	BaseDir               string
	CandidateDir          string
	Entrypoint            string
	Patterns              []string
	BuildFlags            []string
	PolicyPath            string
	OASDiffBin            string
	ExpectedOASDiffSHA256 string
	AuthScheme            string
	AuthCookieName        string
	BaseAuthScheme        string
	BaseAuthCookieName    string
	BaseContractsDir      string
	CandidateContractsDir string
	CompatMode            string
	Check                 bool
	Runner                Runner
}

// ScopeSummary records both the selected OpenAPI comparison unit and the full-repo Graph scope.
type ScopeSummary struct {
	SelectedEntrypoint    string   `json:"selectedEntrypoint"`
	EvaluatedEntrypoints  []string `json:"evaluatedEntrypoints"`
	UncomparedEntrypoints []string `json:"uncomparedEntrypoints"`
	BaseAppPresent        bool     `json:"baseAppPresent"`
	CandidateAppPresent   bool     `json:"candidateAppPresent"`
}

// InputsSummary records canonical digests and options without host paths or timestamps.
type InputsSummary struct {
	GraphVersion              string   `json:"graphVersion"`
	SchemaIRVersion           string   `json:"schemaIRVersion"`
	ProjectionVersion         string   `json:"projectionVersion"`
	BaseAggregateDigest       string   `json:"baseAggregateDigest"`
	CandidateAggregateDigest  string   `json:"candidateAggregateDigest"`
	BaseEntrypointDigest      string   `json:"baseEntrypointDigest,omitzero"`
	CandidateEntrypointDigest string   `json:"candidateEntrypointDigest,omitzero"`
	BaseOpenAPISHA256         string   `json:"baseOpenAPISha256,omitzero"`
	CandidateOpenAPISHA256    string   `json:"candidateOpenAPISha256,omitzero"`
	BuildFlags                []string `json:"buildFlags"`
	CompatMode                string   `json:"compatMode"`
	BaseAuthScheme            string   `json:"baseAuthScheme,omitzero"`
	CandidateAuthScheme       string   `json:"candidateAuthScheme,omitzero"`
}

// PolicyMeta identifies the Policy configuration used for Ratchet evaluation.
type PolicyMeta struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
	Source  string `json:"source"`
}

// ToolMeta records the pinned external tool identity.
type ToolMeta struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	BinarySHA256   string `json:"binarySha256"`
	SHA256Verified bool   `json:"sha256Verified"`
	RuleConfigID   string `json:"ruleConfigId"`
}

// Finding represents a normalized, deterministic oasdiff finding without temp paths.
type Finding struct {
	RuleID         string `json:"ruleId"`
	Severity       string `json:"severity"` // "ERR" | "WARN" | "INFO" | "UNKNOWN"
	Direction      string `json:"direction"`
	Path           string `json:"path,omitzero"`
	Method         string `json:"method,omitzero"`
	OperationID    string `json:"operationId,omitzero"`
	Section        string `json:"section,omitzero"`
	SchemaLocation string `json:"schemaLocation,omitzero"`
	Message        string `json:"message"`
}

// DirectionSummary counts findings by severity.
type DirectionSummary struct {
	Total   int `json:"total"`
	Err     int `json:"err"`
	Warn    int `json:"warn"`
	Info    int `json:"info"`
	Unknown int `json:"unknown"`
}

// DirectionReport captures one comparison direction (forward or reverse).
type DirectionReport struct {
	Direction            string           `json:"direction"`
	Status               string           `json:"status"`          // "COMPATIBLE" | "BREAKING" | "NOT_APPLICABLE" | "INVALID"
	ExecutionStatus      string           `json:"executionStatus"` // "EXECUTED" | "NOT_RUN" | "FAILED"
	CompatibilityMeaning string           `json:"compatibilityMeaning"`
	Findings             []Finding        `json:"findings"`
	Summary              DirectionSummary `json:"summary"`
	Coverage             string           `json:"coverage"`
	Error                string           `json:"error,omitzero"`
}

// DirectionsReport holds both forward (OldClient->NewServer) and reverse (NewClient->OldServer).
type DirectionsReport struct {
	Forward DirectionReport `json:"forward"`
	Reverse DirectionReport `json:"reverse"`
}

// ContractDiffSummary embeds existing Graph semantic diff results without filtering unselected Apps.
type ContractDiffSummary struct {
	Validity         string                             `json:"validity"`
	ChangeSetDigest  string                             `json:"changeSetDigest"`
	HasChanges       bool                               `json:"hasChanges"`
	Compatibility    contracts.DirectionalCompatibility `json:"compatibility"`
	Changes          []contracts.ChangeEvent            `json:"changes"`
	RenameCandidates []contracts.RenameCandidate        `json:"renameCandidates"`
}

// DecisionsSummary preserves independent Ratchet and OpenAPI decisions alongside the synthesized LocalDecision.
type DecisionsSummary struct {
	RatchetDecision policy.Decision  `json:"ratchetDecision"`
	OpenAPIDecision string           `json:"openapiDecision"`
	LocalDecision   string           `json:"localDecision"`
	CompatMode      string           `json:"compatMode"`
	Reasons         []string         `json:"reasons"`
	CoverageNotes   []string         `json:"coverageNotes"`
	PolicyFindings  []policy.Finding `json:"policyFindings"`
}

// VerificationScope explicitly bounds what this local check proves vs does not prove.
type VerificationScope struct {
	StaticAnalysis        string `json:"staticAnalysis"`
	RuntimeRegistryParity string `json:"runtimeRegistryParity"`
	BusinessAuthorization string `json:"businessAuthorization"`
	TrustTier             string `json:"trustTier"`
	Note                  string `json:"note"`
}

// Report is the deterministic, versioned P1a-2 compatibility report.
type Report struct {
	ReportVersion        string              `json:"reportVersion"`
	Scope                ScopeSummary        `json:"scope"`
	Inputs               InputsSummary       `json:"inputs"`
	BaselineVerification string              `json:"baselineVerification"`
	Policy               PolicyMeta          `json:"policy"`
	Tool                 ToolMeta            `json:"tool"`
	Directions           DirectionsReport    `json:"directions"`
	ContractDiff         ContractDiffSummary `json:"contractDiff"`
	Decisions            DecisionsSummary    `json:"decisions"`
	Verification         VerificationScope   `json:"verification"`
	NextAction           agc.NextAction      `json:"nextAction"`
	SemanticDigest       string              `json:"semanticDigest"`
}

// ExecutionMeta holds non-deterministic timing and execution metrics separated from SemanticDigest.
type ExecutionMeta struct {
	TotalMS        float64 `json:"totalMs"`
	BaseAGCMS      float64 `json:"baseAgcMs"`
	CandidateAGCMS float64 `json:"candidateAgcMs"`
	ProjectionMS   float64 `json:"projectionMs"`
	OASDiffMS      float64 `json:"oasdiffMs"`
}

// CompareResult wraps the deterministic Report and non-semantic outputs/artifacts.
type CompareResult struct {
	Report       Report
	Execution    ExecutionMeta
	BaseOpenAPI  []byte
	CandOpenAPI  []byte
	BaseAGC      agc.CheckResult
	CandidateAGC agc.CheckResult
}
