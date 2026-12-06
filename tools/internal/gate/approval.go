package gate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

const (
	ReviewStateApproved         = "APPROVED"
	ReviewStateDismissed        = "DISMISSED"
	ReviewStateChangesRequested = "CHANGES_REQUESTED"
	ReviewStateCommented        = "COMMENTED"
	ReviewStatePending          = "PENDING"

	ProviderKindGitHubAPI       = "github_api"
	ProviderKindLocalSimulation = "local_simulation"
)

// ParsedApproval represents a strictly parsed GOORT-APPROVAL block from a review body.
type ParsedApproval struct {
	SubjectDigest string   `json:"subjectDigest"`
	Requirements  []string `json:"requirements"`
	Reason        string   `json:"reason,omitzero"`
}

// ReviewRecord is a normalized PR review record from a ReviewProvider.
type ReviewRecord struct {
	ReviewID           int64     `json:"reviewId"`
	State              string    `json:"state"`
	CommitID           string    `json:"commitId"`
	ReviewerID         int64     `json:"reviewerId"`
	ReviewerLogin      string    `json:"reviewerLogin"`
	ReviewerType       string    `json:"reviewerType"`       // "User" | "Bot" | "Organization"
	ReviewerPermission string    `json:"reviewerPermission"` // "admin" | "maintain" | "write" | "triage" | "read" | "none" | "unknown"
	Body               string    `json:"body"`
	SubmittedAt        time.Time `json:"submittedAt"`
	ProviderKind       string    `json:"providerKind"`
}

// RequirementApproval records the verification outcome for a single ApprovalRequirement.
type RequirementApproval struct {
	RequirementID  string `json:"requirementId"`
	Decision       string `json:"decision"`
	Satisfied      bool   `json:"satisfied"`
	ApproverID     int64  `json:"approverId,omitzero"`
	ApproverLogin  string `json:"approverLogin,omitzero"`
	Reason         string `json:"reason,omitzero"`
	RejectionCause string `json:"rejectionCause,omitzero"`
}

// ApprovalEvaluation summarizes the Approval Resolver outcome.
type ApprovalEvaluation struct {
	Status                  CheckStatus           `json:"status"`
	Simulated               bool                  `json:"simulated"`
	SubjectDigest           string                `json:"subjectDigest"`
	TotalRequirements       int                   `json:"totalRequirements"`
	SatisfiedCount          int                   `json:"satisfiedCount"`
	UnsatisfiedRequirements []string              `json:"unsatisfiedRequirements"`
	Details                 []RequirementApproval `json:"details,omitempty"`
	RejectedReviews         []string              `json:"rejectedReviews,omitempty"`
}

// ParseApprovalBlock strictly parses a structured GOORT-APPROVAL: block from a review body (§16).
// Returns (parsed, found, err). Rejects duplicate blocks, duplicate keys, unknown keys,
// malformed sha256 digests, and empty requirement lists.
func ParseApprovalBlock(body string) (ParsedApproval, bool, error) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	startIdx := -1
	blockCount := 0
	for i, rawLine := range lines {
		if strings.TrimSpace(rawLine) == "GOORT-APPROVAL:" {
			blockCount++
			if startIdx == -1 {
				startIdx = i
			}
		}
	}
	if blockCount == 0 {
		return ParsedApproval{}, false, nil
	}
	if blockCount > 1 {
		return ParsedApproval{}, true, errors.New("multiple GOORT-APPROVAL blocks are forbidden")
	}

	var out ParsedApproval
	seenKeys := make(map[string]bool)
	for i := startIdx + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Block ends if a non-indented line follows
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			break
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			return ParsedApproval{}, true, fmt.Errorf("invalid approval line: %q", trimmed)
		}
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if seenKeys[key] {
			return ParsedApproval{}, true, fmt.Errorf("duplicate key %q in GOORT-APPROVAL block", key)
		}
		seenKeys[key] = true

		switch key {
		case "subjectDigest":
			if !isValidSHA256Digest(val) {
				return ParsedApproval{}, true, fmt.Errorf("invalid subjectDigest %q", val)
			}
			out.SubjectDigest = val
		case "requirements":
			reqs, err := parseInlineStringList(val)
			if err != nil {
				return ParsedApproval{}, true, err
			}
			out.Requirements = reqs
		case "reason":
			out.Reason = strings.Trim(val, `"'`)
		default:
			return ParsedApproval{}, true, fmt.Errorf("unknown key %q in GOORT-APPROVAL block", key)
		}
	}

	if out.SubjectDigest == "" {
		return ParsedApproval{}, true, errors.New("GOORT-APPROVAL missing subjectDigest")
	}
	if len(out.Requirements) == 0 {
		return ParsedApproval{}, true, errors.New("GOORT-APPROVAL missing requirements")
	}
	return out, true, nil
}

