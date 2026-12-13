package agentdoc

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

// CheckRequest configures read-only stale-instruction and reference checks on AGENTS.md.
type CheckRequest struct {
	Dir        string
	AgentsPath string
	Patterns   []string
	BuildFlags []string
	MaxLines   int
}

// CheckReport summarizes the read-only verification of an AGENTS.md file.
type CheckReport struct {
	AgentsPath        string           `json:"agentsPath"`
	LineCount         int              `json:"lineCount"`
	MaxLines          int              `json:"maxLines"`
	CheckedReferences int              `json:"checkedReferences"`
	CheckedCommands   int              `json:"checkedCommands"`
	Entrypoints       []string         `json:"entrypoints"`
	Limitations       []string         `json:"limitations"`
	Diagnostics       []agc.Diagnostic `json:"diagnostics"`
	AGCResult         agc.CheckResult  `json:"-"`
}

var markdownLinkRe = regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)

var forbiddenCommandFlags = map[string]struct{}{
	"approved":                   {},
	"trusted":                    {},
	"trust-tier":                 {},
	"tier":                       {},
	"skip-required-verification": {},
	"parity-result":              {},
}

type cmdSpec struct {
	boolFlags  map[string]struct{}
	valueFlags map[string]struct{}
	pathFlags  map[string]struct{}
}

var commonBoolFlags = map[string]struct{}{
	"json":     {},
	"no-cache": {},
	"h":        {},
	"help":     {},
}

var commonValueFlags = map[string]struct{}{
	"format":     {},
	"dir":        {},
	"entrypoint": {},
	"tags":       {},
	"timeout":    {},
	"max-bytes":  {},
}

var commonPathFlags = map[string]struct{}{
	"dir": {},
}

