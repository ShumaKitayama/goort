package agc

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Service provides a unified, read-only analysis boundary for CLI and future MCP consumers.
type Service struct{}

// NewService creates a stateless AGC analysis service.
func NewService() *Service {
	return &Service{}
}

// CommonRequest holds shared options across check, graph, and impact.
type CommonRequest struct {
	Dir           string
	Patterns      []string
	BuildFlags    []string
	EntrypointID  string
	NoCache       bool
	MaxCacheBytes int64
	Env           []string
}

// CheckResult bundles the AnalysisResult, ExecutionReport, and filtered diagnostics.
type CheckResult struct {
	Analysis    AnalysisResult
	Report      ExecutionReport
	Entrypoints []string
	Diagnostics []Diagnostic
}

// Check runs static AGC verification and optionally filters by EntrypointID.
func (s *Service) Check(ctx context.Context, req CommonRequest) CheckResult {
	res, rep := AnalyzeIncrementalContext(ctx, req.Dir, req.Patterns, req.BuildFlags, IncrementalOptions{
		NoCache:       req.NoCache,
		MaxCacheBytes: req.MaxCacheBytes,
		Env:           req.Env,
	})
	eps := collectEntrypointIDs(res.Graph, req.EntrypointID)
	diags := filterDiagnosticsByEntrypoint(res.Graph.Diagnostics, req.EntrypointID)
	if diags == nil {
		diags = []Diagnostic{}
	}
	return CheckResult{
		Analysis:    res,
		Report:      rep,
		Entrypoints: eps,
		Diagnostics: diags,
	}
}

// GraphRequest configures bounded CanonicalGraph retrieval.
type GraphRequest struct {
	CommonRequest
	Projection string // "all", "contract", "structure", "evidence"
	Operation  string
	Limit      int
}

// GraphPage captures bounded/truncated graph output metadata.
type GraphPage struct {
	Projection    string               `json:"projection"`
	GraphVersion  string               `json:"graphVersion"`
	SchemaIR      string               `json:"schemaIRVersion,omitempty"`
	Contract      *ContractProjection  `json:"contract,omitempty"`
	Structure     *StructureProjection `json:"structure,omitempty"`
	Evidence      *EvidenceProjection  `json:"evidence,omitempty"`
	Operation     *OperationView       `json:"operation,omitempty"`
	TotalCount    int                  `json:"totalCount"`
	ReturnedCount int                  `json:"returnedCount"`
	OmittedCount  int                  `json:"omittedCount"`
	Truncated     bool                 `json:"truncated"`
	NextHint      string               `json:"nextHint,omitempty"`
}

// OperationView combines Contract and Structure views for a single (entrypointId, operationId).
type OperationView struct {
	Contract  ContractOperation   `json:"contract"`
	Structure *StructureOperation `json:"structure,omitempty"`
}

// GraphResponse bundles the bounded GraphPage with ExecutionReport and any selection diagnostics.
type GraphResponse struct {
	Analysis    AnalysisResult
	Report      ExecutionReport
	Entrypoints []string
	Diagnostics []Diagnostic
	Page        GraphPage
}

