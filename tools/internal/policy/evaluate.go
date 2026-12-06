package policy

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

type ApprovalState string

const (
	ApprovalNotRequired  ApprovalState = "NOT_REQUIRED"
	ApprovalRequired     ApprovalState = "REQUIRED"
	ApprovalNotEvaluated ApprovalState = "NOT_EVALUATED"
)

// AxisSummary records the aggregated decision per governance axis.
type AxisSummary struct {
	Security      Decision `json:"security"`
	Compatibility Decision `json:"compatibility"`
	Privacy       Decision `json:"privacy"`
	Reliability   Decision `json:"reliability"`
}

// Finding records a single rule evaluation on a ChangeEvent or RenameCandidate.
type Finding struct {
	RuleID        string                             `json:"ruleId"`
	Axis          string                             `json:"axis"`
	Decision      Decision                           `json:"decision"`
	ChangeID      string                             `json:"changeId,omitempty"`
	EntrypointID  string                             `json:"entrypointId"`
	OperationID   string                             `json:"operationId,omitempty"`
	ContractPath  string                             `json:"contractPath"`
	Before        any                                `json:"before,omitempty"`
	After         any                                `json:"after,omitempty"`
	Compatibility contracts.DirectionalCompatibility `json:"compatibility"`
	Evidence      agc.Evidence                       `json:"evidence"`
	Coverage      string                             `json:"coverage"`
	Assumptions   []string                           `json:"assumptions,omitempty"`
	Remediation   string                             `json:"remediation"`
	NextAction    agc.NextAction                     `json:"nextAction"`
}

// ApprovalRequirement specifies what human/privileged approval is needed for a Finding.
type ApprovalRequirement struct {
	RequirementID  string   `json:"requirementId"`
	Decision       Decision `json:"decision"`
	RuleID         string   `json:"ruleId"`
	EntrypointID   string   `json:"entrypointId"`
	OperationID    string   `json:"operationId,omitempty"`
	ChangeID       string   `json:"changeId,omitempty"`
	ApprovalType   string   `json:"approvalType"`
	ReasonRequired bool     `json:"reasonRequired"`
}

// PolicyResult is the deterministic output of the 4-axis Policy Engine.
type PolicyResult struct {
	Validity             string                `json:"validity"`
	Decision             Decision              `json:"decision"`
	ApprovalState        ApprovalState         `json:"approvalState"`
	PolicySource         string                `json:"policySource"`
	PolicyDigest         string                `json:"policyDigest"`
	EvalSemanticsVersion string                `json:"evalSemanticsVersion"`
	Axes                 AxisSummary           `json:"axes"`
	Findings             []Finding             `json:"findings"`
	ApprovalRequirements []ApprovalRequirement `json:"approvalRequirements"`
}