var commandSpecs = map[string]cmdSpec{
	"check": {
		boolFlags:  mergeSets(commonBoolFlags, "ratchet", "bootstrap"),
		valueFlags: mergeSets(commonValueFlags, "base", "policy"),
		pathFlags:  mergeSets(commonPathFlags, "base"),
	},
	"graph": {
		boolFlags:  mergeSets(commonBoolFlags),
		valueFlags: mergeSets(commonValueFlags, "projection", "operation", "limit"),
		pathFlags:  mergeSets(commonPathFlags),
	},
	"impact": {
		boolFlags:  mergeSets(commonBoolFlags),
		valueFlags: mergeSets(commonValueFlags, "target"),
		pathFlags:  mergeSets(commonPathFlags),
	},
	"explain": {
		boolFlags:  mergeSets(commonBoolFlags, "all"),
		valueFlags: mergeSets(commonValueFlags),
		pathFlags:  mergeSets(commonPathFlags),
	},
	"snapshot": {
		boolFlags:  mergeSets(commonBoolFlags, "check", "write"),
		valueFlags: mergeSets(commonValueFlags, "contracts"),
		pathFlags:  mergeSets(commonPathFlags, "contracts"),
	},
	"diff": {
		boolFlags:  mergeSets(commonBoolFlags, "bootstrap"),
		valueFlags: mergeSets(commonValueFlags, "base", "candidate", "policy"),
		pathFlags:  mergeSets(commonPathFlags, "base", "candidate"),
	},
	"diff openapi": {
		boolFlags:  mergeSets(commonBoolFlags, "check"),
		valueFlags: mergeSets(commonValueFlags, "base", "candidate", "base-dir", "candidate-dir", "contracts", "base-contracts", "policy", "oasdiff-bin", "oasdiff-sha256"),
		pathFlags:  mergeSets(commonPathFlags, "base", "candidate", "base-dir", "candidate-dir", "contracts", "base-contracts", "oasdiff-bin"),
	},
	"gate": {
		boolFlags:  mergeSets(commonBoolFlags),
		valueFlags: mergeSets(commonValueFlags, "base-contracts", "policy", "candidate-dir", "context", "reviews", "evidence", "github-api"),
		pathFlags:  mergeSets(commonPathFlags, "base-contracts", "candidate-dir", "context", "reviews", "evidence"),
	},
	"gen openapi": {
		boolFlags:  mergeSets(commonBoolFlags, "check"),
		valueFlags: mergeSets(commonValueFlags, "out", "title", "api-version", "auth-scheme", "auth-cookie-name"),
		pathFlags:  mergeSets(commonPathFlags, "out"),
	},
	"gen sdk": {
		boolFlags:  mergeSets(commonBoolFlags, "check"),
		valueFlags: mergeSets(commonValueFlags, "out", "title", "api-version", "auth-scheme", "auth-cookie-name", "toolchain-dir", "node-bin"),
		pathFlags:  mergeSets(commonPathFlags, "out", "toolchain-dir", "node-bin"),
	},
	"gen agents": {
		boolFlags:  mergeSets(commonBoolFlags, "check"),
		valueFlags: mergeSets(commonValueFlags, "out", "contracts", "openapi", "sdk-dir", "workflow-doc", "readme", "auth-scheme", "auth-cookie-name", "max-lines"),
		pathFlags:  mergeSets(commonPathFlags, "out", "contracts", "openapi", "sdk-dir", "workflow-doc", "readme"),
	},
	"verify": {
		boolFlags:  mergeSets(commonBoolFlags, "fast", "full", "sequential", "bootstrap"),
		valueFlags: mergeSets(commonValueFlags, "contracts", "base-contracts", "base-dir", "policy", "openapi", "sdk-dir", "auth-scheme", "auth-cookie-name", "oasdiff-bin", "oasdiff-sha256", "toolchain-dir", "node-bin", "candidate-trust", "require-stage", "exclude-stage"),
		pathFlags:  mergeSets(commonPathFlags, "contracts", "base-contracts", "base-dir", "openapi", "sdk-dir", "oasdiff-bin", "toolchain-dir", "node-bin"),
	},
	"cache": {
		boolFlags:  mergeSets(commonBoolFlags),
		valueFlags: mergeSets(commonValueFlags),
		pathFlags:  mergeSets(commonPathFlags),
	},
	"version": {
		boolFlags:  mergeSets(commonBoolFlags),
		valueFlags: mergeSets(commonValueFlags),
		pathFlags:  mergeSets(commonPathFlags),
	},
	"help": {
		boolFlags:  mergeSets(commonBoolFlags),
		valueFlags: mergeSets(commonValueFlags),
		pathFlags:  mergeSets(commonPathFlags),
	},
}

