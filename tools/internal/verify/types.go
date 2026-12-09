package verify

import (
	"context"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

const (
	ReportVersion       = "goort.verify/v1"
	DefaultFastTimeout  = 30 * time.Second
	DefaultFullTimeout  = 5 * time.Minute
	DefaultStageTimeout = 60 * time.Second
	DefaultMaxOutBytes  = 4 << 20 // 4 MiB
)

// Mode selects the verification scope.
type Mode string

const (
	ModeFast Mode = "fast"
	ModeFull Mode = "full"
)

// StageStatus represents the independent outcome of a verification stage (§7).
type StageStatus string

const (
	StatusPASS          StageStatus = "PASS"
	StatusFAIL          StageStatus = "FAIL"
	StatusERROR         StageStatus = "ERROR"
	StatusUNKNOWN       StageStatus = "UNKNOWN"
	StatusNOTRUN        StageStatus = "NOT_RUN"
	StatusNOTAPPLICABLE StageStatus = "NOT_APPLICABLE"
	StatusBLOCKED       StageStatus = "BLOCKED"
	StatusCANCELLED     StageStatus = "CANCELLED"
)

// ExecutionMode describes how a stage analyzes or executes.
type ExecutionMode string

const (
	ExecIncremental ExecutionMode = "incremental"
	ExecFresh       ExecutionMode = "fresh"
	ExecExternal    ExecutionMode = "external"
	ExecInternal    ExecutionMode = "internal"
)

// TrustBoundary identifies the isolation / trust level of a stage.
type TrustBoundary string

const (
	TrustStaticReadOnly    TrustBoundary = "static_read_only"
	TrustPinnedExternal    TrustBoundary = "pinned_external_tool"
	TrustCandidateCodeExec TrustBoundary = "candidate_code_execution"
)

// Canonical Stage IDs.
const (
	StageAGCIncremental          = "agc_incremental"
	StageAGCFresh                = "agc_fresh"
	StageStaticDiagnostics       = "static_diagnostics"
	StageImpactAnalysis          = "impact_analysis"
	StageContractEvalProvisional = "contract_eval_provisional"
	StageArtifactLocalCheck      = "artifact_local_check"
	StageSnapshotCheck           = "snapshot_check"
	StageContractRatchet         = "contract_ratchet"
	StageOpenAPIDrift            = "openapi_drift"
	StageOpenAPICompat           = "openapi_compat"
	StageSDKDrift                = "sdk_drift"
	StageGoBuildVetTest          = "go_build_vet_test"
	StageTypeScriptTypecheck     = "typescript_typecheck"
	StageRuntimeRegistryParity   = "runtime_registry_parity"
	StageRealHTTPE2E             = "real_http_e2e"
	StageIndependentTests        = "independent_tests"
)

// CommandSpec defines an external command executed without shell interpolation (§9).
type CommandSpec struct {
	Bin            string
	Args           []string
	Dir            string
	Env            []string
	Timeout        time.Duration
	MaxOutputBytes int
}

// CommandResult captures bounded stdout/stderr and exit state from CommandSpec.
type CommandResult struct {
	ExitCode   int
	Stdout     []byte
	Stderr     []byte
	DurationMs float64
	TimedOut   bool
	Truncated  bool
}

// CommandRunner executes external commands (real exec.CommandContext or test fake).
type CommandRunner interface {
	Run(ctx context.Context, spec CommandSpec) (CommandResult, error)
}

// StageSpec defines one node in the deterministic verification plan (§6).
type StageSpec struct {
	StageID       string        `json:"stageId"`
	Required      bool          `json:"required"`
	Applicable    bool          `json:"applicable"`
	Dependencies  []string      `json:"dependencies"`
	ExecutionMode ExecutionMode `json:"executionMode"`
	Timeout       string        `json:"timeout"`
	TimeoutDur    time.Duration `json:"-"`
	TrustBoundary TrustBoundary `json:"trustBoundary"`
}

// Plan is the validated, deterministically ordered execution plan (§6).
type Plan struct {
	Mode       Mode        `json:"mode"`
	Stages     []StageSpec `json:"stages"`
	Order      []string    `json:"order"`
	PlanDigest string      `json:"planDigest"`
}

// StageResult records the outcome, timing, and limitations of a single stage (§7).
type StageResult struct {
	StageID       string        `json:"stageId"`
	Required      bool          `json:"required"`
	Applicable    bool          `json:"applicable"`
	Status        StageStatus   `json:"status"`
	ExecutionMode ExecutionMode `json:"executionMode"`
	TrustBoundary TrustBoundary `json:"trustBoundary"`
	DurationMs    float64       `json:"durationMs"`
	Provisional   bool          `json:"provisional,omitzero"`
	Summary       string        `json:"summary,omitempty"`
	Limitations   []string      `json:"limitations,omitempty"`
	Error         string        `json:"error,omitempty"`
}

// AffectedOperation identifies an operation impacted by static or contract changes.
type AffectedOperation struct {
	EntrypointID string   `json:"entrypointId"`
	OperationID  string   `json:"operationId"`
	Reason       string   `json:"reason"`
	SourceStage  string   `json:"sourceStage"`
	Details      []string `json:"details,omitempty"`
}

// SourceIdentity binds verification results to the exact evaluated workspace tree (§9).
type SourceIdentity struct {
	Dir                string `json:"dir"`
	PreTreeDigest      string `json:"preTreeDigest"`
	PostTreeDigest     string `json:"postTreeDigest"`
	SourceMutated      bool   `json:"sourceMutated"`
	BuildContextDigest string `json:"buildContextDigest,omitempty"`
}

// RatchetSummary preserves the Contract Ratchet decision semantics (§7).
type RatchetSummary struct {
	Evaluated   bool            `json:"evaluated"`
	Provisional bool            `json:"provisional,omitzero"`
	Validity    string          `json:"validity"`
	Decision    policy.Decision `json:"decision"`
	Bootstrap   bool            `json:"bootstrap,omitzero"`
	Summary     string          `json:"summary,omitempty"`
}

// DiagnosticItem wraps agc.Diagnostic with the verification stage that emitted it (§8).
type DiagnosticItem struct {
	agc.Diagnostic
	SourceStage string `json:"sourceStage"`
}

// NextActionItem gives machine-actionable remediation guidance (§8).
type NextActionItem struct {
	Action      agc.NextAction `json:"action"`
	SourceStage string         `json:"sourceStage"`
	RuleID      string         `json:"ruleId,omitempty"`
	Message     string         `json:"message"`
}

// ScopeSummary describes what was verified and what was filtered/excluded.
type ScopeSummary struct {
	Kind        string   `json:"kind"`
	Mode        Mode     `json:"mode"`
	Entrypoints []string `json:"entrypoints"`
	Filter      string   `json:"filter,omitempty"`
	FullModule  bool     `json:"fullModule"`
}

// ExecutionSummary records cache usage, parallel/sequential mode, and total duration.
type ExecutionSummary struct {
	Parallel  bool                 `json:"parallel"`
	TotalMs   float64              `json:"totalMs"`
	AGCReport *agc.ExecutionReport `json:"agcReport,omitempty"`
}

// VerificationReport is the canonical §8 structured output for `goort verify`.
type VerificationReport struct {
	ProtocolVersion    string              `json:"protocolVersion"`
	ReportVersion      string              `json:"reportVersion"`
	VerificationMode   Mode                `json:"verificationMode"`
	VerificationScope  ScopeSummary        `json:"verificationScope"`
	SourceIdentity     SourceIdentity      `json:"sourceIdentity"`
	Plan               Plan                `json:"plan"`
	StageResults       []StageResult       `json:"stageResults"`
	Diagnostics        []DiagnosticItem    `json:"diagnostics"`
	AffectedOperations []AffectedOperation `json:"affectedOperations"`
	RatchetDecision    RatchetSummary      `json:"ratchetDecision"`
	NextActions        []NextActionItem    `json:"nextActions"`
	Limitations        []string            `json:"limitations"`
	Execution          ExecutionSummary    `json:"execution"`
	TrustTier          int                 `json:"trustTier"`
	OverallStatus      string              `json:"overallStatus"`
	ExitCode           int                 `json:"exitCode"`
	Error              string              `json:"error,omitempty"`
}

// ExternalCommandConfig configures an optional external verification stage.
type ExternalCommandConfig struct {
	Bin      string
	Args     []string
	Approved bool
}

// Request configures `verify.Run`.
type Request struct {
	Dir        string
	Mode       Mode
	Entrypoint string
	Patterns   []string
	BuildFlags []string

	NoCache       bool
	MaxCacheBytes int64
	Timeout       time.Duration
	Sequential    bool

	ContractsDir     string
	BaseContractsDir string
	BaseDir          string
	PolicyPath       string
	Bootstrap        bool

	OpenAPIPath    string
	SDKDir         string
	AuthScheme     string
	AuthCookieName string

	OASDiffBin            string
	ExpectedOASDiffSHA256 string
	ToolchainDir          string
	NodeBin               string

	// CandidateTrust ("trusted" or "untrusted") and IsolationVerified control §9 candidate-code execution.
	CandidateTrust    string
	IsolationVerified bool

	// Optional stage requirement / exclusion controls (mandatory stages cannot be excluded).
	RequireStages  []string
	ExcludeStages  []string
	StageTimeouts  map[string]time.Duration
	MaxOutputBytes int

	// Explicitly configured optional Full verification commands.
	ParityCmd          *ExternalCommandConfig
	E2ECmd             *ExternalCommandConfig
	IndependentTestCmd *ExternalCommandConfig

	// Test hooks.
	CmdRunner      CommandRunner
	AfterPreDigest func(dir string) error
}

// DefaultProtocolVersion returns the CLI protocol version.
func DefaultProtocolVersion() string {
	return protocol.ProtocolVersion
}
