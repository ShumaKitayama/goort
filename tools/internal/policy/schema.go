package policy

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	PolicySchemaVersion        = "goort.policy/v1"
	PolicyRuleSetVersion       = "goort.ratchet.rules/v1"
	PolicyEvalSemanticsVersion = "goort.ratchet.eval/v2"
	MaxPolicyFileBytes         = 1024 * 1024
)

type Decision string

const (
	DecisionInvalid       Decision = "INVALID"
	DecisionBlock         Decision = "BLOCK"
	DecisionReview        Decision = "REVIEW"
	DecisionPass          Decision = "PASS"
	DecisionInfo          Decision = "INFO"
	DecisionNotApplicable Decision = "NOT_APPLICABLE"
)

// ApprovedPermission records an explicitly allowed permission scope for reuse.
type ApprovedPermission struct {
	EntrypointID string `json:"entrypointId"`
	Permission   string `json:"permission"`
	AccessLevel  string `json:"accessLevel,omitzero"`
}

// PrivilegedApprover identifies a GitHub user authorized to approve BLOCK-level changes.
type PrivilegedApprover struct {
	UserID int64  `json:"userId"`
	Login  string `json:"login,omitzero"`
	Role   string `json:"role,omitzero"`
}

// CompatibilityAssumptions records explicit client assumptions.
type CompatibilityAssumptions struct {
	AllowUnknownOutputFields bool `json:"allowUnknownOutputFields,omitzero"`
}

// PolicyConfig defines the deterministic Contract Ratchet policy configuration.
type PolicyConfig struct {
	PolicySchemaVersion      string                   `json:"policySchemaVersion"`
	RuleSetVersion           string                   `json:"ruleSetVersion"`
	EvalSemanticsVersion     string                   `json:"evalSemanticsVersion,omitzero"`
	Profile                  string                   `json:"profile"`
	ApprovedPermissions      []ApprovedPermission     `json:"approvedPermissions,omitempty"`
	PrivilegedApprovers      []PrivilegedApprover     `json:"privilegedApprovers,omitempty"`
	RequiredVerifications    []string                 `json:"requiredVerifications,omitempty"`
	CompatibilityAssumptions CompatibilityAssumptions `json:"compatibilityAssumptions"`
	RuleOverrides            map[string]Decision      `json:"ruleOverrides,omitempty"`
}

// BuiltinDefaultPolicy returns the conservative built-in Default Policy.
func BuiltinDefaultPolicy() PolicyConfig {
	return PolicyConfig{
		PolicySchemaVersion: PolicySchemaVersion,
		RuleSetVersion:      PolicyRuleSetVersion,
		Profile:             "conservative-default",
		ApprovedPermissions: []ApprovedPermission{},
		RuleOverrides:       map[string]Decision{},
	}
}

