package openapicompat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	maxToolOutputBytes = 16 << 20 // 16 MiB hard cap
	DefaultCmdTimeout  = 30 * time.Second
)

// DirectionRunResult is the raw parsed output from running oasdiff breaking in one direction.
type DirectionRunResult struct {
	Findings []Finding
	HasERR   bool
}

// Runner abstracts the pinned external OpenAPI compatibility tool (real ExecRunner or test fake).
type Runner interface {
	Probe(ctx context.Context) (ToolMeta, error)
	Validate(ctx context.Context, specJSON []byte) error
	Breaking(ctx context.Context, baseJSON, revJSON []byte) (DirectionRunResult, error)
}

// ExecRunner executes the pinned oasdiff binary safely without shell interpolation.
type ExecRunner struct {
	BinaryPath      string
	ExpectedSHA256  string
	RequireSHA256   bool
	ExpectedVersion string // defaults to "oasdiff version " + PinnedOASDiffVersion
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, fmt.Errorf("tool output exceeded %d byte limit", l.max)
	}
	return l.buf.Write(p)
}

func (r ExecRunner) validateBinaryPath() (string, string, error) {
	if strings.TrimSpace(r.BinaryPath) == "" {
		return "", "", errors.New("--oasdiff-bin is required")
	}
	abs, err := filepath.Abs(r.BinaryPath)
	if err != nil {
		return "", "", fmt.Errorf("resolve oasdiff binary path: %w", err)
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", "", fmt.Errorf("stat oasdiff binary %q: %w", abs, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("refusing symlink oasdiff binary %q", abs)
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", "", fmt.Errorf("oasdiff binary %q is not a regular file", abs)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return "", "", fmt.Errorf("oasdiff binary %q is not executable", abs)
	}
	f, err := os.Open(abs)
	if err != nil {
		return "", "", fmt.Errorf("open oasdiff binary: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", "", fmt.Errorf("hash oasdiff binary: %w", err)
	}
	if r.RequireSHA256 && strings.TrimSpace(r.ExpectedSHA256) == "" {
		return "", "", errors.New("expected oasdiff SHA-256 is required in --check mode (set --oasdiff-sha256 or GOORT_OASDIFF_SHA256)")
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if r.ExpectedSHA256 != "" && !strings.EqualFold(sum, r.ExpectedSHA256) {
		return "", "", fmt.Errorf("oasdiff binary sha256 mismatch: got %s want %s", sum, r.ExpectedSHA256)
	}
	return abs, sum, nil
}

func makeIsolatedTempDir() (string, error) {
	dir, err := os.MkdirTemp("", "goort-oasdiff-*")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func sanitizedEnv(tmpDir string) []string {
	return []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + tmpDir,
		"TMPDIR=" + tmpDir,
		"LC_ALL=C",
		"NO_COLOR=1",
	}
}

func runToolCmd(ctx context.Context, binPath, tmpDir string, args ...string) (int, []byte, []byte, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultCmdTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = tmpDir
	cmd.Env = sanitizedEnv(tmpDir)
	var stdout, stderr limitedBuffer
	stdout.max = maxToolOutputBytes
	stderr.max = maxToolOutputBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if ctx.Err() != nil {
		return -1, stdout.buf.Bytes(), stderr.buf.Bytes(), ctx.Err()
	}
	if err == nil {
		return 0, stdout.buf.Bytes(), stderr.buf.Bytes(), nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), stdout.buf.Bytes(), stderr.buf.Bytes(), nil
	}
	return -1, stdout.buf.Bytes(), stderr.buf.Bytes(), err
}

// Probe verifies binary integrity and pinned version before running comparisons.
func (r ExecRunner) Probe(ctx context.Context) (ToolMeta, error) {
	binPath, sum, err := r.validateBinaryPath()
	if err != nil {
		return ToolMeta{}, err
	}
	tmpDir, err := makeIsolatedTempDir()
	if err != nil {
		return ToolMeta{}, err
	}
	defer os.RemoveAll(tmpDir)

	code, stdout, stderr, err := runToolCmd(ctx, binPath, tmpDir, "--version")
	if err != nil {
		return ToolMeta{}, fmt.Errorf("run oasdiff --version: %w", err)
	}
	if code != 0 {
		return ToolMeta{}, fmt.Errorf("oasdiff --version exited %d: %s", code, strings.TrimSpace(string(stderr)))
	}
	verOut := strings.TrimSpace(string(stdout))
	wantVersion := r.ExpectedVersion
	if wantVersion == "" {
		wantVersion = "oasdiff version " + PinnedOASDiffVersion
	}
	if verOut != wantVersion {
		return ToolMeta{}, fmt.Errorf("unexpected oasdiff version %q (expected exact %q)", verOut, wantVersion)
	}
	ver := strings.TrimPrefix(verOut, "oasdiff version ")
	return ToolMeta{
		Name:           "oasdiff",
		Version:        ver,
		BinarySHA256:   sum,
		SHA256Verified: strings.TrimSpace(r.ExpectedSHA256) != "",
		RuleConfigID:   DefaultRuleConfigID,
	}, nil
}

// Validate runs `oasdiff validate --allow-external-refs=false --format json` on specJSON.
func (r ExecRunner) Validate(ctx context.Context, specJSON []byte) error {
	binPath, _, err := r.validateBinaryPath()
	if err != nil {
		return err
	}
	tmpDir, err := makeIsolatedTempDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	specPath := filepath.Join(tmpDir, "spec.json")
	if err := os.WriteFile(specPath, specJSON, 0o600); err != nil {
		return err
	}

	code, stdout, stderr, err := runToolCmd(ctx, binPath, tmpDir, "validate", "--allow-external-refs=false", "--format", "json", specPath)
	if err != nil {
		return fmt.Errorf("oasdiff validate: %w", err)
	}
	if code != 0 {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(stdout))
		}
		return fmt.Errorf("oasdiff validate failed (exit %d): %s", code, msg)
	}
	return nil
}