// Graph retrieves the CanonicalGraph (all or single projection, or single operation, optionally bounded by Limit).
func (s *Service) Graph(ctx context.Context, req GraphRequest) GraphResponse {
	if req.Projection == "" {
		req.Projection = "all"
	}
	res, rep := AnalyzeIncrementalContext(ctx, req.Dir, req.Patterns, req.BuildFlags, IncrementalOptions{
		NoCache:       req.NoCache,
		MaxCacheBytes: req.MaxCacheBytes,
		Env:           req.Env,
	})
	resp := GraphResponse{
		Analysis:    res,
		Report:      rep,
		Entrypoints: collectEntrypointIDs(res.Graph, req.EntrypointID),
		Diagnostics: []Diagnostic{},
		Page: GraphPage{
			Projection:   req.Projection,
			GraphVersion: GraphVersion,
			SchemaIR:     SchemaIRVersion,
		},
	}
	if res.LoadErr != nil {
		return resp
	}

	// Single operation selection
	if req.Operation != "" {
		var matches []ContractOperation
		for _, op := range res.Contract.Operations {
			if op.OperationID == req.Operation && (req.EntrypointID == "" || op.EntrypointID == req.EntrypointID) {
				matches = append(matches, op)
			}
		}
		if len(matches) == 0 {
			resp.Diagnostics = append(resp.Diagnostics, impactDiag("GOORT-GRAPH-001", SeverityError,
				fmt.Sprintf("Operation %q not found.", req.Operation),
				"Run 'goort graph --projection=contract' to list available operations.", ActionFix))
			return resp
		}
		if len(matches) > 1 && req.EntrypointID == "" {
			eps := make([]string, 0, len(matches))
			for _, m := range matches {
				eps = append(eps, m.EntrypointID)
			}
			slices.Sort(eps)
			resp.Diagnostics = append(resp.Diagnostics, impactDiag("GOORT-GRAPH-002", SeverityError,
				fmt.Sprintf("Operation %q exists in multiple entrypoints: %s.", req.Operation, strings.Join(eps, ", ")),
				"Pass --entrypoint=<entrypointId> to select one unambiguously.", ActionFix))
			return resp
		}
		cop := matches[0]
		var sop *StructureOperation
		for i := range res.Structure.Operations {
			if res.Structure.Operations[i].EntrypointID == cop.EntrypointID && res.Structure.Operations[i].OperationID == cop.OperationID {
				copySop := res.Structure.Operations[i]
				sop = &copySop
				break
			}
		}
		resp.Page.Operation = &OperationView{Contract: cop, Structure: sop}
		resp.Page.TotalCount = 1
		resp.Page.ReturnedCount = 1
		resp.Diagnostics = filterDiagnosticsByEntrypoint(res.Graph.Diagnostics, cop.EntrypointID)
		return resp
	}

	// Filter projections by EntrypointID if requested, and apply optional Limit to operations.
	cp := res.Contract
	sp := res.Structure
	ep := res.Evidence
	if req.EntrypointID != "" {
		cp = filterContractByEntrypoint(cp, req.EntrypointID)
		sp = filterStructureByEntrypoint(sp, req.EntrypointID)
		ep.Diagnostics = filterDiagnosticsByEntrypoint(ep.Diagnostics, req.EntrypointID)
	}

	totalOps := len(cp.Operations)
	returnedOps := totalOps
	if req.Limit > 0 && totalOps > req.Limit {
		cp.Operations = cp.Operations[:req.Limit]
		if len(sp.Operations) > req.Limit {
			sp.Operations = sp.Operations[:req.Limit]
		}
		returnedOps = req.Limit
		resp.Page.Truncated = true
		resp.Page.OmittedCount = totalOps - req.Limit
		resp.Page.NextHint = "Use --operation=<operationId> or --entrypoint=<entrypointId> to fetch specific operations without truncation."
	}
	resp.Page.TotalCount = totalOps
	resp.Page.ReturnedCount = returnedOps

	switch req.Projection {
	case "contract":
		resp.Page.Contract = &cp
	case "structure":
		resp.Page.Structure = &sp
	case "evidence":
		resp.Page.Evidence = &ep
	case "all":
		resp.Page.Contract = &cp
		resp.Page.Structure = &sp
		resp.Page.Evidence = &ep
	default:
		resp.Diagnostics = append(resp.Diagnostics, impactDiag("GOORT-GRAPH-003", SeverityError,
			fmt.Sprintf("Unsupported projection %q (expected all, contract, structure, or evidence).", req.Projection),
			"Pass --projection=all|contract|structure|evidence.", ActionFix))
		return resp
	}
	resp.Diagnostics = ep.Diagnostics
	if resp.Diagnostics == nil {
		resp.Diagnostics = []Diagnostic{}
	}
	return resp
}

// ImpactRequest configures static impact analysis.
type ImpactRequest struct {
	CommonRequest
	TargetKind string
	TargetID   string
}

// ImpactResponse bundles ImpactResult with ExecutionReport and diagnostics.
type ImpactResponse struct {
	Analysis    AnalysisResult
	Report      ExecutionReport
	Entrypoints []string
	Diagnostics []Diagnostic
	Impact      ImpactResult
}

