package gate

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ProtectedContextSchemaVersion = "goort.gate.context/v1"
	MaxContextFileBytes           = 512 * 1024
)

// BuildContextSpec defines the trusted build parameters from ProtectedContext.
type BuildContextSpec struct {
	GOOS       string   `json:"goos,omitzero"`
	GOARCH     string   `json:"goarch,omitzero"`
	BuildTags  []string `json:"buildTags,omitempty"`
	BuildFlags []string `json:"buildFlags,omitempty"`
}

// ProtectionProof records verifiable GitHub Ruleset / Branch Protection state
// fetched from the GitHub API rather than self-attested by ProtectedContext (A06).
type ProtectionProof struct {
	Source                  string    `json:"source"` // "github_rulesets_api" | "github_branch_protection_api" | "github_api_unprotected"
	Branch                  string    `json:"branch"`
	Protected               bool      `json:"protected"`
	GateAppIDs              []int64   `json:"gateAppIds,omitempty"`
	RequiredStatusChecks    []string  `json:"requiredStatusChecks,omitempty"`
	RequireApprovingReviews bool      `json:"requireApprovingReviews"`
	VerifiedAt              time.Time `json:"verifiedAt,omitzero"`
}

// ProtectedContext represents the trusted execution context supplied by the outer controller.
// It is strictly validated and never allows self-attested elevation to TrustTier 1.
type ProtectedContext struct {
	SchemaVersion             string           `json:"schemaVersion"`
	ExecutionContext          string           `json:"executionContext"` // "local_simulation" | "ci_controller"
	Repository                string           `json:"repository"`
	RepositoryNumericID       int64            `json:"repositoryNumericId"`
	PullRequestNumber         int              `json:"pullRequestNumber"`
	PullRequestAuthorID       int64            `json:"pullRequestAuthorId"`
	PullRequestAuthorLogin    string           `json:"pullRequestAuthorLogin,omitzero"`
	TargetBranch              string           `json:"targetBranch"`
	ApprovedBaseCommit        string           `json:"approvedBaseCommit"`
	IntegrationCommit         string           `json:"integrationCommit,omitzero"`
	CandidateHeadCommit       string           `json:"candidateHeadCommit"`
	EvaluatedTreeDigest       string           `json:"evaluatedTreeDigest,omitzero"`
	BuildContext              BuildContextSpec `json:"buildContext,omitzero"`
	RequiredVerifications     []string         `json:"requiredVerifications,omitempty"`
	RequestedEnforcementLevel EnforcementLevel `json:"requestedEnforcementLevel,omitzero"`
	GitHubProtectionVerified  bool             `json:"githubProtectionVerified,omitzero"`
	AllowBootstrap            bool             `json:"allowBootstrap,omitzero"`
}

// LoadProtectedContextFile strictly loads and validates a ProtectedContext JSON file.
// Symlinks, non-regular files, oversized files, duplicate keys, and unknown fields are rejected.
func LoadProtectedContextFile(path string) (ProtectedContext, error) {
	if strings.TrimSpace(path) == "" {
		return ProtectedContext{}, errors.New("protected context path is empty")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return ProtectedContext{}, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return ProtectedContext{}, fmt.Errorf("refusing symlinked protected context file: %s", path)
	}
	if !st.Mode().IsRegular() {
		return ProtectedContext{}, fmt.Errorf("protected context path is not a regular file: %s", path)
	}
	if st.Size() > MaxContextFileBytes {
		return ProtectedContext{}, fmt.Errorf("protected context file exceeds max size (%d bytes)", MaxContextFileBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ProtectedContext{}, err
	}
	return ParseProtectedContext(raw)
}

// ParseProtectedContext strictly decodes and validates ProtectedContext JSON bytes.
func ParseProtectedContext(raw []byte) (ProtectedContext, error) {
	if !utf8.Valid(raw) {
		return ProtectedContext{}, errors.New("protected context JSON is not valid UTF-8")
	}
	if err := checkNoDuplicateJSONKeys(raw); err != nil {
		return ProtectedContext{}, fmt.Errorf("protected context JSON: %w", err)
	}
	var pc ProtectedContext
	if err := jsonv2.Unmarshal(raw, &pc, jsonv2.RejectUnknownMembers(true)); err != nil {
		return ProtectedContext{}, fmt.Errorf("decode protected context JSON: %w", err)
	}
	if err := ValidateProtectedContext(pc); err != nil {
		return ProtectedContext{}, err
	}
	return pc, nil
}

// ValidateProtectedContext enforces required fields and rejects impossible trust claims.
func ValidateProtectedContext(pc ProtectedContext) error {
	if pc.SchemaVersion != ProtectedContextSchemaVersion {
		return fmt.Errorf("unsupported schemaVersion %q (expected %q)", pc.SchemaVersion, ProtectedContextSchemaVersion)
	}
	switch pc.ExecutionContext {
	case "local_simulation", "ci_controller":
	default:
		return fmt.Errorf("invalid executionContext %q", pc.ExecutionContext)
	}
	if strings.TrimSpace(pc.Repository) == "" || !strings.Contains(pc.Repository, "/") {
		return fmt.Errorf("repository must be in owner/name form, got %q", pc.Repository)
	}
	if pc.RepositoryNumericID <= 0 {
		return fmt.Errorf("repositoryNumericId must be > 0, got %d", pc.RepositoryNumericID)
	}
	if pc.PullRequestNumber <= 0 {
		return fmt.Errorf("pullRequestNumber must be > 0, got %d", pc.PullRequestNumber)
	}
	if pc.PullRequestAuthorID <= 0 {
		return fmt.Errorf("pullRequestAuthorId must be > 0, got %d", pc.PullRequestAuthorID)
	}
	if strings.TrimSpace(pc.TargetBranch) == "" {
		return errors.New("targetBranch must not be empty")
	}
	if strings.TrimSpace(pc.ApprovedBaseCommit) == "" {
		return errors.New("approvedBaseCommit must not be empty")
	}
	if strings.TrimSpace(pc.CandidateHeadCommit) == "" {
		return errors.New("candidateHeadCommit must not be empty")
	}
	if pc.ExecutionContext == "local_simulation" && pc.GitHubProtectionVerified {
		return errors.New("local_simulation context cannot claim githubProtectionVerified=true")
	}
	if err := ValidateBuildContext(pc.BuildContext); err != nil {
		return err
	}
	return nil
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
