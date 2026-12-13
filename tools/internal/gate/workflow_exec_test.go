package gate

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func extractWorkflowPythonScript(t *testing.T) string {
	t.Helper()
	wfPath := filepath.Join("..", "..", "..", ".github", "workflows", "goort-gate.yml")
	raw, err := os.ReadFile(wfPath)
	if err != nil {
		t.Fatalf("read workflow: %v", err)
	}
	text := string(raw)
	marker := "python3 -c '\n"
	_, after, ok := strings.Cut(text, marker)
	if !ok {
		t.Fatalf("python3 -c block not found in workflow")
	}
	script, _, ok := strings.Cut(after, "\n          '\n")
	if !ok {
		t.Fatalf("closing quote of python3 -c block not found")
	}
	lines := strings.Split(script, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, "          ")
	}
	return strings.Join(lines, "\n")
}

func TestWorkflowTargetBranchUsesPRPayload(t *testing.T) {
	// github.base_ref can be empty for pull_request_review, whose ref name is
	// the synthetic PR merge ref. PR events must use the base in the payload.
	wfPath := filepath.Join("..", "..", "..", ".github", "workflows", "goort-gate.yml")
	raw, err := os.ReadFile(wfPath)
	if err != nil {
		t.Fatalf("read workflow: %v", err)
	}
	const want = "GOORT_TARGET_BRANCH: ${{ github.event.pull_request.base.ref || github.event.merge_group.base_ref || github.ref_name }}"
	for line := range strings.SplitSeq(string(raw), "\n") {
		if got := strings.TrimSpace(line); strings.HasPrefix(got, "GOORT_TARGET_BRANCH:") {
			if got != want {
				t.Fatalf("target branch expression = %q, want %q", got, want)
			}
			return
		}
	}
	t.Fatal("GOORT_TARGET_BRANCH is missing from the workflow")
}

func TestAuditA10_A11_WorkflowContextScriptExecution(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	pyScript := extractWorkflowPythonScript(t)

	// 1. Same-repo pull_request succeeds and produces valid ProtectedContext JSON.
	ctxFile := filepath.Join(t.TempDir(), "ctx.json")
	cmd := exec.CommandContext(t.Context(), "python3", "-c", pyScript)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"CTX_FILE=" + ctxFile,
		"GOORT_EVENT_NAME=pull_request",
		"GOORT_IS_FORK=false",
		"GOORT_BASE_SHA=base111",
		"GOORT_HEAD_SHA=head222",
		"GOORT_PR_NUMBER=42",
		"GOORT_PR_AUTHOR_ID=101",
		"GOORT_REPO_ID=1001",
		"GOORT_REPO_NAME=org/repo",
		"GOORT_TARGET_BRANCH=refs/heads/main",
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("A10: same-repo PR context generation failed: %v\n%s", err, string(out))
	}
	pc, err := LoadProtectedContextFile(ctxFile)
	if err != nil {
		t.Fatalf("A10: LoadProtectedContextFile failed: %v", err)
	}
	if pc.GitHubProtectionVerified || pc.PullRequestNumber != 42 || pc.TargetBranch != "main" {
		t.Fatalf("unexpected ProtectedContext: %+v", pc)
	}

	// 2. Fork PR must fail closed (never succeed/skip silently).
	forkCmd := exec.CommandContext(t.Context(), "python3", "-c", pyScript)
	forkCmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"CTX_FILE=" + filepath.Join(t.TempDir(), "fork-ctx.json"),
		"GOORT_EVENT_NAME=pull_request",
		"GOORT_IS_FORK=true",
		"GOORT_BASE_SHA=base111",
		"GOORT_HEAD_SHA=head222",
		"GOORT_PR_NUMBER=43",
		"GOORT_PR_AUTHOR_ID=102",
		"GOORT_REPO_ID=1001",
		"GOORT_REPO_NAME=org/repo",
		"GOORT_TARGET_BRANCH=main",
	}
	if out, err := forkCmd.CombinedOutput(); err == nil {
		t.Fatalf("A11: fork PR must fail closed, got exit 0:\n%s", string(out))
	}

	// 3. Verify both commit identities against a real, single-PR merge commit.
	workspace := t.TempDir()
	candidate := filepath.Join(workspace, "candidate")
	runGit := func(dir string, args ...string) string {
		t.Helper()
		git := exec.CommandContext(t.Context(), "git", args...)
		git.Dir = dir
		git.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + workspace, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.test",
			"GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.test"}
		out, err := git.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit(workspace, "init", "-b", "main", candidate)
	runGit(candidate, "commit", "--allow-empty", "-m", "base")
	base := runGit(candidate, "rev-parse", "HEAD")
	runGit(candidate, "switch", "-c", "feature")
	runGit(candidate, "commit", "--allow-empty", "-m", "feature")
	head := runGit(candidate, "rev-parse", "HEAD")
	runGit(candidate, "switch", "main")
	runGit(candidate, "merge", "--no-ff", "-m", "integration", "feature")
	integration := runGit(candidate, "rev-parse", "HEAD")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/commits/"+integration+"/pulls" {
			_ = json.MarshalWrite(w, []map[string]any{
				{
					"number": 77, "user": map[string]any{"id": 202},
					"head": map[string]any{"sha": head, "repo": map[string]any{"fork": false}},
					"base": map[string]any{"sha": base, "ref": "main"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	mgCtx := filepath.Join(t.TempDir(), "mg-ctx.json")
	mgCmd := exec.CommandContext(t.Context(), "python3", "-c", pyScript)
	mgCmd.Dir = workspace
	mgCmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"CTX_FILE=" + mgCtx,
		"GITHUB_API_URL=" + srv.URL,
		"GITHUB_TOKEN=test-tok",
		"GOORT_EVENT_NAME=merge_group",
		"GOORT_IS_FORK=false",
		"GOORT_BASE_SHA=" + base,
		"GOORT_HEAD_SHA=" + integration,
		"GOORT_PR_NUMBER=0",
		"GOORT_PR_AUTHOR_ID=0",
		"GOORT_REPO_ID=1001",
		"GOORT_REPO_NAME=org/repo",
		"GOORT_TARGET_BRANCH=refs/heads/main",
	}
	if out, err := mgCmd.CombinedOutput(); err != nil {
		t.Fatalf("A11: merge_group PR resolution failed: %v\n%s", err, string(out))
	}
	pcMG, err := LoadProtectedContextFile(mgCtx)
	if err != nil {
		t.Fatalf("A11: LoadProtectedContextFile(merge_group) failed: %v", err)
	}
	if pcMG.PullRequestNumber != 77 || pcMG.PullRequestAuthorID != 202 || pcMG.CandidateHeadCommit != head ||
		pcMG.ApprovedBaseCommit != base || pcMG.IntegrationCommit != integration {
		t.Fatalf("A11: expected PR #77 author 202, got %+v", pcMG)
	}
}