// Check inspects an AGENTS.md file for line-budget, stale links, unknown CLI flags, and stale targets.
func Check(ctx context.Context, req CheckRequest) (CheckReport, error) {
	maxLines := cmp.Or(req.MaxLines, DefaultMaxLines)
	rep := CheckReport{
		AgentsPath:  filepath.ToSlash(req.AgentsPath),
		MaxLines:    maxLines,
		Entrypoints: []string{},
		Limitations: []string{
			"Checks local relative links and fenced goort commands; external URLs and arbitrary shell scripts are not executed.",
			"Validates concrete targets against Fresh AGC; angle-bracket placeholders such as <ruleId> are skipped.",
		},
		Diagnostics: []agc.Diagnostic{},
	}
	if strings.TrimSpace(req.AgentsPath) == "" {
		return rep, fmt.Errorf("AGENTS.md path is required")
	}

	agentsAbs, err := filepath.Abs(req.AgentsPath)
	if err != nil {
		return rep, err
	}
	raw, err := os.ReadFile(agentsAbs)
	if err != nil {
		return rep, err
	}
	dirAbs, err := filepath.Abs(cmp.Or(strings.TrimSpace(req.Dir), filepath.Dir(agentsAbs)))
	if err != nil {
		return rep, err
	}
	agentsDir := filepath.Dir(agentsAbs)
	relFile := displayPath(dirAbs, agentsAbs)

	svc := agc.NewService()
	chk := svc.Check(ctx, agc.CommonRequest{
		Dir:        dirAbs,
		Patterns:   req.Patterns,
		BuildFlags: req.BuildFlags,
		NoCache:    true,
	})
	rep.AGCResult = chk
	if chk.Analysis.LoadErr != nil {
		return rep, chk.Analysis.LoadErr
	}
	epSet := make(map[string]struct{})
	opEntrypoints := make(map[string]map[string]struct{})
	for _, ep := range chk.Analysis.Graph.ContractEntrypoints {
		epSet[ep.EntrypointID] = struct{}{}
	}
	for _, op := range chk.Analysis.Graph.ContractOperations {
		if opEntrypoints[op.OperationID] == nil {
			opEntrypoints[op.OperationID] = make(map[string]struct{})
		}
		opEntrypoints[op.OperationID][op.EntrypointID] = struct{}{}
	}
	for id := range epSet {
		rep.Entrypoints = append(rep.Entrypoints, id)
	}
	slices.Sort(rep.Entrypoints)

	lines := splitLines(string(raw))
	rep.LineCount = countLines(raw)
	if rep.LineCount > maxLines {
		rep.Diagnostics = append(rep.Diagnostics, agentDiag(
			"GOORT-AGENT-001",
			relFile, maxLines+1, 1,
			fmt.Sprintf("AGENTS.md has %d lines, exceeding maximum %d", rep.LineCount, maxLines),
			"Trim AGENTS.md to 100 lines or fewer and link to canonical contracts instead of duplicating details.",
		))
	}

	inFence := false
	var fenceLines []codeLine
	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if inFence {
				checked := validateCodeBlock(fenceLines, relFile, agentsDir, epSet, opEntrypoints, &rep.Diagnostics)
				rep.CheckedCommands += checked
				fenceLines = nil
				inFence = false
			} else {
				inFence = true
			}
			continue
		}
		if inFence {
			fenceLines = append(fenceLines, codeLine{lineNum: lineNum, text: line})
			continue
		}

		// Check Markdown links outside code fences.
		matches := markdownLinkRe.FindAllStringSubmatchIndex(line, -1)
		for _, m := range matches {
			target := strings.TrimSpace(line[m[2]:m[3]])
			col := m[2] + 1
			if target == "" || strings.HasPrefix(target, "#") ||
				strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") ||
				strings.HasPrefix(target, "mailto:") {
				continue
			}
			rep.CheckedReferences++
			pathPart, _, _ := strings.Cut(target, "#")
			resolved := filepath.Join(agentsDir, filepath.FromSlash(pathPart))
			if _, statErr := os.Stat(resolved); statErr != nil {
				rep.Diagnostics = append(rep.Diagnostics, agentDiag(
					"GOORT-AGENT-002",
					relFile, lineNum, col,
					fmt.Sprintf("stale or missing reference %q in AGENTS.md", target),
					fmt.Sprintf("Update or remove link %q so it points to an existing file or directory.", target),
				))
			}
		}
	}

	return rep, nil
}

type codeLine struct {
	lineNum int
	text    string
}

