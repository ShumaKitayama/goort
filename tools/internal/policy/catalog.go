package policy

import (
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// RatchetRuleSpec defines a canonical P0d-2 Contract Ratchet policy rule.
type RatchetRuleSpec struct {
	RuleID          string         `json:"ruleId"`
	RuleVersion     string         `json:"ruleVersion"`
	Axis            string         `json:"axis"`
	Title           string         `json:"title"`
	Description     string         `json:"description"`
	TargetKinds     []string       `json:"targetChangeKinds"`
	DefaultDecision Decision       `json:"defaultDecision"`
	Rationale       string         `json:"rationale"`
	Coverage        string         `json:"coverage"`
	Remediation     string         `json:"remediation"`
	ApprovalKind    string         `json:"approvalKind"`
	NextAction      agc.NextAction `json:"nextAction"`
	SafetyFloor     bool           `json:"safetyFloor"`
}

var ratchetCatalog = []RatchetRuleSpec{
	{
		RuleID:          "GOORT-RATCHET-SEC-001",
		RuleVersion:     "1",
		Axis:            "security",
		Title:           "Authorization boundary weakened (Tenant->Auth/Public or Auth->Public)",
		Description:     "Weakening an operation's access level removes authentication or tenant isolation guarantees.",
		TargetKinds:     []string{"ACCESS_MODE_CHANGED"},
		DefaultDecision: DecisionBlock,
		Rationale:       "Lowering access boundaries exposes protected routes to unauthenticated or cross-tenant callers.",
		Coverage:        "declared_access_level",
		Remediation:     "Restore the stronger access level or obtain privileged security approval.",
		ApprovalKind:    "privileged_security_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-SEC-002",
		RuleVersion:     "1",
		Axis:            "security",
		Title:           "Permission removed or modified",
		Description:     "Removing or changing an existing Permission string cannot be proven safe statically without permission-lattice semantics.",
		TargetKinds:     []string{"PERMISSION_CHANGED"},
		DefaultDecision: DecisionBlock,
		Rationale:       "Changing e.g. billing:admin to billing:read alters authorization requirements silently.",
		Coverage:        "declared_permission_string",
		Remediation:     "Keep existing permission or obtain privileged security approval.",
		ApprovalKind:    "privileged_security_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-SEC-003",
		RuleVersion:     "1",
		Axis:            "security",
		Title:           "CSRF protection weakened or origins/bypass expanded",
		Description:     "Modifying CSRF mechanism, adding trusted origins, or expanding bypass patterns weakens browser origin boundaries.",
		TargetKinds:     []string{"CSRF_CONTRACT_CHANGED"},
		DefaultDecision: DecisionBlock,
		Rationale:       "Expanded CSRF trust increases cross-site request forgery exposure.",
		Coverage:        "declared_csrf_contract",
		Remediation:     "Revert CSRF relaxation or obtain privileged security approval.",
		ApprovalKind:    "privileged_security_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-SEC-004",
		RuleVersion:     "1",
		Axis:            "security",
		Title:           "New public operation or unapproved permission introduced",
		Description:     "Newly exposed public operations or unapproved permissions require human security review.",
		TargetKinds:     []string{"OPERATION_ADDED", "PERMISSION_CHANGED"},
		DefaultDecision: DecisionReview,
		Rationale:       "New external attack surface or new permission scopes must be reviewed.",
		Coverage:        "declared_access_and_permission",
		Remediation:     "Request human security review before merging.",
		ApprovalKind:    "human_security_review",
		NextAction:      agc.ActionEscalateToHuman,
	},
	{
		RuleID:          "GOORT-RATCHET-SEC-005",
		RuleVersion:     "1",
		Axis:            "security",
		Title:           "Access boundary tightened or approved permission reused",
		Description:     "Tightening Public->Auth or Auth->Tenant or reusing an explicitly approved permission.",
		TargetKinds:     []string{"ACCESS_MODE_CHANGED", "PERMISSION_CHANGED"},
		DefaultDecision: DecisionInfo,
		Rationale:       "Access tightening does not weaken security (compatibility evaluated separately).",
		Coverage:        "declared_access_level",
		Remediation:     "None required on security axis.",
		ApprovalKind:    "none",
		NextAction:      agc.ActionNone,
	},
	{
		RuleID:          "GOORT-RATCHET-COMP-001",
		RuleVersion:     "1",
		Axis:            "compatibility",
		Title:           "Breaking contract change for existing clients (OldClientToNewServer)",
		Description:     "Operation/App removal, Method/Path change, or OldClientToNewServer BREAKING schema change.",
		TargetKinds:     []string{"OPERATION_REMOVED", "APP_REMOVED", "METHOD_CHANGED", "ROUTE_PATTERN_CHANGED", "FIELD_ADDED", "FIELD_REMOVED", "FIELD_REQUIRED_CHANGED", "FIELD_NULLABLE_CHANGED", "FIELD_OMISSION_CHANGED", "FIELD_TYPE_CHANGED", "WIRE_FORMAT_CHANGED", "VALIDATION_CONSTRAINT_CHANGED", "ACCESS_MODE_CHANGED"},
		DefaultDecision: DecisionBlock,
		Rationale:       "Existing deployed clients will fail against the new server.",
		Coverage:        "bidirectional_schema_ir",
		Remediation:     "Maintain backward compatibility or obtain breaking-change approval.",
		ApprovalKind:    "privileged_compatibility_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-COMP-002",
		RuleVersion:     "1",
		Axis:            "compatibility",
		Title:           "Suspected operation rename or namespace move",
		Description:     "OperationID or AppID change detected via rename/namespace-move candidate alongside removal/addition.",
		TargetKinds:     []string{"SUSPECTED_RENAME", "SUSPECTED_NAMESPACE_MOVE"},
		DefaultDecision: DecisionBlock,
		Rationale:       "ID changes must not silently bypass Contract Ratchet tracking.",
		Coverage:        "rename_candidate_detector",
		Remediation:     "Preserve stable OperationID/AppID or obtain privileged migration approval.",
		ApprovalKind:    "privileged_compatibility_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-COMP-003",
		RuleVersion:     "1",
		Axis:            "compatibility",
		Title:           "Potentially breaking, backward-only breaking, or unknown compatibility",
		Description:     "NewClientToOldServer BREAKING, POTENTIALLY_BREAKING, or UNKNOWN compatibility requires human review.",
		TargetKinds:     []string{"OPERATION_ADDED", "SUCCESS_STATUS_CHANGED", "ERROR_SPEC_ADDED", "ERROR_SPEC_REMOVED", "ERROR_SPEC_CHANGED", "FIELD_ADDED", "PERMISSION_CHANGED"},
		DefaultDecision: DecisionReview,
		Rationale:       "Rolling deployment order or client unknown-field handling must be verified.",
		Coverage:        "bidirectional_schema_ir",
		Remediation:     "Review deployment ordering and client compatibility.",
		ApprovalKind:    "human_compatibility_review",
		NextAction:      agc.ActionEscalateToHuman,
	},
	{
		RuleID:          "GOORT-RATCHET-COMP-004",
		RuleVersion:     "1",
		Axis:            "compatibility",
		Title:           "Bidirectionally compatible change",
		Description:     "Change is COMPATIBLE in both OldClientToNewServer and NewClientToOldServer directions.",
		TargetKinds:     []string{"APP_ADDED"},
		DefaultDecision: DecisionInfo,
		Rationale:       "No wire incompatibility detected within Schema IR assumptions.",
		Coverage:        "bidirectional_schema_ir",
		Remediation:     "None required.",
		ApprovalKind:    "none",
		NextAction:      agc.ActionNone,
	},
	{
		RuleID:          "GOORT-RATCHET-PRIV-001",
		RuleVersion:     "1",
		Axis:            "privacy",
		Title:           "Sensitive classification removed or weakened",
		Description:     "Downgrading a Sensitive[T] field to a plain type weakens log/output redaction guarantees.",
		TargetKinds:     []string{"SENSITIVE_CLASSIFICATION_CHANGED", "WIRE_FORMAT_CHANGED"},
		DefaultDecision: DecisionBlock,
		Rationale:       "Removing Sensitive[T] risks accidental PII/secret exposure.",
		Coverage:        "declared_privacy_classification",
		Remediation:     "Keep Sensitive[T] classification or obtain privileged privacy approval.",
		ApprovalKind:    "privileged_privacy_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-PRIV-002",
		RuleVersion:     "1",
		Axis:            "privacy",
		Title:           "Sensitive classification strengthened",
		Description:     "Upgrading a field to Sensitive[T] strengthens privacy protection.",
		TargetKinds:     []string{"SENSITIVE_CLASSIFICATION_CHANGED"},
		DefaultDecision: DecisionInfo,
		Rationale:       "Adding Sensitive[T] protection is privacy-enhancing.",
		Coverage:        "declared_privacy_classification",
		Remediation:     "None required on privacy axis.",
		ApprovalKind:    "none",
		NextAction:      agc.ActionNone,
	},
	{
		RuleID:          "GOORT-RATCHET-PRIV-003",
		RuleVersion:     "1",
		Axis:            "privacy",
		Title:           "New field lacks explicit privacy classification",
		Description:     "A newly added field has no explicit privacy classification (or is unknown) and requires human review.",
		TargetKinds:     []string{"FIELD_ADDED", "SENSITIVE_CLASSIFICATION_CHANGED"},
		DefaultDecision: DecisionReview,
		SafetyFloor:     true,
		Rationale:       "Plain Go types must not be assumed non-sensitive without explicit review.",
		Coverage:        "declared_privacy_classification",
		Remediation:     "Classify the new field explicitly (e.g., Sensitive[T] if secret/PII, or `goort:\"non_sensitive\"` after human review).",
		ApprovalKind:    "human_review",
		NextAction:      agc.ActionEscalateToHuman,
	},
	{
		RuleID:          "GOORT-RATCHET-PRIV-004",
		RuleVersion:     "1",
		Axis:            "privacy",
		Title:           "Field declared non_sensitive requires human privacy confirmation",
		Description:     "A newly added leaf field declared non_sensitive, or an existing unclassified field declared non_sensitive, requires human review.",
		TargetKinds:     []string{"FIELD_ADDED", "SENSITIVE_CLASSIFICATION_CHANGED"},
		DefaultDecision: DecisionReview,
		SafetyFloor:     true,
		Rationale:       "A classification assertion (possibly authored by an AI agent) must be confirmed by a human.",
		Coverage:        "declared_privacy_classification",
		Remediation:     "Confirm the field carries no secret or personal data.",
		ApprovalKind:    "human_review",
		NextAction:      agc.ActionEscalateToHuman,
	},
	{
		RuleID:          "GOORT-RATCHET-REL-001",
		RuleVersion:     "1",
		Axis:            "reliability",
		Title:           "Effective SRE resource limit removed",
		Description:     "Removing an active deadline, size, or concurrency bound weakens SRE protection.",
		TargetKinds:     []string{"TIMEOUT_CHANGED", "REQUEST_LIMIT_CHANGED", "RESPONSE_LIMIT_CHANGED", "CONCURRENCY_LIMIT_CHANGED", "APP_SETTING_CHANGED"},
		DefaultDecision: DecisionBlock,
		Rationale:       "Unbounded resources violate SRE-by-Design guarantees.",
		Coverage:        "declared_sre_limits",
		Remediation:     "Restore an explicit positive SRE limit or obtain SRE approval.",
		ApprovalKind:    "privileged_sre_approval",
		NextAction:      agc.ActionEscalateToHuman,
		SafetyFloor:     true,
	},
	{
		RuleID:          "GOORT-RATCHET-REL-002",
		RuleVersion:     "1",
		Axis:            "reliability",
		Title:           "SRE profile or resource limit adjusted",
		Description:     "Changing timeout, body/response size limits, concurrency, or reliability profile requires SRE review.",
		TargetKinds:     []string{"PROFILE_CHANGED", "TIMEOUT_CHANGED", "REQUEST_LIMIT_CHANGED", "RESPONSE_LIMIT_CHANGED", "CONCURRENCY_LIMIT_CHANGED", "APP_SETTING_CHANGED"},
		DefaultDecision: DecisionReview,
		Rationale:       "Both raising and lowering limits can impact availability or callers.",
		Coverage:        "declared_sre_limits",
		Remediation:     "Verify SLO impact with human SRE review.",
		ApprovalKind:    "human_sre_review",
		NextAction:      agc.ActionEscalateToHuman,
	},
	{
		RuleID:          "GOORT-RATCHET-VALID-001",
		RuleVersion:     "1",
		Axis:            "validity",
		Title:           "Unclassified contract change or invalid snapshot state",
		Description:     "Contract digest differs without a complete typed semantic explanation, or snapshot/input is invalid.",
		TargetKinds:     []string{"UNCLASSIFIED_CONTRACT_CHANGE"},
		DefaultDecision: DecisionInvalid,
		Rationale:       "Policy Engine cannot safely approve unexplained contract mutations.",
		Coverage:        "diff_coverage_and_validity",
		Remediation:     "Fix invalid contract/snapshot or report missing diff classifier.",
		ApprovalKind:    "not_approvable",
		NextAction:      agc.ActionFix,
		SafetyFloor:     true,
	},
}

// AllRatchetRules returns a sorted copy of all canonical Ratchet rules.
func AllRatchetRules() []RatchetRuleSpec {
	out := make([]RatchetRuleSpec, len(ratchetCatalog))
	for i, r := range ratchetCatalog {
		r.TargetKinds = slices.Clone(r.TargetKinds)
		out[i] = r
	}
	slices.SortFunc(out, func(a, b RatchetRuleSpec) int {
		return strings.Compare(a.RuleID, b.RuleID)
	})
	return out
}

// LookupRatchetRule finds a RatchetRuleSpec by ruleId.
func LookupRatchetRule(ruleID string) (RatchetRuleSpec, bool) {
	for _, r := range ratchetCatalog {
		if r.RuleID == ruleID {
			r.TargetKinds = slices.Clone(r.TargetKinds)
			return r, true
		}
	}
	return RatchetRuleSpec{}, false
}