// Impact computes static impact for an operation, package, or type target.
func (s *Service) Impact(ctx context.Context, req ImpactRequest) ImpactResponse {
	res, rep := AnalyzeIncrementalContext(ctx, req.Dir, req.Patterns, req.BuildFlags, IncrementalOptions{
		NoCache:       req.NoCache,
		MaxCacheBytes: req.MaxCacheBytes,
		Env:           req.Env,
	})
	resp := ImpactResponse{
		Analysis:    res,
		Report:      rep,
		Entrypoints: collectEntrypointIDs(res.Graph, req.EntrypointID),
		Diagnostics: []Diagnostic{},
	}
	if res.LoadErr != nil {
		return resp
	}
	imp, diags := ComputeImpact(res.Graph, req.TargetKind, req.TargetID, req.EntrypointID)
	resp.Impact = imp
	if diags != nil {
		resp.Diagnostics = diags
	}
	return resp
}

// Explain looks up a canonical RuleSpec from the Rule Catalog.
func (s *Service) Explain(ruleID string) (RuleSpec, bool) {
	return LookupRule(ruleID)
}

// CacheStatus returns cache usage statistics for the workspace resolved from dir.
func (s *Service) CacheStatus(dir string, maxBytes int64) (CacheInfo, error) {
	bc, err := ResolveBuildContext(dir, nil, nil)
	if err != nil {
		return CacheInfo{}, err
	}
	return CacheStatus(bc.WorkspaceRoot, maxBytes)
}

// CacheClear safely deletes the GOort AGC cache for the workspace resolved from dir.
func (s *Service) CacheClear(dir string) (string, error) {
	bc, err := ResolveBuildContext(dir, nil, nil)
	if err != nil {
		return "", err
	}
	if err := ClearCache(bc.WorkspaceRoot); err != nil {
		return "", err
	}
	return cacheBaseDir(bc.WorkspaceRoot), nil
}

func collectEntrypointIDs(g CanonicalGraph, filter string) []string {
	out := make([]string, 0, len(g.ContractEntrypoints))
	for _, ep := range g.ContractEntrypoints {
		if filter == "" || ep.EntrypointID == filter {
			out = append(out, ep.EntrypointID)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func filterDiagnosticsByEntrypoint(diags []Diagnostic, epID string) []Diagnostic {
	if epID == "" {
		if diags == nil {
			return []Diagnostic{}
		}
		return slices.Clone(diags)
	}
	out := make([]Diagnostic, 0)
	for _, d := range diags {
		if d.EntrypointID == "" || d.EntrypointID == epID {
			out = append(out, d)
		}
	}
	return out
}

func filterContractByEntrypoint(cp ContractProjection, epID string) ContractProjection {
	out := ContractProjection{
		GraphVersion:    cp.GraphVersion,
		SchemaIRVersion: cp.SchemaIRVersion,
		Entrypoints:     []ContractEntrypoint{},
		Operations:      []ContractOperation{},
	}
	for _, ep := range cp.Entrypoints {
		if ep.EntrypointID == epID {
			out.Entrypoints = append(out.Entrypoints, ep)
		}
	}
	for _, op := range cp.Operations {
		if op.EntrypointID == epID {
			out.Operations = append(out.Operations, op)
		}
	}
	return out
}

func filterStructureByEntrypoint(sp StructureProjection, epID string) StructureProjection {
	out := StructureProjection{
		GraphVersion:  sp.GraphVersion,
		BuildIdentity: sp.BuildIdentity,
		Entrypoints:   []StructureEntrypoint{},
		Operations:    []StructureOperation{},
		OrphanRoutes:  sp.OrphanRoutes,
		Packages:      sp.Packages,
	}
	for _, ep := range sp.Entrypoints {
		if ep.EntrypointID == epID {
			out.Entrypoints = append(out.Entrypoints, ep)
		}
	}
	for _, op := range sp.Operations {
		if op.EntrypointID == epID {
			out.Operations = append(out.Operations, op)
		}
	}
	return out
}
