package agc

import (
	"fmt"
	"slices"
	"strings"
)

// ImpactTarget identifies the starting entity for static impact analysis.
type ImpactTarget struct {
	Kind string `json:"kind"` // "operation", "package", "type"
	ID   string `json:"id"`
}

// AffectedOperation describes an operation statically reachable from the impact target.
type AffectedOperation struct {
	EntrypointID   string   `json:"entrypointId"`
	OperationID    string   `json:"operationId"`
	DependencyKind string   `json:"dependencyKind"`
	Path           []string `json:"path,omitempty"`
	Evidence       Evidence `json:"evidence"`
}

// AffectedPackage describes a package statically depending on the impact target.
type AffectedPackage struct {
	PkgPath        string   `json:"pkgPath"`
	DependencyKind string   `json:"dependencyKind"`
	Path           []string `json:"path,omitempty"`
}

// UnknownBoundary documents static analysis limits that impact analysis cannot prove.
type UnknownBoundary struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// ImpactResult is the structured output of static impact analysis.
type ImpactResult struct {
	Target             ImpactTarget        `json:"target"`
	AffectedOperations []AffectedOperation `json:"affectedOperations"`
	AffectedPackages   []AffectedPackage   `json:"affectedPackages"`
	UnknownBoundaries  []UnknownBoundary   `json:"unknownBoundaries"`
	Complete           bool                `json:"complete"`
}

func defaultUnknownBoundaries() []UnknownBoundary {
	return []UnknownBoundary{
		{
			Kind:   "dynamic_dispatch",
			Reason: "Interface/closure dynamic dispatch and reflection are outside the supported static dependency graph.",
		},
		{
			Kind:   "handler_internal_business_logic",
			Reason: "Runtime behavioral changes inside handler bodies or external services are outside static DTO/import impact.",
		},
	}
}

// ComputeImpact computes static impact from CanonicalGraph edges without SSA or call-graph heuristics.
func ComputeImpact(graph CanonicalGraph, targetKind, targetID, entrypointFilter string) (ImpactResult, []Diagnostic) {
	res := ImpactResult{
		Target:             ImpactTarget{Kind: targetKind, ID: targetID},
		AffectedOperations: []AffectedOperation{},
		AffectedPackages:   []AffectedPackage{},
		UnknownBoundaries:  defaultUnknownBoundaries(),
		Complete:           false,
	}

	if targetID == "" {
		return res, []Diagnostic{impactDiag("GOORT-IMPACT-001", SeverityError, "Impact target ID must not be empty.", "Pass --target=<operation|package|type>:<id>.", ActionFix)}
	}

	switch targetKind {
	case "operation":
		return computeOperationImpact(graph, targetID, entrypointFilter, res)
	case "package":
		return computePackageImpact(graph, targetID, entrypointFilter, res)
	case "type":
		return computeTypeImpact(graph, targetID, entrypointFilter, res)
	default:
		return res, []Diagnostic{impactDiag("GOORT-IMPACT-001", SeverityError, fmt.Sprintf("Unsupported impact target kind %q (expected operation, package, or type).", targetKind), "Use --target=operation:<id>, --target=package:<pkgPath>, or --target=type:<pkg.Type>.", ActionFix)}
	}
}

func impactDiag(ruleID string, sev Severity, msg, rem string, action NextAction) Diagnostic {
	return Diagnostic{
		SchemaVersion: GraphVersion,
		RuleID:        ruleID,
		Severity:      sev,
		Axis:          "structure",
		Verdict:       VerdictUnknown,
		Evidence:      Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "static_impact_resolution"},
		Message:       msg,
		Remediation:   rem,
		NextAction:    action,
	}
}

