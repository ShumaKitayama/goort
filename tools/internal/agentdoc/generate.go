package agentdoc

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

const (
	// DefaultMaxLines is the hard upper bound for generated example AGENTS.md files.
	DefaultMaxLines = 100
	// ReportVersion identifies the JSON schema version of agentdoc reports.
	ReportVersion = "goort.agentdoc/v1"
)

// GenerateRequest configures thin AGENTS.md generation or drift checking.
type GenerateRequest struct {
	Dir            string
	OutPath        string
	Check          bool
	Entrypoint     string
	Patterns       []string
	BuildFlags     []string
	ContractsDir   string
	OpenAPIPaths   []string
	SDKDirs        []string
	WorkflowDoc    string
	ReadmePath     string
	AuthScheme     string
	AuthCookieName string
	MaxLines       int
}

// GenerateReport summarizes generated or verified AGENTS.md metadata.
type GenerateReport struct {
	OutPath        string   `json:"outPath"`
	LineCount      int      `json:"lineCount"`
	MaxLines       int      `json:"maxLines"`
	Entrypoints    []string `json:"entrypoints"`
	OperationCount int      `json:"operationCount"`
	ContentDigest  string   `json:"contentDigest"`
	Limitations    []string `json:"limitations"`
}

// GenerateResult returns the rendered AGENTS.md bytes, report, and Fresh AGC result.
type GenerateResult struct {
	Report    GenerateReport
	Content   []byte
	AGCResult agc.CheckResult
}

// Generate renders a thin AGENTS.md from Fresh AGC and either writes it or checks for drift.
func Generate(ctx context.Context, req GenerateRequest) (GenerateResult, error) {
	var out GenerateResult
	if strings.TrimSpace(req.OutPath) == "" {
		return out, errors.New("--out is required")
	}
	maxLines := cmp.Or(req.MaxLines, DefaultMaxLines)
	if maxLines <= 0 || maxLines > DefaultMaxLines {
		return out, fmt.Errorf("invalid --max-lines %d: must be between 1 and %d", maxLines, DefaultMaxLines)
	}

	dirAbs, err := filepath.Abs(cmp.Or(strings.TrimSpace(req.Dir), "."))
	if err != nil {
		return out, err
	}
	outAbs, err := filepath.Abs(req.OutPath)
	if err != nil {
		return out, err
	}
	outDir := filepath.Dir(outAbs)

	// Fresh AGC is mandatory so AGENTS.md links and targets reflect the current Go source.
	svc := agc.NewService()
	chk := svc.Check(ctx, agc.CommonRequest{
		Dir:          dirAbs,
		EntrypointID: req.Entrypoint,
		Patterns:     req.Patterns,
		BuildFlags:   req.BuildFlags,
		NoCache:      true,
	})
	out.AGCResult = chk
	if chk.Analysis.LoadErr != nil {
		return out, chk.Analysis.LoadErr
	}
	for _, d := range chk.Diagnostics {
		if d.Severity == agc.SeverityError {
			return out, fmt.Errorf("static analysis error %s: %s", d.RuleID, d.Message)
		}
	}
	if chk.Analysis.HasMandatoryUnknown {
		return out, errors.New("static analysis reported mandatory UNKNOWN items")
	}

	epIDs, opIDs, impact, err := collectGraphTargets(chk.Analysis.Graph, req.Entrypoint)
	if err != nil {
		return out, err
	}

	relBackend := slashRel(outDir, dirAbs)
	relContracts := ""
	if strings.TrimSpace(req.ContractsDir) != "" {
		relContracts = slashRelAbs(outDir, req.ContractsDir)
	} else {
		candidate := filepath.Join(dirAbs, ".goort", "contracts")
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			relContracts = slashRel(outDir, candidate)
		}
	}

	relOpenAPI := make([]string, 0, len(req.OpenAPIPaths))
	for _, p := range req.OpenAPIPaths {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			relOpenAPI = append(relOpenAPI, slashRelAbs(outDir, trimmed))
		}
	}
	relSDKs := make([]string, 0, len(req.SDKDirs))
	for _, p := range req.SDKDirs {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			relSDKs = append(relSDKs, slashRelAbs(outDir, trimmed))
		}
	}
	relWorkflow := ""
	if strings.TrimSpace(req.WorkflowDoc) != "" {
		relWorkflow = slashRelAbs(outDir, req.WorkflowDoc)
	}
	relReadme := ""
	if strings.TrimSpace(req.ReadmePath) != "" {
		relReadme = slashRelAbs(outDir, req.ReadmePath)
	}

	content := renderAgentsMD(renderParams{
		AgentsFileName:   filepath.Base(outAbs),
		BackendRel:       relBackend,
		ContractsRel:     relContracts,
		OpenAPIRels:      relOpenAPI,
		SDKRels:          relSDKs,
		WorkflowRel:      relWorkflow,
		ReadmeRel:        relReadme,
		AuthScheme:       strings.TrimSpace(req.AuthScheme),
		AuthCookieName:   strings.TrimSpace(req.AuthCookieName),
		FilterEntrypoint: strings.TrimSpace(req.Entrypoint),
		BuildFlags:       req.BuildFlags,
		Patterns:         req.Patterns,
		MaxLines:         maxLines,
		Entrypoints:      epIDs,
		Operations:       opIDs,
		FirstOpenAPI:     firstOrEmpty(relOpenAPI),
		FirstEntry:       firstOrEmpty(epIDs),
		Impact:           impact,
	})

	lineCount := countLines(content)
	if lineCount > maxLines {
		return out, fmt.Errorf("generated AGENTS.md has %d lines, exceeding limit %d", lineCount, maxLines)
	}

	sum := sha256.Sum256(content)
	out.Content = content
	out.Report = GenerateReport{
		OutPath:        filepath.ToSlash(req.OutPath),
		LineCount:      lineCount,
		MaxLines:       maxLines,
		Entrypoints:    epIDs,
		OperationCount: len(opIDs),
		ContentDigest:  hex.EncodeToString(sum[:]),
		Limitations: []string{
			"AGENTS.md is a thin navigation index; Go code remains the single source of truth.",
			"Local CLI checks run at Trust Tier 0 and do not grant merge or release approval.",
		},
	}

	if req.Check {
		existing, readErr := os.ReadFile(outAbs)
		if readErr != nil {
			return out, fmt.Errorf("read %s: %w", req.OutPath, readErr)
		}
		if !bytes.Equal(existing, content) {
			return out, fmt.Errorf("AGENTS.md drift detected at %s", req.OutPath)
		}
		return out, nil
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return out, err
	}
	if err := os.WriteFile(outAbs, content, 0o644); err != nil {
		return out, err
	}
	return out, nil
}

