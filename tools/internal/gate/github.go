package gate

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultGitHubAPIBase = "https://api.github.com"

// GitHubReviewProvider queries the official GitHub REST API for PR metadata,
// paginated PR reviews, and collaborator permissions (§17.2).
type GitHubReviewProvider struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

type ghPullRequest struct {
	Number int `json:"number"`
	User   struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
	Head struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		SHA  string `json:"sha"`
		Ref  string `json:"ref"`
		Repo struct {
			ID       int64  `json:"id"`
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"base"`
}

type ghReview struct {
	ID   int64 `json:"id"`
	User struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	CommitID    string    `json:"commit_id"`
	SubmittedAt time.Time `json:"submitted_at"`
}

type ghPermission struct {
	Permission string `json:"permission"`
}

// FetchReviews fetches PR metadata, all paginated reviews, and verifies each approving reviewer's
// current repository permission. Any API failure, rate limit, or permission error fails closed.
func (g *GitHubReviewProvider) FetchReviews(ctx context.Context, pc ProtectedContext) ([]ReviewRecord, ProviderMetadata, error) {
	meta := ProviderMetadata{
		ProviderKind: ProviderKindGitHubAPI,
		Simulated:    false,
	}
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = defaultGitHubAPIBase
	}
	client := g.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	owner, repo, ok := strings.Cut(pc.Repository, "/")
	if !ok || owner == "" || repo == "" {
		return nil, meta, fmt.Errorf("invalid repository %q", pc.Repository)
	}

	// 1. Verify Pull Request metadata against ProtectedContext
	prURL := fmt.Sprintf("%s/repos/%s/%s/pulls/%d", base, url.PathEscape(owner), url.PathEscape(repo), pc.PullRequestNumber)
	var pr ghPullRequest
	if _, err := g.getJSON(ctx, client, prURL, &pr); err != nil {
		return nil, meta, fmt.Errorf("fetch PR metadata: %w", err)
	}
	meta.ObservedAuthorID = pr.User.ID
	meta.ObservedBaseSHA = pr.Base.SHA
	meta.ObservedHeadSHA = pr.Head.SHA
	meta.ObservedRepoID = pr.Base.Repo.ID
	meta.ObservedRepoName = pr.Base.Repo.FullName

	if pr.Number != pc.PullRequestNumber || pr.Base.Ref != pc.TargetBranch || !strings.EqualFold(pr.Base.Repo.FullName, pc.Repository) {
		return nil, meta, errors.New("GitHub PR number, target branch, or repository name differs from context")
	}
	if pr.Base.Repo.ID != pc.RepositoryNumericID {
		return nil, meta, fmt.Errorf("GitHub repo numeric ID mismatch: got %d expected %d", pr.Base.Repo.ID, pc.RepositoryNumericID)
	}
	if pr.User.ID != pc.PullRequestAuthorID {
		return nil, meta, fmt.Errorf("GitHub PR author ID mismatch: got %d expected %d", pr.User.ID, pc.PullRequestAuthorID)
	}
	if pr.Base.SHA != pc.ApprovedBaseCommit {
		return nil, meta, fmt.Errorf("GitHub PR base SHA %q differs from context %q", pr.Base.SHA, pc.ApprovedBaseCommit)
	}
	if pr.Head.SHA != pc.CandidateHeadCommit {
		return nil, meta, fmt.Errorf("GitHub PR head SHA %q differs from context %q", pr.Head.SHA, pc.CandidateHeadCommit)
	}
	meta.PRVerified = true

	// 2. Fetch all PR reviews with Link-header pagination (never stop at page 1).
	nextURL := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/reviews?per_page=100", base, url.PathEscape(owner), url.PathEscape(repo), pc.PullRequestNumber)
	var all []ghReview
	for nextURL != "" {
		var page []ghReview
		hdr, err := g.getJSON(ctx, client, nextURL, &page)
		if err != nil {
			return nil, meta, fmt.Errorf("fetch PR reviews (page %d): %w", meta.PagesFetched+1, err)
		}
		meta.PagesFetched++
		all = append(all, page...)
		nextURL = parseNextLink(hdr.Get("Link"))
	}

	// 3. Query current collaborator permission per unique reviewer (fail-closed -> "unknown").
	permCache := make(map[string]string)
	permAllVerified := true
	records := make([]ReviewRecord, 0, len(all))
	for _, r := range all {
		perm := "unknown"
		if r.State == ReviewStateApproved && r.User.Login != "" {
			if cached, hit := permCache[r.User.Login]; hit {
				perm = cached
			} else {
				pURL := fmt.Sprintf("%s/repos/%s/%s/collaborators/%s/permission",
					base, url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(r.User.Login))
				var gp ghPermission
				if _, err := g.getJSON(ctx, client, pURL, &gp); err != nil {
					// Fail-closed: cannot infer permission if API errors or returns 403/404.
					perm = "unknown"
					permAllVerified = false
				} else if gp.Permission != "" {
					perm = gp.Permission
				} else {
					permAllVerified = false
				}
				permCache[r.User.Login] = perm
			}
		}
		records = append(records, ReviewRecord{
			ReviewID:           r.ID,
			State:              r.State,
			CommitID:           r.CommitID,
			ReviewerID:         r.User.ID,
			ReviewerLogin:      r.User.Login,
			ReviewerType:       r.User.Type,
			ReviewerPermission: perm,
			Body:               r.Body,
			SubmittedAt:        r.SubmittedAt,
			ProviderKind:       ProviderKindGitHubAPI,
		})
	}
	meta.PermissionVerified = permAllVerified
	return records, meta, nil
}

func (g *GitHubReviewProvider) getJSON(ctx context.Context, client *http.Client, targetURL string, dst any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return resp.Header, errGitHubNotFound
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return resp.Header, fmt.Errorf("GitHub API access/rate-limit error: HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return resp.Header, err
	}
	if err := jsonv2.Unmarshal(body, dst); err != nil {
		return resp.Header, err
	}
	return resp.Header, nil
}

func parseNextLink(linkHeader string) string {
	if linkHeader == "" {
		return ""
	}
	for part := range strings.SplitSeq(linkHeader, ",") {
		part = strings.TrimSpace(part)
		urlPart, relPart, ok := strings.Cut(part, ";")
		if !ok {
			continue
		}
		if strings.Contains(relPart, `rel="next"`) {
			trimmed := strings.TrimSpace(urlPart)
			if strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">") {
				return trimmed[1 : len(trimmed)-1]
			}
		}
	}
	return ""
}

var (
	_                 ReviewProvider     = (*GitHubReviewProvider)(nil)
	_                 ProtectionVerifier = (*GitHubReviewProvider)(nil)
	_                                    = errors.New
	errGitHubNotFound                    = errors.New("GitHub API resource not found (HTTP 404)")
)

const requiredGateCheck = "goort-contract-gate"

type ghBranchRule struct {
	Type       string `json:"type"`
	Parameters struct {
		RequiredApprovingReviewCount int `json:"required_approving_review_count"`
		RequiredStatusChecks         []struct {
			Context       string `json:"context"`
			IntegrationID int64  `json:"integration_id"`
		} `json:"required_status_checks"`
	} `json:"parameters"`
}

type ghBranchProtection struct {
	RequiredPullRequestReviews *struct {
		RequiredApprovingReviewCount int `json:"required_approving_review_count"`
	} `json:"required_pull_request_reviews"`
	RequiredStatusChecks *struct {
		Contexts []string `json:"contexts"`
		Checks   []struct {
			Context string `json:"context"`
			AppID   int64  `json:"app_id"`
		} `json:"checks"`
	} `json:"required_status_checks"`
}

// FetchProtectionProof queries GitHub Rulesets and Branch Protection APIs for TargetBranch
// so Tier 1 trust is never self-attested via ProtectedContext (A06).
func (g *GitHubReviewProvider) FetchProtectionProof(ctx context.Context, pc ProtectedContext) (ProtectionProof, error) {
	base := strings.TrimRight(g.BaseURL, "/")
	if base == "" {
		base = defaultGitHubAPIBase
	}
	client := g.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	owner, repo, ok := strings.Cut(pc.Repository, "/")
	if !ok || owner == "" || repo == "" {
		return ProtectionProof{}, fmt.Errorf("invalid repository %q", pc.Repository)
	}
	proof := ProtectionProof{
		Source:     "github_api_unprotected",
		Branch:     pc.TargetBranch,
		Protected:  false,
		VerifiedAt: time.Now().UTC(),
	}

	rulesURL := fmt.Sprintf("%s/repos/%s/%s/rules/branches/%s", base, url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(pc.TargetBranch))
	var rules []ghBranchRule
	if _, err := g.getJSON(ctx, client, rulesURL, &rules); err == nil && len(rules) > 0 {
		proof.Source = "github_rulesets_api"
		for _, r := range rules {
			switch r.Type {
			case "pull_request":
				if r.Parameters.RequiredApprovingReviewCount > 0 {
					proof.RequireApprovingReviews = true
				}
			case "required_status_checks":
				for _, sc := range r.Parameters.RequiredStatusChecks {
					if sc.Context != "" {
						proof.RequiredStatusChecks = append(proof.RequiredStatusChecks, sc.Context)
					}
					if sc.Context == requiredGateCheck && sc.IntegrationID > 0 {
						proof.GateAppIDs = append(proof.GateAppIDs, sc.IntegrationID)
					}
				}
			}
		}
		if proof.RequireApprovingReviews || len(proof.RequiredStatusChecks) > 0 {
			proof.Protected = true
			return proof, nil
		}
	} else if err != nil && !errors.Is(err, errGitHubNotFound) {
		return ProtectionProof{}, fmt.Errorf("fetch branch rulesets: %w", err)
	}

	protURL := fmt.Sprintf("%s/repos/%s/%s/branches/%s/protection", base, url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(pc.TargetBranch))
	var bp ghBranchProtection
	if _, err := g.getJSON(ctx, client, protURL, &bp); err != nil {
		if errors.Is(err, errGitHubNotFound) {
			return proof, nil
		}
		return ProtectionProof{}, fmt.Errorf("fetch branch protection: %w", err)
	}
	proof.Source = "github_branch_protection_api"
	if bp.RequiredPullRequestReviews != nil && bp.RequiredPullRequestReviews.RequiredApprovingReviewCount > 0 {
		proof.RequireApprovingReviews = true
	}
	if bp.RequiredStatusChecks != nil {
		proof.RequiredStatusChecks = append(proof.RequiredStatusChecks, bp.RequiredStatusChecks.Contexts...)
		for _, c := range bp.RequiredStatusChecks.Checks {
			if c.Context != "" {
				proof.RequiredStatusChecks = append(proof.RequiredStatusChecks, c.Context)
			}
			if c.Context == requiredGateCheck && c.AppID > 0 {
				proof.GateAppIDs = append(proof.GateAppIDs, c.AppID)
			}
		}
	}
	proof.RequiredStatusChecks = normalizeStringSet(proof.RequiredStatusChecks)
	if proof.RequireApprovingReviews || len(proof.RequiredStatusChecks) > 0 {
		proof.Protected = true
	}
	return proof, nil
}
