package gate

import (
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/ShumaKitayama/goort/tools/internal/ratchet"
)

const VerificationReportVersion = "goort.gate.report/v1"

// CheckStatus represents the independent status of each verification stage.
type CheckStatus string

const (
	CheckPass    CheckStatus = "PASS"
	CheckFail    CheckStatus = "FAIL"
	CheckNotRun  CheckStatus = "NOT_RUN"
	CheckBlocked CheckStatus = "BLOCKED"
	CheckSkipped CheckStatus = "SKIPPED"
)

// FinalGateDecision represents the overall Outer Harness Gate verdict.
type FinalGateDecision string

const (
	GatePass      FinalGateDecision = "PASS"
	GateRejected  FinalGateDecision = "REJECTED"
	GateInvalid   FinalGateDecision = "INVALID"
	GateError     FinalGateDecision = "ERROR"
	GateCancelled FinalGateDecision = "CANCELLED"
)

// VerificationEvidence binds an external/independent check result to exact candidate/verifier identity (§25).
type VerificationEvidence struct {
	CheckID            string      `json:"checkId"`
	EvaluatedTree      string      `json:"evaluatedTree"`
	BaseCommit         string      `json:"baseCommit"`
	VerifierIdentity   string      `json:"verifierIdentity"`
	BuildContextDigest string      `json:"buildContextDigest"`
	Status             CheckStatus `json:"status"`
	ExitCode           int         `json:"exitCode"`
	Scope              string      `json:"scope"`
	Issuer             string      `json:"issuer,omitzero"`
	IssuedAt           time.Time   `json:"issuedAt,omitzero"`
	ExpiresAt          time.Time   `json:"expiresAt,omitzero"`
	Signature          string      `json:"signature,omitzero"`
	Limitations        []string    `json:"limitations,omitempty"`
}

// StageStatuses holds independent status for every verification phase (§28).
type StageStatuses struct {
	StaticAnalysis         CheckStatus `json:"staticAnalysis"`
	SnapshotReconciliation CheckStatus `json:"snapshotReconciliation"`
	PolicyEvaluation       CheckStatus `json:"policyEvaluation"`
	ApprovalVerification   CheckStatus `json:"approvalVerification"`
	RuntimeRegistryParity  CheckStatus `json:"runtimeRegistryParity"`
	IndependentTests       CheckStatus `json:"independentTests"`
	FinalGateDecision      CheckStatus `json:"finalGateDecision"`
}

// VerificationReport is the structured Gate output (§28).
// Timestamps/durations are intentionally excluded from ApprovalSubject hashing.
type VerificationReport struct {
	ProtocolVersion         string                       `json:"protocolVersion"`
	VerificationReportVer   string                       `json:"verificationReportVersion"`
	ExecutionContext        string                       `json:"executionContext"`
	RepositoryIdentity      string                       `json:"repositoryIdentity"`
	PullRequestIdentity     string                       `json:"pullRequestIdentity"`
	BaseCommit              string                       `json:"baseCommit"`
	CandidateHead           string                       `json:"candidateHead"`
	IntegrationCommit       string                       `json:"integrationCommit,omitempty"`
	EvaluatedTree           string                       `json:"evaluatedTree"`
	VerifierIdentity        VerifierIdentity             `json:"verifierIdentity"`
	BaselineDigest          string                       `json:"baselineDigest"`
	CandidateDigest         string                       `json:"candidateDigest"`
	ChangeSetDigest         string                       `json:"changeSetDigest"`
	PolicyDigest            string                       `json:"policyDigest"`
	BuildContextDigest      string                       `json:"buildContextDigest"`
	ApprovalSubject         ApprovalSubject              `json:"approvalSubject"`
	ApprovalSubjectDigest   string                       `json:"approvalSubjectDigest"`
	RatchetDecision         policy.Decision              `json:"ratchetDecision"`
	RatchetValidity         string                       `json:"ratchetValidity"`
	Stages                  StageStatuses                `json:"stages"`
	RequiredVerificationSet []string                     `json:"requiredVerificationSet"`
	ApprovalRequirements    []policy.ApprovalRequirement `json:"approvalRequirements"`
	UnsatisfiedRequirements []string                     `json:"unsatisfiedRequirements"`
	ApprovalState           policy.ApprovalState         `json:"approvalState"`
	ApprovalDetails         ApprovalEvaluation           `json:"approvalDetails"`
	Reconciliation          ratchet.ReconciliationStatus `json:"reconciliation"`
	Evidence                []VerificationEvidence       `json:"evidence,omitempty"`
	FinalDecision           FinalGateDecision            `json:"finalDecision"`
	EnforcementLevel        EnforcementLevel             `json:"enforcementLevel"`
	TrustTier               TrustTier                    `json:"trustTier"`
	AssuranceScope          []string                     `json:"assuranceScope"`
	MissingProtections      []string                     `json:"missingProtections,omitempty"`
	NextAction              string                       `json:"nextAction"`
	Error                   string                       `json:"error,omitempty"`
}