// Evaluate evaluates a validated DiffResult against cfg across Security, Compatibility, Privacy, and Reliability.
func Evaluate(diff contracts.DiffResult, cfg PolicyConfig, policySource string) PolicyResult {
	if policySource == "" {
		policySource = "builtin"
	}
	res := PolicyResult{
		Validity:             diff.Validity,
		Decision:             DecisionPass,
		ApprovalState:        ApprovalNotRequired,
		PolicySource:         policySource,
		PolicyDigest:         ComputePolicyDigest(cfg),
		EvalSemanticsVersion: PolicyEvalSemanticsVersion,
		Axes: AxisSummary{
			Security:      DecisionNotApplicable,
			Compatibility: DecisionNotApplicable,
			Privacy:       DecisionNotApplicable,
			Reliability:   DecisionNotApplicable,
		},
		Findings:             []Finding{},
		ApprovalRequirements: []ApprovalRequirement{},
	}

	if diff.Validity != "VALID" {
		res.Validity = "INVALID"
		res.Decision = DecisionInvalid
		res.ApprovalState = ApprovalNotEvaluated
		return res
	}

	for _, ch := range diff.Changes {
		res.Findings = append(res.Findings, evaluateChange(ch, cfg)...)
	}
	for _, rc := range diff.RenameCandidates {
		res.Findings = append(res.Findings, evaluateRenameCandidate(rc, cfg)...)
	}

	slices.SortFunc(res.Findings, func(a, b Finding) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		if c := strings.Compare(a.ChangeID, b.ChangeID); c != 0 {
			return c
		}
		if c := strings.Compare(a.Axis, b.Axis); c != 0 {
			return c
		}
		return strings.Compare(a.RuleID, b.RuleID)
	})

	reqIdx := 0
	for _, f := range res.Findings {
		switch f.Axis {
		case "security":
			res.Axes.Security = worstAxisDecision(res.Axes.Security, f.Decision)
		case "compatibility":
			res.Axes.Compatibility = worstAxisDecision(res.Axes.Compatibility, f.Decision)
		case "privacy":
			res.Axes.Privacy = worstAxisDecision(res.Axes.Privacy, f.Decision)
		case "reliability":
			res.Axes.Reliability = worstAxisDecision(res.Axes.Reliability, f.Decision)
		}

		if f.Decision == DecisionInvalid {
			res.Validity = "INVALID"
		}
		if decisionRank(f.Decision) > decisionRank(res.Decision) {
			res.Decision = f.Decision
		}

		if f.Decision == DecisionBlock || f.Decision == DecisionReview {
			reqIdx++
			spec, _ := LookupRatchetRule(f.RuleID)
			appType := spec.ApprovalKind
			if appType == "" {
				appType = "human_review"
			}
			res.ApprovalRequirements = append(res.ApprovalRequirements, ApprovalRequirement{
				RequirementID:  fmt.Sprintf("req-%04d", reqIdx),
				Decision:       f.Decision,
				RuleID:         f.RuleID,
				EntrypointID:   f.EntrypointID,
				OperationID:    f.OperationID,
				ChangeID:       f.ChangeID,
				ApprovalType:   appType,
				ReasonRequired: f.Decision == DecisionBlock,
			})
		}
	}

	if res.Decision == DecisionInvalid {
		res.ApprovalState = ApprovalNotEvaluated
	} else if len(res.ApprovalRequirements) > 0 {
		res.ApprovalState = ApprovalRequired
	}

	return res
}

func worstAxisDecision(cur, next Decision) Decision {
	if cur == DecisionNotApplicable {
		return next
	}
	if decisionRank(next) >= decisionRank(cur) {
		return next
	}
	return cur
}

func makeFinding(ruleID string, ch contracts.ChangeEvent, cfg PolicyConfig, extraAssumptions []string) Finding {
	spec, _ := LookupRatchetRule(ruleID)
	dec := spec.DefaultDecision
	if ov, ok := cfg.RuleOverrides[ruleID]; ok && decisionRank(ov) >= decisionRank(dec) {
		dec = ov
	}
	nextAction := spec.NextAction
	if dec == DecisionBlock || dec == DecisionReview {
		nextAction = agc.ActionEscalateToHuman
	} else if dec == DecisionInvalid {
		nextAction = agc.ActionFix
	} else if dec == DecisionInfo {
		nextAction = agc.ActionNone
	}
	assumptions := slices.Clone(ch.Compatibility.Assumptions)
	assumptions = append(assumptions, extraAssumptions...)
	return Finding{
		RuleID:        spec.RuleID,
		Axis:          spec.Axis,
		Decision:      dec,
		ChangeID:      ch.ChangeID,
		EntrypointID:  ch.EntrypointID,
		OperationID:   ch.OperationID,
		ContractPath:  ch.ContractPath,
		Before:        ch.Before,
		After:         ch.After,
		Compatibility: ch.Compatibility,
		Evidence:      ch.Evidence,
		Coverage:      spec.Coverage,
		Assumptions:   assumptions,
		Remediation:   spec.Remediation,
		NextAction:    nextAction,
	}
}

func evaluateChange(ch contracts.ChangeEvent, cfg PolicyConfig) []Finding {
	if ch.Kind == "UNCLASSIFIED_CONTRACT_CHANGE" {
		return []Finding{makeFinding("GOORT-RATCHET-VALID-001", ch, cfg, nil)}
	}

	var out []Finding

	// 1. Security Axis
	if sf, ok := evalSecurityChange(ch, cfg); ok {
		out = append(out, sf)
	}

	// 2. Compatibility Axis
	out = append(out, evalCompatibilityChange(ch, cfg))

	// 3. Privacy Axis
	if pf, ok := evalPrivacyChange(ch, cfg); ok {
		out = append(out, pf)
	}

	// 4. Reliability Axis
	if rf, ok := evalReliabilityChange(ch, cfg); ok {
		out = append(out, rf)
	}

	return out
}