type renderParams struct {
	AgentsFileName   string
	BackendRel       string
	ContractsRel     string
	OpenAPIRels      []string
	SDKRels          []string
	WorkflowRel      string
	ReadmeRel        string
	AuthScheme       string
	AuthCookieName   string
	FilterEntrypoint string
	BuildFlags       []string
	Patterns         []string
	MaxLines         int
	Entrypoints      []string
	Operations       []string
	FirstOpenAPI     string
	FirstEntry       string
	Impact           agc.ContractOperation
}

func renderAgentsMD(p renderParams) []byte {
	var b strings.Builder
	b.WriteString("# Agent Guide\n\n")
	b.WriteString("Go source code in `" + p.BackendRel + "` is the single source of truth.\n")
	b.WriteString("Run the commands below from this directory with `goort` on `PATH`.\n\n")

	b.WriteString("## Canonical Contracts and Docs\n\n")
	if p.ContractsRel != "" {
		b.WriteString(fmt.Sprintf("- [Contract snapshots](%s)\n", p.ContractsRel))
	}
	for _, oa := range p.OpenAPIRels {
		b.WriteString(fmt.Sprintf("- [OpenAPI `%s`](%s)\n", filepath.Base(oa), oa))
	}
	for _, sdk := range p.SDKRels {
		b.WriteString(fmt.Sprintf("- [TypeScript SDK `%s`](%s)\n", filepath.Base(sdk), sdk))
	}
	if p.ReadmeRel != "" {
		b.WriteString(fmt.Sprintf("- [Example README](%s)\n", p.ReadmeRel))
	}
	if p.WorkflowRel != "" {
		b.WriteString(fmt.Sprintf("- [AI repair workflow](%s)\n", p.WorkflowRel))
	}
	b.WriteString("\n")

	b.WriteString("## Entrypoints and Operations\n\n")
	b.WriteString("- Entrypoints: `" + strings.Join(p.Entrypoints, "`, `") + "`\n")
	b.WriteString("- Operations: `" + strings.Join(p.Operations, "`, `") + "`\n\n")

	b.WriteString("## Repair Loop\n\n")
	b.WriteString("1. Check contracts and read `diagnostics[].nextAction` (`FIX`, `ESCALATE_TO_HUMAN`, `RETRY_ENVIRONMENT`, `NONE`).\n")
	b.WriteString("2. Assess impact on shared types or operations, inspect rule details with `goort explain`, edit Go code, and regenerate.\n")
	b.WriteString("3. Re-run `goort verify` and `goort gen agents --check` before handoff.\n\n")

	writeAnalysisCommand := func(args []string, patterns []string) {
		args = append(args, p.BuildFlags...)
		if len(patterns) > 0 {
			args = append(args, "--")
			args = append(args, patterns...)
		}
		writeShellCommand(&b, args)
	}

	b.WriteString("```sh\n")
	checkArgs := []string{"goort", "check", "--format=json", "--dir=" + p.BackendRel}
	if p.FilterEntrypoint != "" {
		checkArgs = append(checkArgs, "--entrypoint="+p.FilterEntrypoint)
	}
	writeAnalysisCommand(checkArgs, p.Patterns)

	if p.Impact.OperationID != "" {
		args := []string{"goort", "impact", "--target=operation:" + p.Impact.OperationID}
		if p.Impact.EntrypointID != "" {
			args = append(args, "--entrypoint="+p.Impact.EntrypointID)
		}
		args = append(args, "--format=json", "--dir="+p.BackendRel)
		writeAnalysisCommand(args, p.Patterns)
	}
	b.WriteString("goort explain GOORT-AGC-001 --format=json\n")
	// Fast verification intentionally evaluates the whole module.
	writeAnalysisCommand([]string{"goort", "verify", "--fast", "--format=json", "--dir=" + p.BackendRel}, nil)

	if p.FirstOpenAPI != "" && p.FirstEntry != "" {
		args := []string{"goort", "gen", "openapi", "--check", "--format=json", "--dir=" + p.BackendRel, "--entrypoint=" + p.FirstEntry}
		if p.AuthScheme != "" {
			args = append(args, "--auth-scheme="+p.AuthScheme)
		}
		if p.AuthCookieName != "" {
			args = append(args, "--auth-cookie-name="+p.AuthCookieName)
		}
		args = append(args, "--out="+p.FirstOpenAPI)
		writeAnalysisCommand(args, p.Patterns)
	}
	args := []string{"goort", "gen", "agents", "--check", "--format=json", "--dir=" + p.BackendRel, "--out=" + p.AgentsFileName}
	for _, opt := range []struct {
		name, value string
	}{
		{"entrypoint", p.FilterEntrypoint},
		{"contracts", p.ContractsRel},
		{"openapi", strings.Join(p.OpenAPIRels, ",")},
		{"sdk-dir", strings.Join(p.SDKRels, ",")},
		{"workflow-doc", p.WorkflowRel},
		{"readme", p.ReadmeRel},
		{"auth-scheme", p.AuthScheme},
		{"auth-cookie-name", p.AuthCookieName},
	} {
		if opt.value != "" {
			args = append(args, "--"+opt.name+"="+opt.value)
		}
	}
	if p.MaxLines > 0 && p.MaxLines != DefaultMaxLines {
		args = append(args, fmt.Sprintf("--max-lines=%d", p.MaxLines))
	}
	writeAnalysisCommand(args, p.Patterns)
	b.WriteString("```\n\n")

	b.WriteString("## Boundaries\n\n")
	b.WriteString("- Local CLI checks run at Trust Tier 0 and cannot approve merges or releases.\n")
	b.WriteString("- Escalate `ESCALATE_TO_HUMAN` findings and Ratchet `REVIEW` decisions to a human reviewer.\n")

	return []byte(b.String())
}

