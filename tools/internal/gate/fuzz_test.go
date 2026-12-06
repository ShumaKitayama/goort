package gate

import (
	"fmt"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

// TestProperty_ApprovalSubjectAll17FieldsInvalidate verifies that mutating ANY single
// one of the 17 ApprovalSubject fields changes ApprovalSubjectDigest and invalidates prior approvals (§38).
func TestProperty_ApprovalSubjectAll17FieldsInvalidate(t *testing.T) {
	base := sampleSubject()
	baseDigest := ComputeApprovalSubjectDigest(base)

	mutations := []struct {
		name   string
		mutate func(*ApprovalSubject)
	}{
		{"SchemaVersion", func(s *ApprovalSubject) { s.SchemaVersion = "goort.approval.subject/v2" }},
		{"RepositoryIdentity", func(s *ApprovalSubject) { s.RepositoryIdentity = "org/other" }},
		{"RepositoryNumericID", func(s *ApprovalSubject) { s.RepositoryNumericID = 9999 }},
		{"PullRequestIdentity", func(s *ApprovalSubject) { s.PullRequestIdentity = "pr#99" }},
		{"TargetBranch", func(s *ApprovalSubject) { s.TargetBranch = "release" }},
		{"ApprovedBaseCommit", func(s *ApprovalSubject) { s.ApprovedBaseCommit = "base-sha-changed" }},
		{"CandidateHeadCommit", func(s *ApprovalSubject) { s.CandidateHeadCommit = "head-sha-changed" }},
		{"EvaluatedCandidateTreeDigest", func(s *ApprovalSubject) { s.EvaluatedCandidateTreeDigest = "sha256:tree-changed" }},
		{"BaselineAggregateDigest", func(s *ApprovalSubject) { s.BaselineAggregateDigest = "sha256:base-changed" }},
		{"CandidateAggregateDigest", func(s *ApprovalSubject) { s.CandidateAggregateDigest = "sha256:cand-changed" }},
		{"ChangeSetDigest", func(s *ApprovalSubject) { s.ChangeSetDigest = "sha256:chg-changed" }},
		{"PolicyDigest", func(s *ApprovalSubject) { s.PolicyDigest = "sha256:pol-changed" }},
		{"BuildContextDigest", func(s *ApprovalSubject) { s.BuildContextDigest = "sha256:bc-changed" }},
		{"TrustedVerifierIdentity", func(s *ApprovalSubject) { s.TrustedVerifierIdentity = "sha256:ver-changed" }},
		{"EvalSemanticsVersion", func(s *ApprovalSubject) { s.EvalSemanticsVersion = "goort.ratchet.eval/v99" }},
		{"RequiredVerificationSetDigest", func(s *ApprovalSubject) { s.RequiredVerificationSetDigest = "sha256:reqver-changed" }},
		{"ApprovalRequirements", func(s *ApprovalSubject) { s.ApprovalRequirements = []string{"req-0001"} }},
	}

	ctx := sampleContext()
	cfg := policy.BuiltinDefaultPolicy()
	cfg.PrivilegedApprovers = []policy.PrivilegedApprover{{UserID: 202, Login: "sec-lead"}}
	reqs := []policy.ApprovalRequirement{{RequirementID: "req-0001", Decision: policy.DecisionReview}}
	oldBody := fmt.Sprintf("GOORT-APPROVAL:\n  subjectDigest: %s\n  requirements: [req-0001]\n  reason: ok", baseDigest)
	oldReview := []ReviewRecord{{
		ReviewID: 1, State: ReviewStateApproved, CommitID: base.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin", Body: oldBody, SubmittedAt: time.Now().UTC(),
	}}

	for _, m := range mutations {
		s := base
		m.mutate(&s)
		d := ComputeApprovalSubjectDigest(s)
		if d == baseDigest {
			t.Fatalf("mutating %s did not change ApprovalSubjectDigest", m.name)
		}
		ev := ResolveApprovals(s, reqs, cfg, ctx, oldReview)
		if ev.Status == CheckPass {
			t.Fatalf("mutating %s failed to invalidate prior approval", m.name)
		}
	}
}

func FuzzParseApprovalBlock(f *testing.F) {
	f.Add("GOORT-APPROVAL:\n  subjectDigest: sha256:0000000000000000000000000000000000000000000000000000000000000000\n  requirements: [req-0001]\n  reason: ok")
	f.Add("plain comment")
	f.Fuzz(func(t *testing.T, body string) {
		_, _, _ = ParseApprovalBlock(body)
	})
}

func FuzzParseProtectedContext(f *testing.F) {
	f.Add([]byte(`{"schemaVersion":"goort.gate.context/v1","executionContext":"local_simulation","repository":"org/repo","repositoryNumericId":1,"pullRequestNumber":1,"pullRequestAuthorId":1,"targetBranch":"main","approvedBaseCommit":"a","candidateHeadCommit":"b"}`))
	f.Add([]byte(`{`))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseProtectedContext(data)
	})
}

func FuzzApprovalSubjectDigest(f *testing.F) {
	f.Add("org/repo", "main", "base", "head", "req-0001")
	f.Fuzz(func(t *testing.T, repo, branch, base, head, req string) {
		s := ApprovalSubject{
			SchemaVersion:        ApprovalSubjectSchemaVersion,
			RepositoryIdentity:   repo,
			TargetBranch:         branch,
			ApprovedBaseCommit:   base,
			CandidateHeadCommit:  head,
			ApprovalRequirements: []string{req},
		}
		d1 := ComputeApprovalSubjectDigest(s)
		d2 := ComputeApprovalSubjectDigest(s)
		if d1 != d2 {
			t.Fatalf("non-deterministic ApprovalSubjectDigest: %s vs %s", d1, d2)
		}
	})
}
