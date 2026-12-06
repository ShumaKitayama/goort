package agc

import (
	"cmp"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
)

type Verdict string

const (
	VerdictSatisfied Verdict = "SATISFIED"
	VerdictViolated  Verdict = "VIOLATED"
	VerdictUnknown   Verdict = "UNKNOWN"
)

type EvidenceKind string

const (
	EvidenceStatic  EvidenceKind = "STATIC"
	EvidenceRuntime EvidenceKind = "RUNTIME"
	EvidenceTest    EvidenceKind = "TEST"
)

type Enforcement string

const (
	EnforcementEnforced    Enforcement = "ENFORCED"
	EnforcementNotEnforced Enforcement = "NOT_ENFORCED"
	EnforcementUnknown     Enforcement = "UNKNOWN"
)

type Severity string

const (
	SeverityError Severity = "ERROR"
	SeverityWarn  Severity = "WARN"
	SeverityInfo  Severity = "INFO"
)

type NextAction string

const (
	ActionFix              NextAction = "FIX"
	ActionEscalateToHuman  NextAction = "ESCALATE_TO_HUMAN"
	ActionRetryEnvironment NextAction = "RETRY_ENVIRONMENT"
	ActionNone             NextAction = "NONE"
)

// Evidence separates observation mechanism, enforcement, and coverage.
type Evidence struct {
	Kind        EvidenceKind `json:"kind"`
	Enforcement Enforcement  `json:"enforcement"`
	Coverage    string       `json:"coverage"`
}

// SourceLocation is always repository-relative with forward slashes.
type SourceLocation struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// Diagnostic conforms to the P0c-1 §5.1 structured diagnostic schema.
type Diagnostic struct {
	SchemaVersion  string         `json:"schemaVersion"`
	RuleID         string         `json:"ruleId"`
	Severity       Severity       `json:"severity"`
	Axis           string         `json:"axis"`
	EntrypointID   string         `json:"entrypointId,omitzero"`
	OperationID    string         `json:"operationId,omitzero"`
	Verdict        Verdict        `json:"verdict"`
	Evidence       Evidence       `json:"evidence"`
	SourceLocation SourceLocation `json:"sourceLocation"`
	Message        string         `json:"message"`
	Remediation    string         `json:"remediation"`
	NextAction     NextAction     `json:"nextAction"`
}

func makeSourceLocation(rootDir string, fset *token.FileSet, pos token.Pos) SourceLocation {
	if fset == nil || !pos.IsValid() {
		return SourceLocation{}
	}
	p := fset.Position(pos)
	file := p.Filename
	if rootDir != "" {
		if rel, err := filepath.Rel(rootDir, file); err == nil {
			file = rel
		}
	}
	return SourceLocation{
		File:   filepath.ToSlash(file),
		Line:   p.Line,
		Column: p.Column,
	}
}

func sortDiagnostics(diags []Diagnostic) {
	slices.SortFunc(diags, func(a, b Diagnostic) int {
		if c := strings.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		if c := strings.Compare(a.SourceLocation.File, b.SourceLocation.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.SourceLocation.Line, b.SourceLocation.Line); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
}

// AnalysisResult bundles the CanonicalGraph, 3 projections, and ExitCode evaluation.
type AnalysisResult struct {
	LoadErr             error
	Graph               CanonicalGraph
	Contract            ContractProjection
	Structure           StructureProjection
	Evidence            EvidenceProjection
	HasMandatoryUnknown bool
}

// ExitCode implements P0c-1 §5.3:
// 2: load/build/syntax/type error
// 1: ERROR diagnostic or mandatory contract item is UNKNOWN
// 0: no ERROR diagnostics and all mandatory contract items resolved
func (r AnalysisResult) ExitCode() int {
	if r.LoadErr != nil {
		return 2
	}
	if r.HasMandatoryUnknown {
		return 1
	}
	for _, d := range r.Graph.Diagnostics {
		if d.Severity == SeverityError {
			return 1
		}
	}
	return 0
}