// writeShellCommand quotes each argument for the guide's POSIX shell examples.
func writeShellCommand(b *strings.Builder, args []string) {
	for i, arg := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if arg == "" || strings.ContainsFunc(arg, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
				strings.ContainsRune("_./=,+:@-", c))
		}) {
			b.WriteByte('\'')
			b.WriteString(strings.ReplaceAll(arg, "'", `'\''`))
			b.WriteByte('\'')
		} else {
			b.WriteString(arg)
		}
	}
	b.WriteByte('\n')
}

func collectGraphTargets(graph agc.CanonicalGraph, filterEntrypoint string) ([]string, []string, agc.ContractOperation, error) {
	var impact agc.ContractOperation
	epSet := make(map[string]struct{})
	opSet := make(map[string]struct{})
	for _, ep := range graph.ContractEntrypoints {
		if filterEntrypoint != "" && ep.EntrypointID != filterEntrypoint {
			continue
		}
		epSet[ep.EntrypointID] = struct{}{}
	}
	if filterEntrypoint != "" && len(epSet) == 0 {
		return nil, nil, impact, fmt.Errorf("entrypoint %q not found", filterEntrypoint)
	}
	for _, op := range graph.ContractOperations {
		if filterEntrypoint != "" && op.EntrypointID != filterEntrypoint {
			continue
		}
		opSet[op.OperationID] = struct{}{}
		if impact.OperationID == "" || op.OperationID < impact.OperationID ||
			(op.OperationID == impact.OperationID && op.EntrypointID < impact.EntrypointID) {
			impact = op
		}
	}
	eps := make([]string, 0, len(epSet))
	for id := range epSet {
		eps = append(eps, id)
	}
	slices.Sort(eps)
	ops := make([]string, 0, len(opSet))
	for id := range opSet {
		ops = append(ops, id)
	}
	slices.Sort(ops)
	return eps, ops, impact, nil
}

func slashRelAbs(baseDir, target string) string {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return filepath.ToSlash(target)
	}
	return slashRel(baseDir, absTarget)
}

func slashRel(baseDir, absTarget string) string {
	rel, err := filepath.Rel(baseDir, absTarget)
	if err != nil {
		return filepath.ToSlash(absTarget)
	}
	return filepath.ToSlash(rel)
}

func firstOrEmpty(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

func countLines(b []byte) int {
	trimmed := bytes.TrimSuffix(b, []byte("\n"))
	if len(trimmed) == 0 {
		return 0
	}
	return bytes.Count(trimmed, []byte("\n")) + 1
}