func computeOperationImpact(graph CanonicalGraph, opID, entrypointFilter string, res ImpactResult) (ImpactResult, []Diagnostic) {
	var matches []StructureOperation
	for _, op := range graph.StructureOperations {
		if op.OperationID == opID && (entrypointFilter == "" || op.EntrypointID == entrypointFilter) {
			matches = append(matches, op)
		}
	}
	if len(matches) == 0 {
		return res, []Diagnostic{impactDiag("GOORT-IMPACT-002", SeverityError, fmt.Sprintf("Operation %q not found in graph.", opID), "Verify the operationId and optional --entrypoint filter using 'goort graph'.", ActionFix)}
	}
	if len(matches) > 1 && entrypointFilter == "" {
		eps := make([]string, 0, len(matches))
		for _, m := range matches {
			eps = append(eps, m.EntrypointID)
		}
		slices.Sort(eps)
		return res, []Diagnostic{impactDiag("GOORT-IMPACT-003", SeverityError, fmt.Sprintf("Operation %q is ambiguous across multiple entrypoints: %s.", opID, strings.Join(eps, ", ")), "Specify --entrypoint=<entrypointId> to disambiguate.", ActionFix)}
	}

	target := matches[0]
	depSet := make(map[string]bool, len(target.Dependencies))
	for _, d := range target.Dependencies {
		depSet[d] = true
	}

	seenOps := make(map[string]bool)
	for _, op := range graph.StructureOperations {
		key := op.EntrypointID + "|" + op.OperationID
		if op.EntrypointID == target.EntrypointID && op.OperationID == target.OperationID {
			seenOps[key] = true
			res.AffectedOperations = append(res.AffectedOperations, AffectedOperation{
				EntrypointID:   op.EntrypointID,
				OperationID:    op.OperationID,
				DependencyKind: "target_operation",
				Path:           []string{op.OperationID},
				Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "declared_operation_contract"},
			})
			continue
		}
		for _, d := range op.Dependencies {
			if depSet[d] && !seenOps[key] {
				seenOps[key] = true
				res.AffectedOperations = append(res.AffectedOperations, AffectedOperation{
					EntrypointID:   op.EntrypointID,
					OperationID:    op.OperationID,
					DependencyKind: "shared_dto_type",
					Path:           []string{target.OperationID, d, op.OperationID},
					Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "declared_dto_type_graph"},
				})
				break
			}
		}
	}

	pkgSeen := make(map[string]bool)
	if hPkg := symbolPkgPath(target.HandlerSymbol); hPkg != "" {
		pkgSeen[hPkg] = true
		res.AffectedPackages = append(res.AffectedPackages, AffectedPackage{
			PkgPath:        hPkg,
			DependencyKind: "handler_package",
			Path:           []string{target.OperationID, hPkg},
		})
	}
	for _, d := range target.Dependencies {
		if tPkg := typePkgPath(d); tPkg != "" && !pkgSeen[tPkg] {
			pkgSeen[tPkg] = true
			res.AffectedPackages = append(res.AffectedPackages, AffectedPackage{
				PkgPath:        tPkg,
				DependencyKind: "dto_type_package",
				Path:           []string{target.OperationID, d, tPkg},
			})
		}
	}

	sortImpactResult(&res)
	return res, nil
}