func isValidSHA256Digest(s string) bool {
	hexPart, ok := strings.CutPrefix(s, "sha256:")
	if !ok || len(hexPart) != 64 {
		return false
	}
	for i := range len(hexPart) {
		c := hexPart[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func parseInlineStringList(val string) ([]string, error) {
	if !strings.HasPrefix(val, "[") || !strings.HasSuffix(val, "]") {
		return nil, fmt.Errorf("requirements must be an inline list [id1, id2], got %q", val)
	}
	inner := strings.TrimSpace(val[1 : len(val)-1])
	if inner == "" {
		return nil, errors.New("requirements list must not be empty")
	}
	var out []string
	for part := range strings.SplitSeq(inner, ",") {
		item := strings.TrimSpace(strings.Trim(part, `"'`))
		if item == "" {
			return nil, errors.New("requirements list contains empty element")
		}
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out, nil
}

// ResolveApprovals evaluates normalized PR reviews against the canonical ApprovalSubject
// and Policy requirements (§15–§18).
func ResolveApprovals(
	subject ApprovalSubject,
	requirements []policy.ApprovalRequirement,
	cfg policy.PolicyConfig,
	pc ProtectedContext,
	reviews []ReviewRecord,
) ApprovalEvaluation {
	expectedDigest := ComputeApprovalSubjectDigest(subject)
	eval := ApprovalEvaluation{
		Status:                  CheckNotRun,
		SubjectDigest:           expectedDigest,
		TotalRequirements:       len(requirements),
		UnsatisfiedRequirements: make([]string, 0),
		Details:                 make([]RequirementApproval, 0, len(requirements)),
	}

	if len(requirements) == 0 {
		eval.Status = CheckPass
		return eval
	}

	// Sort reviews chronologically (SubmittedAt, then ReviewID) to compute latest decisive state per reviewer.
	sorted := slices.Clone(reviews)
	slices.SortFunc(sorted, func(a, b ReviewRecord) int {
		if !a.SubmittedAt.Equal(b.SubmittedAt) {
			if a.SubmittedAt.Before(b.SubmittedAt) {
				return -1
			}
			return 1
		}
		if a.ReviewID < b.ReviewID {
			return -1
		}
		if a.ReviewID > b.ReviewID {
			return 1
		}
		return 0
	})

	type activeApproval struct {
		review ReviewRecord
		parsed ParsedApproval
	}
	latestByReviewer := make(map[int64]activeApproval)

	for _, rev := range sorted {
		if rev.ProviderKind == ProviderKindLocalSimulation {
			eval.Simulated = true
		}
		switch rev.State {
		case ReviewStateDismissed, ReviewStateChangesRequested:
			delete(latestByReviewer, rev.ReviewerID)
			continue
		case ReviewStateCommented, ReviewStatePending:
			// Arbitrary comments or pending reviews NEVER grant or count as approval (§18).
			continue
		case ReviewStateApproved:
		default:
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: unsupported state %q", rev.ReviewID, rev.State))
			continue
		}

		if rev.ReviewerID <= 0 {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: missing stable numeric reviewerId", rev.ReviewID))
			continue
		}
		if rev.ReviewerType != "User" {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: non-User reviewerType %q rejected", rev.ReviewID, rev.ReviewerType))
			continue
		}
		if rev.ReviewerID == pc.PullRequestAuthorID {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: self-approval by PR author (%d) is forbidden", rev.ReviewID, rev.ReviewerID))
			continue
		}
		if !hasWriteOrHigherPermission(rev.ReviewerPermission) {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: insufficient or unverified reviewer permission %q", rev.ReviewID, rev.ReviewerPermission))
			continue
		}
		if rev.CommitID != subject.CandidateHeadCommit {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: commitId %q does not match candidateHead %q", rev.ReviewID, rev.CommitID, subject.CandidateHeadCommit))
			continue
		}
		parsed, found, err := ParseApprovalBlock(rev.Body)
		if !found {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: missing structured GOORT-APPROVAL block", rev.ReviewID))
			continue
		}
		if err != nil {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: invalid GOORT-APPROVAL block: %v", rev.ReviewID, err))
			continue
		}
		if parsed.SubjectDigest != expectedDigest {
			eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: subjectDigest mismatch (stale or invalidated approval)", rev.ReviewID))
			continue
		}
		latestByReviewer[rev.ReviewerID] = activeApproval{review: rev, parsed: parsed}
	}

	reqSet := make(map[string]policy.ApprovalRequirement, len(requirements))
	for _, r := range requirements {
		reqSet[r.RequirementID] = r
	}
	// Reject any active approval that names unknown requirements to prevent ambiguity (§16).
	for reviewerID, act := range latestByReviewer {
		for _, rid := range act.parsed.Requirements {
			if _, ok := reqSet[rid]; !ok {
				eval.RejectedReviews = append(eval.RejectedReviews, fmt.Sprintf("review %d: unknown requirementId %q", act.review.ReviewID, rid))
				delete(latestByReviewer, reviewerID)
				break
			}
		}
	}

	// Evaluate each requirement individually; partial approvals never pass.
	for _, req := range requirements {
		ra := RequirementApproval{
			RequirementID: req.RequirementID,
			Decision:      string(req.Decision),
		}
		var lastReject string
		for _, act := range latestByReviewer {
			if !slices.Contains(act.parsed.Requirements, req.RequirementID) {
				continue
			}
			if req.Decision == policy.DecisionBlock {
				if !isPrivilegedApprover(cfg, act.review.ReviewerID) {
					lastReject = fmt.Sprintf("reviewer %d (%s) is not in policy.privilegedApprovers", act.review.ReviewerID, act.review.ReviewerLogin)
					continue
				}
				if strings.TrimSpace(act.parsed.Reason) == "" {
					lastReject = fmt.Sprintf("review %d missing non-empty reason required for BLOCK", act.review.ReviewID)
					continue
				}
			}
			ra.Satisfied = true
			ra.ApproverID = act.review.ReviewerID
			ra.ApproverLogin = act.review.ReviewerLogin
			ra.Reason = act.parsed.Reason
			break
		}
		if ra.Satisfied {
			eval.SatisfiedCount++
		} else {
			if lastReject != "" {
				ra.RejectionCause = lastReject
			} else {
				ra.RejectionCause = "no valid matching approval"
			}
			eval.UnsatisfiedRequirements = append(eval.UnsatisfiedRequirements, req.RequirementID)
		}
		eval.Details = append(eval.Details, ra)
	}

	if len(eval.UnsatisfiedRequirements) == 0 {
		eval.Status = CheckPass
	} else {
		eval.Status = CheckFail
	}
	return eval
}

func hasWriteOrHigherPermission(perm string) bool {
	switch strings.ToLower(strings.TrimSpace(perm)) {
	case "admin", "maintain", "write":
		return true
	default:
		return false
	}
}

func isPrivilegedApprover(cfg policy.PolicyConfig, userID int64) bool {
	for _, pa := range cfg.PrivilegedApprovers {
		if pa.UserID == userID {
			return true
		}
	}
	return false
}