type rawOASDiffFinding struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Level     int    `json:"level"`
	Operation string `json:"operation"`
	OpID      string `json:"operationId"`
	Path      string `json:"path"`
	Section   string `json:"section"`
}

func mapOASDiffLevel(level int) string {
	switch level {
	case 3:
		return "ERR"
	case 2:
		return "WARN"
	case 1:
		return "INFO"
	default:
		return "UNKNOWN"
	}
}

func severityRank(sev string) int {
	switch sev {
	case "ERR":
		return 0
	case "WARN":
		return 1
	case "UNKNOWN":
		return 2
	case "INFO":
		return 3
	default:
		return 4
	}
}

// Breaking runs `oasdiff breaking --allow-external-refs=false --fail-on ERR --format json`.
func (r ExecRunner) Breaking(ctx context.Context, baseJSON, revJSON []byte) (DirectionRunResult, error) {
	binPath, _, err := r.validateBinaryPath()
	if err != nil {
		return DirectionRunResult{}, err
	}
	tmpDir, err := makeIsolatedTempDir()
	if err != nil {
		return DirectionRunResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	basePath := filepath.Join(tmpDir, "base.json")
	revPath := filepath.Join(tmpDir, "revision.json")
	if err := os.WriteFile(basePath, baseJSON, 0o600); err != nil {
		return DirectionRunResult{}, err
	}
	if err := os.WriteFile(revPath, revJSON, 0o600); err != nil {
		return DirectionRunResult{}, err
	}

	code, stdout, stderr, err := runToolCmd(ctx, binPath, tmpDir, "breaking", "--allow-external-refs=false", "--fail-on", "ERR", "--format", "json", basePath, revPath)
	if err != nil {
		return DirectionRunResult{}, fmt.Errorf("oasdiff breaking: %w", err)
	}
	// Exit 0 = no ERR findings; Exit 1 = at least one ERR finding.
	// Any other exit code (e.g. 102 load error, 123 disallowed external ref) is a tool/input failure.
	if code != 0 && code != 1 {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(stdout))
		}
		return DirectionRunResult{}, fmt.Errorf("oasdiff breaking failed (exit %d): %s", code, msg)
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return DirectionRunResult{}, fmt.Errorf("oasdiff breaking produced empty stdout (exit %d, stderr=%s)", code, strings.TrimSpace(string(stderr)))
	}
	var rawFindings []rawOASDiffFinding
	if err := json.Unmarshal(trimmed, &rawFindings); err != nil {
		return DirectionRunResult{}, fmt.Errorf("parse oasdiff JSON output: %w", err)
	}
	out := make([]Finding, 0, len(rawFindings))
	hasERR := false
	for _, rf := range rawFindings {
		if strings.TrimSpace(rf.ID) == "" {
			return DirectionRunResult{}, errors.New("oasdiff finding missing rule id")
		}
		sev := mapOASDiffLevel(rf.Level)
		if sev == "ERR" {
			hasERR = true
		}
		msg := strings.ReplaceAll(rf.Text, tmpDir, "<tmp>")
		out = append(out, Finding{
			RuleID:      rf.ID,
			Severity:    sev,
			Path:        rf.Path,
			Method:      strings.ToUpper(rf.Operation),
			OperationID: rf.OpID,
			Section:     rf.Section,
			Message:     msg,
		})
	}
	if code == 1 && !hasERR {
		return DirectionRunResult{}, errors.New("oasdiff exited 1 (--fail-on ERR) without any ERR finding")
	}
	if code == 0 && hasERR {
		return DirectionRunResult{}, errors.New("oasdiff exited 0 despite ERR finding")
	}
	slices.SortFunc(out, func(a, b Finding) int {
		if c := severityRank(a.Severity) - severityRank(b.Severity); c != 0 {
			return c
		}
		if c := strings.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		if c := strings.Compare(a.Method, b.Method); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
	return DirectionRunResult{Findings: out, HasERR: hasERR}, nil
}