func computePackageImpact(graph CanonicalGraph, pkgPath, entrypointFilter string, res ImpactResult) (ImpactResult, []Diagnostic) {
	knownPkg := false
	revImports := make(map[string][]string)
	for _, p := range graph.Packages {
		if p.PkgPath == pkgPath {
			knownPkg = true
		}
		for _, imp := range p.Imports {
			revImports[imp] = append(revImports[imp], p.PkgPath)
		}
	}
	if !knownPkg {
		return res, []Diagnostic{impactDiag("GOORT-IMPACT-002", SeverityError, fmt.Sprintf("Package %q not found in analyzed graph.", pkgPath), "Check the full Go package import path with 'goort graph --projection=structure'.", ActionFix)}
	}

	// Cycle-safe BFS over reverse imports.
	pkgPaths := map[string][]string{pkgPath: {pkgPath}}
	queue := []string{pkgPath}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, importer := range revImports[cur] {
			if _, seen := pkgPaths[importer]; !seen {
				nextPath := append(slices.Clone(pkgPaths[cur]), importer)
				pkgPaths[importer] = nextPath
				queue = append(queue, importer)
			}
		}
	}

	for p, path := range pkgPaths {
		kind := "transitive_importer"
		if p == pkgPath {
			kind = "target_package"
		} else if len(path) == 2 {
			kind = "direct_importer"
		}
		res.AffectedPackages = append(res.AffectedPackages, AffectedPackage{
			PkgPath:        p,
			DependencyKind: kind,
			Path:           path,
		})
	}

	// Find operations whose handler or DTO types reside in any affected package.
	for _, op := range graph.StructureOperations {
		if entrypointFilter != "" && op.EntrypointID != entrypointFilter {
			continue
		}
		if hPkg := symbolPkgPath(op.HandlerSymbol); hPkg != "" {
			if path, ok := pkgPaths[hPkg]; ok {
				res.AffectedOperations = append(res.AffectedOperations, AffectedOperation{
					EntrypointID:   op.EntrypointID,
					OperationID:    op.OperationID,
					DependencyKind: "handler_package",
					Path:           append(slices.Clone(path), op.OperationID),
					Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "package_import_and_handler_graph"},
				})
				continue
			}
		}
		for _, d := range op.Dependencies {
			if tPkg := typePkgPath(d); tPkg != "" {
				if path, ok := pkgPaths[tPkg]; ok {
					res.AffectedOperations = append(res.AffectedOperations, AffectedOperation{
						EntrypointID:   op.EntrypointID,
						OperationID:    op.OperationID,
						DependencyKind: "dto_package_dependency",
						Path:           append(slices.Clone(path), d, op.OperationID),
						Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "declared_dto_type_graph"},
					})
					break
				}
			}
		}
	}

	sortImpactResult(&res)
	return res, nil
}

func computeTypeImpact(graph CanonicalGraph, typeID, entrypointFilter string, res ImpactResult) (ImpactResult, []Diagnostic) {
	tPkg := typePkgPath(typeID)
	knownPkg := false
	for _, p := range graph.Packages {
		if p.PkgPath == tPkg {
			knownPkg = true
			break
		}
	}

	matchedOp := false
	for _, op := range graph.StructureOperations {
		if entrypointFilter != "" && op.EntrypointID != entrypointFilter {
			continue
		}
		if slices.Contains(op.Dependencies, typeID) {
			matchedOp = true
			res.AffectedOperations = append(res.AffectedOperations, AffectedOperation{
				EntrypointID:   op.EntrypointID,
				OperationID:    op.OperationID,
				DependencyKind: "dto_type_schema",
				Path:           []string{typeID, op.OperationID},
				Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "declared_dto_type_graph"},
			})
		}
	}

	if !matchedOp && !knownPkg {
		return res, []Diagnostic{impactDiag("GOORT-IMPACT-002", SeverityError, fmt.Sprintf("Type %q was not found in analyzed operations or packages.", typeID), "Use a fully qualified type name '<pkgPath>.<TypeName>' visible in 'goort graph --projection=structure'.", ActionFix)}
	}

	if knownPkg {
		pkgRes, _ := computePackageImpact(graph, tPkg, entrypointFilter, ImpactResult{})
		res.AffectedPackages = pkgRes.AffectedPackages
	}

	sortImpactResult(&res)
	return res, nil
}

func symbolPkgPath(sym string) string {
	// Format: <pkgPath>.<FuncName> or <pkgPath>.funcN
	lastSlash := strings.LastIndex(sym, "/")
	rest := sym
	if lastSlash >= 0 {
		rest = sym[lastSlash+1:]
	}
	dotIdx := strings.Index(rest, ".")
	if dotIdx < 0 {
		return ""
	}
	if lastSlash >= 0 {
		return sym[:lastSlash+1+dotIdx]
	}
	return sym[:dotIdx]
}

func typePkgPath(typeID string) string {
	return symbolPkgPath(typeID)
}

func sortImpactResult(res *ImpactResult) {
	slices.SortFunc(res.AffectedOperations, func(a, b AffectedOperation) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		return strings.Compare(a.DependencyKind, b.DependencyKind)
	})
	slices.SortFunc(res.AffectedPackages, func(a, b AffectedPackage) int {
		return strings.Compare(a.PkgPath, b.PkgPath)
	})
}
