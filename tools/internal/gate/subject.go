package gate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

const ApprovalSubjectSchemaVersion = "goort.approval.subject/v1"

// ApprovalSubject binds all 17 required fields of a Contract Ratchet approval tuple (§14).
type ApprovalSubject struct {
	SchemaVersion                 string   `json:"schemaVersion"`
	RepositoryIdentity            string   `json:"repositoryIdentity"`
	RepositoryNumericID           int64    `json:"repositoryNumericId"`
	PullRequestIdentity           string   `json:"pullRequestIdentity"`
	TargetBranch                  string   `json:"targetBranch"`
	ApprovedBaseCommit            string   `json:"approvedBaseCommit"`
	CandidateHeadCommit           string   `json:"candidateHeadCommit"`
	EvaluatedCandidateTreeDigest  string   `json:"evaluatedCandidateTreeDigest"`
	BaselineAggregateDigest       string   `json:"baselineAggregateDigest"`
	CandidateAggregateDigest      string   `json:"candidateAggregateDigest"`
	ChangeSetDigest               string   `json:"changeSetDigest"`
	PolicyDigest                  string   `json:"policyDigest"`
	BuildContextDigest            string   `json:"buildContextDigest"`
	TrustedVerifierIdentity       string   `json:"trustedVerifierIdentity"`
	EvalSemanticsVersion          string   `json:"evalSemanticsVersion"`
	RequiredVerificationSetDigest string   `json:"requiredVerificationSetDigest"`
	ApprovalRequirements          []string `json:"approvalRequirements"`
}

// ComputeRequiredVerificationSetDigest computes a deterministic SHA-256 over sorted, deduplicated
// required verification IDs.
func ComputeRequiredVerificationSetDigest(verifications []string) string {
	norm := normalizeStringSet(verifications)
	h := sha256.New()
	writeLenStr(h, "goort.required.verifications/v1")
	writeLenInt64(h, int64(len(norm)))
	for _, v := range norm {
		writeLenStr(h, v)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// ComputeApprovalSubjectDigest computes the canonical SHA-256 digest over all 17 fields
// using length-prefixed canonical byte encoding.
func ComputeApprovalSubjectDigest(s ApprovalSubject) string {
	reqs := normalizeStringSet(s.ApprovalRequirements)
	schemaVer := s.SchemaVersion
	if schemaVer == "" {
		schemaVer = ApprovalSubjectSchemaVersion
	}

	h := sha256.New()
	writeLenStr(h, schemaVer)
	writeLenStr(h, s.RepositoryIdentity)
	writeLenInt64(h, s.RepositoryNumericID)
	writeLenStr(h, s.PullRequestIdentity)
	writeLenStr(h, s.TargetBranch)
	writeLenStr(h, s.ApprovedBaseCommit)
	writeLenStr(h, s.CandidateHeadCommit)
	writeLenStr(h, s.EvaluatedCandidateTreeDigest)
	writeLenStr(h, s.BaselineAggregateDigest)
	writeLenStr(h, s.CandidateAggregateDigest)
	writeLenStr(h, s.ChangeSetDigest)
	writeLenStr(h, s.PolicyDigest)
	writeLenStr(h, s.BuildContextDigest)
	writeLenStr(h, s.TrustedVerifierIdentity)
	writeLenStr(h, s.EvalSemanticsVersion)
	writeLenStr(h, s.RequiredVerificationSetDigest)
	writeLenInt64(h, int64(len(reqs)))
	for _, r := range reqs {
		writeLenStr(h, r)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// FormatPullRequestIdentity returns the canonical PR identity string.
func FormatPullRequestIdentity(prNumber int) string {
	return fmt.Sprintf("pr#%d", prNumber)
}

func normalizeStringSet(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
