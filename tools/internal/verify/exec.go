package verify

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type boundedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.max <= 0 {
		b.truncated = true
		return len(p), nil
	}
	remain := b.max - b.buf.Len()
	if remain <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		b.buf.Write(p[:remain])
		b.truncated = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

// ExecCommandRunner runs external binaries directly via exec.CommandContext without shell invocation (§9).
type ExecCommandRunner struct{}

// Run executes spec.Bin with spec.Args under timeout, cancellation, and stdout/stderr size caps.
func (ExecCommandRunner) Run(ctx context.Context, spec CommandSpec) (CommandResult, error) {
	if strings.TrimSpace(spec.Bin) == "" {
		return CommandResult{ExitCode: -1}, errors.New("empty executable path")
	}
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = DefaultStageTimeout
	}
	maxBytes := spec.MaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxOutBytes
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	cmd := exec.CommandContext(runCtx, spec.Bin, spec.Args...)
	cmd.Dir = spec.Dir
	if len(spec.Env) > 0 {
		cmd.Env = spec.Env
	}

	stdout := &boundedBuffer{max: maxBytes}
	stderr := &boundedBuffer{max: maxBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	durMs := float64(time.Since(start).Nanoseconds()) / 1e6
	truncated := stdout.truncated || stderr.truncated

	res := CommandResult{
		ExitCode:   0,
		Stdout:     stdout.buf.Bytes(),
		Stderr:     stderr.buf.Bytes(),
		DurationMs: durMs,
		Truncated:  truncated,
	}

	if runCtx.Err() != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			res.TimedOut = true
			res.ExitCode = -1
			return res, fmt.Errorf("command timed out after %s", timeout)
		}
		res.ExitCode = -1
		return res, runCtx.Err()
	}

	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			res.ExitCode = exitErr.ExitCode()
			return res, nil
		}
		res.ExitCode = -1
		return res, err
	}
	return res, nil
}

// ValidateApprovedTool verifies an external command config is explicitly approved and points to
// an executable regular non-symlink binary (§9, D07).
func ValidateApprovedTool(cfg *ExternalCommandConfig) (string, error) {
	if cfg == nil {
		return "", errors.New("external command config is nil")
	}
	if !cfg.Approved {
		return "", fmt.Errorf("unapproved external tool %q rejected", cfg.Bin)
	}
	if strings.TrimSpace(cfg.Bin) == "" {
		return "", errors.New("external tool binary path is empty")
	}
	bin := cfg.Bin
	if !filepath.IsAbs(bin) && !strings.ContainsRune(bin, filepath.Separator) {
		resolved, err := exec.LookPath(bin)
		if err != nil {
			return "", fmt.Errorf("resolve external tool %q: %w", bin, err)
		}
		bin = resolved
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		return "", fmt.Errorf("resolve external tool %q: %w", bin, err)
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", fmt.Errorf("stat external tool %q: %w", abs, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlink external tool %q", abs)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("external tool %q is not an executable regular file", abs)
	}
	return abs, nil
}

var (
	reBearer      = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
	reTokenPrefix = regexp.MustCompile(`\b(ghp_[A-Za-z0-9_]+|github_pat_[A-Za-z0-9_]+|sk-[A-Za-z0-9_-]+|AKIA[0-9A-Z]{16})\b`)
	reKVSecret    = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|PASSWD|API_KEY|APIKEY|AUTHORIZATION|COOKIE)[A-Z0-9_]*)\s*([:=])\s*([^\s,;]+)`)
	reJSONSecret  = regexp.MustCompile(`(?i)"([A-Za-z0-9_]*(?:token|secret|password|apiKey|authorization|cookie)[A-Za-z0-9_]*)"\s*:\s*"([^"]+)"`)
)

// RedactSecrets strips common secret/credential patterns before attaching text to diagnostics (§9, D06).
func RedactSecrets(s string) string {
	if s == "" {
		return ""
	}
	s = reBearer.ReplaceAllString(s, "$1 [REDACTED]")
	s = reTokenPrefix.ReplaceAllString(s, "[REDACTED]")
	s = reKVSecret.ReplaceAllString(s, "$1$2[REDACTED]")
	s = reJSONSecret.ReplaceAllString(s, `"$1":"[REDACTED]"`)
	return s
}

type goTestEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
}

// GoTestSummary reports counts parsed from `go test -json`.
type GoTestSummary struct {
	Passed  int
	Failed  int
	Skipped int
	Running int
}

// ValidateGoTestJSONStream parses `go test -json` output and fails closed on 0 tests,
// skip-only suites, incomplete/truncated streams, or any failing test (F03).
func ValidateGoTestJSONStream(raw []byte) (GoTestSummary, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return GoTestSummary{}, errors.New("go test -json produced empty output (0 tests executed)")
	}

	type testKey struct {
		pkg  string
		test string
	}
	active := make(map[testKey]bool)
	activePkgs := make(map[string]bool)
	completedPkgs := make(map[string]bool)
	failedPkgs := make(map[string]bool)
	seenTestPkgs := make(map[string]bool)
	var summary GoTestSummary

	for line := range bytes.SplitSeq(trimmed, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal(line, &ev); err != nil {
			return summary, fmt.Errorf("malformed go test -json event: %w", err)
		}
		if ev.Test == "" {
			if ev.Package != "" {
				switch ev.Action {
				case "start":
					activePkgs[ev.Package] = true
				case "pass", "skip":
					delete(activePkgs, ev.Package)
					completedPkgs[ev.Package] = true
				case "fail":
					delete(activePkgs, ev.Package)
					failedPkgs[ev.Package] = true
				}
			}
			continue
		}
		if ev.Package != "" {
			seenTestPkgs[ev.Package] = true
		}
		k := testKey{pkg: ev.Package, test: ev.Test}
		switch ev.Action {
		case "run":
			active[k] = true
		case "pass":
			delete(active, k)
			summary.Passed++
		case "fail":
			delete(active, k)
			summary.Failed++
		case "skip":
			delete(active, k)
			summary.Skipped++
		}
	}

	summary.Running = len(active)
	if summary.Running > 0 {
		return summary, fmt.Errorf("truncated go test -json stream: %d test(s) started without terminal pass/fail/skip event", summary.Running)
	}
	if len(activePkgs) > 0 {
		return summary, fmt.Errorf("truncated go test -json stream: %d package(s) started without terminal pass/fail/skip event", len(activePkgs))
	}
	for pkg := range seenTestPkgs {
		if !completedPkgs[pkg] && !failedPkgs[pkg] {
			return summary, fmt.Errorf("truncated go test -json stream: package %s did not emit terminal package event", pkg)
		}
	}
	if summary.Failed > 0 || len(failedPkgs) > 0 {
		return summary, fmt.Errorf("%d Go test(s) failed (%d package failure(s))", summary.Failed, len(failedPkgs))
	}
	if summary.Passed == 0 {
		if summary.Skipped > 0 {
			return summary, fmt.Errorf("skip-only test run rejected (%d skipped, 0 passed)", summary.Skipped)
		}
		return summary, errors.New("0 Go tests executed (fail-closed)")
	}
	return summary, nil
}