// LoadPolicyFile strictly parses and validates an external `.goort/policy.json` file.
// It rejects symlinks, duplicate keys, unknown members, and safety-floor downgrades.
func LoadPolicyFile(path string) (PolicyConfig, error) {
	if strings.TrimSpace(path) == "" {
		return PolicyConfig{}, errors.New("policy file path is empty")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return PolicyConfig{}, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return PolicyConfig{}, fmt.Errorf("refusing symlinked policy file: %s", path)
	}
	if !st.Mode().IsRegular() {
		return PolicyConfig{}, fmt.Errorf("policy path is not a regular file: %s", path)
	}
	if st.Size() > MaxPolicyFileBytes {
		return PolicyConfig{}, fmt.Errorf("policy file exceeds max size (%d bytes)", MaxPolicyFileBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return PolicyConfig{}, err
	}
	return ParsePolicyJSON(raw)
}

// ParsePolicyJSON strictly decodes and validates PolicyConfig JSON bytes.
func ParsePolicyJSON(raw []byte) (PolicyConfig, error) {
	if !utf8.Valid(raw) {
		return PolicyConfig{}, errors.New("policy JSON is not valid UTF-8")
	}
	if err := checkNoDuplicateJSONKeys(raw); err != nil {
		return PolicyConfig{}, fmt.Errorf("policy JSON: %w", err)
	}
	var cfg PolicyConfig
	if err := jsonv2.Unmarshal(raw, &cfg, jsonv2.RejectUnknownMembers(true)); err != nil {
		return PolicyConfig{}, fmt.Errorf("decode policy JSON: %w", err)
	}
	if err := ValidatePolicyConfig(cfg); err != nil {
		return PolicyConfig{}, err
	}
	return cfg, nil
}

// KnownVerificationIDs lists all verification check IDs supported by the Outer Harness Gate (A08).
var KnownVerificationIDs = map[string]bool{
	"runtime_registry_parity": true,
	"independent_tests":       true,
}

// ValidateRequiredVerifications rejects unknown or empty verification IDs so typos or
// unsupported IDs cannot silently pass (A08).
func ValidateRequiredVerifications(ids []string) error {
	for _, id := range ids {
		if !KnownVerificationIDs[id] {
			return fmt.Errorf("unknown required verification id %q", id)
		}
	}
	return nil
}

// ValidatePolicyConfig enforces schema versions, rule existence, and built-in safety floors.
func ValidatePolicyConfig(cfg PolicyConfig) error {
	if cfg.PolicySchemaVersion != PolicySchemaVersion {
		return fmt.Errorf("unsupported policySchemaVersion %q (expected %q)", cfg.PolicySchemaVersion, PolicySchemaVersion)
	}
	if cfg.RuleSetVersion != PolicyRuleSetVersion {
		return fmt.Errorf("unsupported ruleSetVersion %q (expected %q)", cfg.RuleSetVersion, PolicyRuleSetVersion)
	}
	if cfg.EvalSemanticsVersion != "" && cfg.EvalSemanticsVersion != PolicyEvalSemanticsVersion {
		return fmt.Errorf("unsupported evalSemanticsVersion %q (expected %q)", cfg.EvalSemanticsVersion, PolicyEvalSemanticsVersion)
	}
	if cfg.Profile != "conservative-default" && cfg.Profile != "strict" {
		return fmt.Errorf("unsupported policy profile %q", cfg.Profile)
	}
	if err := ValidateRequiredVerifications(cfg.RequiredVerifications); err != nil {
		return err
	}
	for i, pa := range cfg.PrivilegedApprovers {
		if pa.UserID <= 0 {
			return fmt.Errorf("privilegedApprovers[%d]: userId must be > 0", i)
		}
	}
	for ruleID, dec := range cfg.RuleOverrides {
		spec, ok := LookupRatchetRule(ruleID)
		if !ok {
			return fmt.Errorf("unknown ruleId %q in ruleOverrides", ruleID)
		}
		switch dec {
		case DecisionBlock, DecisionReview, DecisionInfo:
		default:
			return fmt.Errorf("invalid override decision %q for rule %q", dec, ruleID)
		}
		if spec.SafetyFloor && decisionRank(dec) < decisionRank(spec.DefaultDecision) {
			return fmt.Errorf("cannot weaken built-in safety floor rule %q from %s to %s", ruleID, spec.DefaultDecision, dec)
		}
	}
	return nil
}

func decisionRank(d Decision) int {
	switch d {
	case DecisionInvalid:
		return 4
	case DecisionBlock:
		return 3
	case DecisionReview:
		return 2
	case DecisionPass, DecisionInfo:
		return 1
	case DecisionNotApplicable:
		return 0
	default:
		return 4
	}
}

func normalizePolicyConfig(cfg PolicyConfig) PolicyConfig {
	out := cfg
	out.ApprovedPermissions = slices.Clone(cfg.ApprovedPermissions)
	slices.SortFunc(out.ApprovedPermissions, func(a, b ApprovedPermission) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.Permission, b.Permission); c != 0 {
			return c
		}
		return strings.Compare(a.AccessLevel, b.AccessLevel)
	})
	out.PrivilegedApprovers = slices.Clone(cfg.PrivilegedApprovers)
	slices.SortFunc(out.PrivilegedApprovers, func(a, b PrivilegedApprover) int {
		if a.UserID < b.UserID {
			return -1
		}
		if a.UserID > b.UserID {
			return 1
		}
		if c := strings.Compare(a.Login, b.Login); c != 0 {
			return c
		}
		return strings.Compare(a.Role, b.Role)
	})
	out.RequiredVerifications = slices.Clone(cfg.RequiredVerifications)
	slices.Sort(out.RequiredVerifications)
	out.RequiredVerifications = slices.Compact(out.RequiredVerifications)
	return out
}

func checkNoDuplicateJSONKeys(raw []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	type frame struct {
		isObj bool
		keys  map[string]struct{}
		needV bool
	}
	var stack []frame
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		switch tok.Kind() {
		case '{':
			if len(stack) > 32 {
				return errors.New("JSON nesting depth exceeds limit (32)")
			}
			if len(stack) > 0 && stack[len(stack)-1].isObj && stack[len(stack)-1].needV {
				stack[len(stack)-1].needV = false
			}
			stack = append(stack, frame{isObj: true, keys: make(map[string]struct{})})
		case '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case '[':
			if len(stack) > 32 {
				return errors.New("JSON nesting depth exceeds limit (32)")
			}
			if len(stack) > 0 && stack[len(stack)-1].isObj && stack[len(stack)-1].needV {
				stack[len(stack)-1].needV = false
			}
			stack = append(stack, frame{isObj: false})
		case ']':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			if len(stack) > 0 && stack[len(stack)-1].isObj {
				top := &stack[len(stack)-1]
				if !top.needV {
					k := tok.String()
					if _, dup := top.keys[k]; dup {
						return fmt.Errorf("duplicate JSON key %q", k)
					}
					top.keys[k] = struct{}{}
					top.needV = true
				} else {
					top.needV = false
				}
			}
		}
	}
	return nil
}