func evalSecurityChange(ch contracts.ChangeEvent, cfg PolicyConfig) (Finding, bool) {
	switch ch.Kind {
	case "ACCESS_MODE_CHANGED":
		oldLvl, _ := ch.Before.(string)
		newLvl, _ := ch.After.(string)
		if accessRank(newLvl) < accessRank(oldLvl) {
			return makeFinding("GOORT-RATCHET-SEC-001", ch, cfg, nil), true
		}
		return makeFinding("GOORT-RATCHET-SEC-005", ch, cfg, nil), true

	case "PERMISSION_CHANGED":
		oldPerm, _ := ch.Before.(string)
		newPerm, _ := ch.After.(string)
		if oldPerm != "" {
			// Removing or changing an existing permission is always BLOCK.
			return makeFinding("GOORT-RATCHET-SEC-002", ch, cfg, nil), true
		}
		if newPerm != "" {
			if isApprovedPermission(cfg, ch.EntrypointID, newPerm) {
				return makeFinding("GOORT-RATCHET-SEC-005", ch, cfg, []string{"permission explicitly listed in policy.approvedPermissions"}), true
			}
			return makeFinding("GOORT-RATCHET-SEC-004", ch, cfg, nil), true
		}
		return Finding{}, false

	case "CSRF_CONTRACT_CHANGED":
		return makeFinding("GOORT-RATCHET-SEC-003", ch, cfg, nil), true

	case "OPERATION_ADDED":
		return makeFinding("GOORT-RATCHET-SEC-004", ch, cfg, nil), true

	default:
		return Finding{}, false
	}
}

func accessRank(lvl string) int {
	switch lvl {
	case "public":
		return 0
	case "auth":
		return 1
	case "tenant":
		return 2
	default:
		return 0
	}
}

func isApprovedPermission(cfg PolicyConfig, epID, perm string) bool {
	for _, ap := range cfg.ApprovedPermissions {
		if (ap.EntrypointID == "" || ap.EntrypointID == epID) && ap.Permission == perm {
			return true
		}
	}
	return false
}

func evalCompatibilityChange(ch contracts.ChangeEvent, cfg PolicyConfig) Finding {
	compat := ch.Compatibility
	var extraAssumptions []string
	// AllowUnknownOutputFields ONLY means old clients ignore unknown fields from the new server
	// (OldClientToNewServer). It NEVER relaxes NewClientToOldServer compatibility.
	if cfg.CompatibilityAssumptions.AllowUnknownOutputFields && ch.Kind == "FIELD_ADDED" && strings.HasPrefix(ch.ContractPath, "output.") {
		compat.OldClientToNewServer = contracts.CompatCompatible
		ch.Compatibility = compat
		extraAssumptions = append(extraAssumptions, "allowUnknownOutputFields applied to oldClientToNewServer only")
	}

	switch ch.Kind {
	case "OPERATION_REMOVED", "APP_REMOVED", "METHOD_CHANGED", "ROUTE_PATTERN_CHANGED":
		return makeFinding("GOORT-RATCHET-COMP-001", ch, cfg, extraAssumptions)
	}
	if compat.OldClientToNewServer == contracts.CompatBreaking {
		return makeFinding("GOORT-RATCHET-COMP-001", ch, cfg, extraAssumptions)
	}
	if compat.NewClientToOldServer == contracts.CompatBreaking ||
		compat.OldClientToNewServer == contracts.CompatPotentiallyBreaking ||
		compat.NewClientToOldServer == contracts.CompatPotentiallyBreaking ||
		compat.OldClientToNewServer == contracts.CompatUnknown ||
		compat.NewClientToOldServer == contracts.CompatUnknown {
		return makeFinding("GOORT-RATCHET-COMP-003", ch, cfg, extraAssumptions)
	}
	return makeFinding("GOORT-RATCHET-COMP-004", ch, cfg, extraAssumptions)
}