func validateCodeBlock(lines []codeLine, relFile, agentsDir string, epSet map[string]struct{}, opEntrypoints map[string]map[string]struct{}, diags *[]agc.Diagnostic) int {
	checked := 0
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i].text)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		startLine := lines[i].lineNum
		var joined strings.Builder
		joined.WriteString(trimmed)
		for strings.HasSuffix(trimmed, `\`) && i+1 < len(lines) {
			s := strings.TrimSuffix(joined.String(), `\`)
			joined.Reset()
			joined.WriteString(strings.TrimSpace(s))
			joined.WriteByte(' ')
			i++
			trimmed = strings.TrimSpace(lines[i].text)
			joined.WriteString(trimmed)
		}
		cmdText := joined.String()
		tokens, err := splitShellTokens(cmdText)
		if err != nil || len(tokens) == 0 {
			continue
		}
		if filepath.Base(tokens[0]) != "goort" {
			continue
		}
		checked++
		validateGoortCommand(tokens, startLine, 1, relFile, agentsDir, epSet, opEntrypoints, diags)
	}
	return checked
}

func validateGoortCommand(tokens []string, lineNum, col int, relFile, agentsDir string, epSet map[string]struct{}, opEntrypoints map[string]map[string]struct{}, diags *[]agc.Diagnostic) {
	if len(tokens) < 2 {
		return
	}
	cmdKey := tokens[1]
	argStart := 2
	if (cmdKey == "gen" || cmdKey == "diff" || cmdKey == "cache") && len(tokens) >= 3 && !strings.HasPrefix(tokens[2], "-") {
		twoWord := cmdKey + " " + tokens[2]
		if _, ok := commandSpecs[twoWord]; ok {
			cmdKey = twoWord
			argStart = 3
		} else if cmdKey != "cache" {
			*diags = append(*diags, agentDiag(
				"GOORT-AGENT-003",
				relFile, lineNum, col,
				fmt.Sprintf("unknown goort subcommand %q", twoWord),
				"Use a supported goort subcommand from `docs/cli/reference.md`.",
			))
			return
		}
	}
	spec, ok := commandSpecs[cmdKey]
	if !ok {
		*diags = append(*diags, agentDiag(
			"GOORT-AGENT-003",
			relFile, lineNum, col,
			fmt.Sprintf("unknown goort subcommand %q", cmdKey),
			"Use a supported goort subcommand from `docs/cli/reference.md`.",
		))
		return
	}

	var positional []string
	var entrypoint, target string
	for i := argStart; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "--" {
			positional = append(positional, tokens[i+1:]...)
			break
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			positional = append(positional, tok)
			continue
		}
		rawName := strings.TrimLeft(tok, "-")
		name, val, hasEq := strings.Cut(rawName, "=")
		if _, forb := forbiddenCommandFlags[name]; forb {
			*diags = append(*diags, agentDiag(
				"GOORT-AGENT-005",
				relFile, lineNum, col,
				fmt.Sprintf("forbidden self-approval or trust flag --%s in example command", name),
				"Remove self-approval flags and escalate review-required decisions to a human reviewer.",
			))
			continue
		}
		_, isBool := spec.boolFlags[name]
		_, isVal := spec.valueFlags[name]
		if !isBool && !isVal {
			*diags = append(*diags, agentDiag(
				"GOORT-AGENT-003",
				relFile, lineNum, col,
				fmt.Sprintf("unknown flag --%s for `goort %s`", name, cmdKey),
				fmt.Sprintf("Replace or remove --%s using `goort %s --help`.", name, cmdKey),
			))
			continue
		}
		if isVal && !hasEq {
			if i+1 >= len(tokens) {
				*diags = append(*diags, agentDiag(
					"GOORT-AGENT-003",
					relFile, lineNum, col,
					fmt.Sprintf("missing value for flag --%s in `goort %s`", name, cmdKey),
					fmt.Sprintf("Provide a value for --%s.", name),
				))
				continue
			}
			i++
			val = tokens[i]
		}
		switch name {
		case "entrypoint":
			entrypoint = val
		case "target":
			target = val
		}
		if isPlaceholder(val) {
			continue
		}
		if _, isPath := spec.pathFlags[name]; isPath && val != "-" {
			for p := range strings.SplitSeq(val, ",") {
				p = strings.TrimSpace(p)
				if p == "" || isPlaceholder(p) {
					continue
				}
				resolved := p
				if !filepath.IsAbs(resolved) {
					resolved = filepath.Join(agentsDir, filepath.FromSlash(p))
				}
				if _, statErr := os.Stat(resolved); statErr != nil {
					*diags = append(*diags, agentDiag(
						"GOORT-AGENT-004",
						relFile, lineNum, col,
						fmt.Sprintf("stale path %q in --%s", p, name),
						fmt.Sprintf("Update --%s=%s or regenerate AGENTS.md with `goort gen agents`.", name, p),
					))
				}
			}
		}
		if name == "entrypoint" && val != "" {
			if _, exists := epSet[val]; !exists {
				*diags = append(*diags, agentDiag(
					"GOORT-AGENT-004",
					relFile, lineNum, col,
					fmt.Sprintf("stale entrypoint %q in --entrypoint", val),
					"Update --entrypoint to match a declared goort.New AppID or regenerate AGENTS.md.",
				))
			}
		}
		if name == "target" && val != "" {
			if opID, ok := strings.CutPrefix(val, "operation:"); ok && !isPlaceholder(opID) {
				if _, exists := opEntrypoints[opID]; !exists {
					*diags = append(*diags, agentDiag(
						"GOORT-AGENT-004",
						relFile, lineNum, col,
						fmt.Sprintf("stale operation target %q in --target", val),
						"Update --target to an existing operation ID or regenerate AGENTS.md.",
					))
				}
			}
		}
	}

	if cmdKey == "impact" {
		opID, isOperation := strings.CutPrefix(target, "operation:")
		owners := opEntrypoints[opID]
		_, knownEntrypoint := epSet[entrypoint]
		_, owns := owners[entrypoint]
		if isOperation && len(owners) > 0 && knownEntrypoint && !owns {
			*diags = append(*diags, agentDiag(
				"GOORT-AGENT-004",
				relFile, lineNum, col,
				fmt.Sprintf("operation %q is not declared by entrypoint %q", opID, entrypoint),
				"Select an entrypoint that declares the operation or regenerate AGENTS.md with `goort gen agents`.",
			))
		}
	}

	if cmdKey == "explain" && len(positional) > 0 {
		ruleID := positional[0]
		if !isPlaceholder(ruleID) {
			_, okAGC := agc.LookupRule(ruleID)
			_, okRatchet := policy.LookupRatchetRule(ruleID)
			if !okAGC && !okRatchet {
				*diags = append(*diags, agentDiag(
					"GOORT-AGENT-004",
					relFile, lineNum, col,
					fmt.Sprintf("unknown ruleId %q in `goort explain`", ruleID),
					"Use a valid ruleId from `goort explain --all`.",
				))
			}
		}
	}
}

func agentDiag(ruleID, file string, line, col int, msg, rem string) agc.Diagnostic {
	return agc.Diagnostic{
		RuleID:   ruleID,
		Severity: agc.SeverityError,
		Axis:     axisForAgentRule(ruleID),
		Verdict:  agc.VerdictViolated,
		Evidence: agc.Evidence{
			Kind:        agc.EvidenceStatic,
			Enforcement: agc.EnforcementEnforced,
			Coverage:    "agent_doc_verification",
		},
		SourceLocation: agc.SourceLocation{
			File:   file,
			Line:   line,
			Column: col,
		},
		Message:     msg,
		Remediation: rem,
		NextAction:  agc.ActionFix,
	}
}

func axisForAgentRule(ruleID string) string {
	if ruleID == "GOORT-AGENT-005" {
		return "security"
	}
	return "structure"
}

func mergeSets(base map[string]struct{}, extra ...string) map[string]struct{} {
	out := make(map[string]struct{}, len(base)+len(extra))
	for k := range base {
		out[k] = struct{}{}
	}
	for _, k := range extra {
		out[k] = struct{}{}
	}
	return out
}

func splitShellTokens(s string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				continue
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			inToken = true
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
			continue
		}
		if c == '\\' && i+1 < len(s) {
			i++
			cur.WriteByte(s[i])
			inToken = true
			continue
		}
		cur.WriteByte(c)
		inToken = true
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func isPlaceholder(v string) bool {
	return strings.Contains(v, "<") && strings.Contains(v, ">")
}

func displayPath(baseDir, target string) string {
	rel, err := filepath.Rel(baseDir, target)
	if err != nil {
		return filepath.ToSlash(target)
	}
	return filepath.ToSlash(rel)
}