func evalPrivacyChange(ch contracts.ChangeEvent, cfg PolicyConfig) (Finding, bool) {
	switch ch.Kind {
	case "FIELD_ADDED":
		if nf, ok := ch.After.(schema.FieldSchema); ok {
			switch {
			case nf.Privacy.IsUnclassified():
				return makeFinding("GOORT-RATCHET-PRIV-003", ch, cfg, []string{"added field has no explicit privacy classification; plain Go types are never assumed non-sensitive"}), true
			case nf.Privacy == schema.PrivacySensitive:
				return makeFinding("GOORT-RATCHET-PRIV-002", ch, cfg, nil), true
			case nf.Privacy == schema.PrivacyNonSensitive && nf.WireFormat != schema.WireObject && nf.WireFormat != schema.WireArray:
				return makeFinding("GOORT-RATCHET-PRIV-004", ch, cfg, []string{"newly added leaf field declared non_sensitive requires human privacy review"}), true
			}
		}
		return Finding{}, false

	case "SENSITIVE_CLASSIFICATION_CHANGED":
		if oldP, ok := ch.Before.(schema.PrivacyClass); ok {
			newP, _ := ch.After.(schema.PrivacyClass)
			switch {
			case oldP == schema.PrivacySensitive && newP != schema.PrivacySensitive:
				return makeFinding("GOORT-RATCHET-PRIV-001", ch, cfg, nil), true
			case oldP != schema.PrivacySensitive && newP == schema.PrivacySensitive:
				return makeFinding("GOORT-RATCHET-PRIV-002", ch, cfg, nil), true
			case oldP == schema.PrivacyNonSensitive && newP.IsUnclassified():
				return makeFinding("GOORT-RATCHET-PRIV-003", ch, cfg, []string{"explicit non_sensitive classification was removed (now unclassified)"}), true
			case oldP.IsUnclassified() && newP == schema.PrivacyNonSensitive:
				return makeFinding("GOORT-RATCHET-PRIV-004", ch, cfg, nil), true
			}
		}
		// Operation-level sensitiveInputFields list changed
		oldSlice, ok1 := ch.Before.([]string)
		newSlice, ok2 := ch.After.([]string)
		if ok1 && ok2 {
			for _, f := range oldSlice {
				if !slices.Contains(newSlice, f) {
					return makeFinding("GOORT-RATCHET-PRIV-001", ch, cfg, nil), true
				}
			}
			return makeFinding("GOORT-RATCHET-PRIV-002", ch, cfg, nil), true
		}
		return makeFinding("GOORT-RATCHET-PRIV-001", ch, cfg, nil), true

	case "WIRE_FORMAT_CHANGED":
		oldW, _ := ch.Before.(schema.WireFormat)
		newW, _ := ch.After.(schema.WireFormat)
		if oldW == schema.WireSensitiveString && newW != schema.WireSensitiveString {
			return makeFinding("GOORT-RATCHET-PRIV-001", ch, cfg, nil), true
		}
		return Finding{}, false

	default:
		return Finding{}, false
	}
}

func evalReliabilityChange(ch contracts.ChangeEvent, cfg PolicyConfig) (Finding, bool) {
	switch ch.Kind {
	case "TIMEOUT_CHANGED", "REQUEST_LIMIT_CHANGED", "RESPONSE_LIMIT_CHANGED", "CONCURRENCY_LIMIT_CHANGED", "PROFILE_CHANGED", "APP_SETTING_CHANGED":
		if ch.Before != nil && ch.After == nil {
			return makeFinding("GOORT-RATCHET-REL-001", ch, cfg, nil), true
		}
		return makeFinding("GOORT-RATCHET-REL-002", ch, cfg, nil), true
	default:
		return Finding{}, false
	}
}

func evaluateRenameCandidate(rc contracts.RenameCandidate, cfg PolicyConfig) []Finding {
	spec, _ := LookupRatchetRule("GOORT-RATCHET-COMP-002")
	dec := spec.DefaultDecision
	if ov, ok := cfg.RuleOverrides[spec.RuleID]; ok && decisionRank(ov) >= decisionRank(dec) {
		dec = ov
	}
	return []Finding{{
		RuleID:       spec.RuleID,
		Axis:         spec.Axis,
		Decision:     dec,
		EntrypointID: rc.ToEntrypointID,
		OperationID:  rc.ToOperationID,
		ContractPath: "operation.identity",
		Before:       rc.FromEntrypointID + "/" + rc.FromOperationID,
		After:        rc.ToEntrypointID + "/" + rc.ToOperationID,
		Compatibility: contracts.DirectionalCompatibility{
			OldClientToNewServer: contracts.CompatBreaking,
			NewClientToOldServer: contracts.CompatBreaking,
		},
		Evidence: agc.Evidence{
			Kind:        agc.EvidenceStatic,
			Enforcement: agc.EnforcementUnknown,
			Coverage:    spec.Coverage,
		},
		Coverage:    spec.Coverage,
		Remediation: spec.Remediation,
		NextAction:  agc.ActionEscalateToHuman,
	}}
}
