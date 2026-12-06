package agc

import (
	"fmt"
	"go/ast"
	"go/types"
	"net/http"
	"slices"
	"time"

	"github.com/ShumaKitayama/goort/internal/schema"
)

type optionsOverrides struct {
	AppID                    string
	TrustedOrigins           []string
	TrustedOriginsStatic     bool
	GlobalConcurrency        *int
	GlobalConcurrencyDynamic bool
	ReadConcurrency          *int
	ReadConcurrencyDynamic   bool
	WriteConcurrency         *int
	WriteConcurrencyDynamic  bool
	MaxConcurrency           *int
	MaxConcurrencyDynamic    bool
	DeadlineNs               *int64
	DeadlineDynamic          bool
	MaxBodyBytes             *int64
	MaxBodyBytesDynamic      bool
	MaxResponseBytes         *int64
	MaxResponseBytesDynamic  bool
}

type entrypointResolved struct {
	ID            string
	ExplicitAppID bool
	Overrides     optionsOverrides
}

type funcEntry struct {
	pkg  *LoadedPackage
	decl *ast.FuncDecl
}

type analyzerState struct {
	rootDir        string
	pkgs           []*LoadedPackage
	funcMap        map[*types.Func]funcEntry
	diags          []Diagnostic
	hasMandUnknown bool
}

// Analyze loads packages via FreshPackagesLoader and produces the CanonicalGraph + 3 projections.
func Analyze(dir string, patterns []string, buildFlags []string) AnalysisResult {
	return AnalyzeWithLoader(FreshPackagesLoader{}, dir, patterns, buildFlags)
}

// AnalyzeWithLoader runs AGC over packages provided by the given Loader without executing target code.
func AnalyzeWithLoader(loader Loader, dir string, patterns []string, buildFlags []string) AnalysisResult {
	pkgs, err := loader.Load(dir, patterns, buildFlags)
	if err != nil {
		return AnalysisResult{LoadErr: err}
	}

	st := &analyzerState{
		rootDir: dir,
		pkgs:    pkgs,
		funcMap: make(map[*types.Func]funcEntry),
	}
	st.indexFunctions()

	graph := CanonicalGraph{
		GraphVersion:    GraphVersion,
		SchemaIRVersion: SchemaIRVersion,
		BuildIdentity: BuildIdentity{
			Patterns:   slices.Clone(patterns),
			BuildFlags: slices.Clone(buildFlags),
		},
		RuntimeRegistryParity: ParityRecord{Status: "NOT_RUN"},
	}

	// Collect package import graph and check GOORT-PRIV-003.
	for _, pkg := range pkgs {
		imps := make([]string, 0, len(pkg.Imports))
		for impPath := range pkg.Imports {
			imps = append(imps, impPath)
		}
		slices.Sort(imps)
		graph.Packages = append(graph.Packages, PackageNode{
			PkgPath: pkg.PkgPath,
			Imports: imps,
		})
		st.diags = append(st.diags, checkPackageUnsafeWithSensitive(dir, pkg)...)
	}

	// Find all goort.New(...) calls and builder calls across loaded packages.
	type builderSite struct {
		pkg  *LoadedPackage
		call *ast.CallExpr
		bi   builderInfo
		name string
		id   *ast.Ident
	}
	allBuilders := make(map[*ast.CallExpr]builderSite)
	reachableBuilders := make(map[*ast.CallExpr]bool)
	seenEntrypoints := make(map[string]bool)

	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if bi, name, fnIdent, isB := matchBuilderCall(pkg, call); isB {
					allBuilders[call] = builderSite{pkg: pkg, call: call, bi: bi, name: name, id: fnIdent}
				}
				return true
			})
		}
	}

	// Discover goort.New calls inside every function declaration.
	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fnDecl, ok := decl.(*ast.FuncDecl)
				if !ok || fnDecl.Body == nil {
					continue
				}
				var newCalls []*ast.CallExpr
				ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					if isGoortNewCall(pkg, call) {
						newCalls = append(newCalls, call)
					}
					return true
				})
				if len(newCalls) == 0 {
					continue
				}
				if len(newCalls) > 1 {
					for _, c := range newCalls[1:] {
						st.addDiag(Diagnostic{
							SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
							Verdict:        VerdictViolated,
							Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "entrypoint_resolution"},
							SourceLocation: makeSourceLocation(dir, pkg.Fset, c.Pos()),
							Message:        "Multiple goort.New calls inside the same function are not allowed in canonical syntax.",
							Remediation:    "Split each goort.New entrypoint into its own dedicated function.", NextAction: ActionFix,
						})
					}
					continue
				}

				newCall := newCalls[0]
				ep, ok := st.resolveEntrypoint(pkg, fnDecl, newCall)
				if !ok {
					continue
				}
				if seenEntrypoints[ep.ID] {
					st.addDiag(Diagnostic{
						SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-002", Severity: SeverityError, Axis: "structure",
						EntrypointID: ep.ID, Verdict: VerdictViolated,
						Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "entrypoint_uniqueness"},
						SourceLocation: makeSourceLocation(dir, pkg.Fset, newCall.Pos()),
						Message:        fmt.Sprintf("Duplicate entrypointId %q.", ep.ID),
						Remediation:    "Assign a unique Options.AppID to each goort.New entrypoint.", NextAction: ActionFix,
					})
					continue
				}
				seenEntrypoints[ep.ID] = true

				globalConc := ep.Overrides.GlobalConcurrency
				if globalConc == nil {
					// DefaultGlobalConcurrency = 48 when not dynamically overridden
					// (if dynamically overridden, parseOptions sets GlobalConcurrency = nil and TrustedOriginsStatic/dynamic flag).
				}

				csrfContract := CSRFContract{
					Mechanism: "net_http_cross_origin_protection",
					Preconditions: []string{
						"https_or_trusted_tls_termination",
						"accurate_host_header_from_reverse_proxy",
						"browser_sec_fetch_site_or_origin_header",
					},
					Scope: "goort_app_boundary_only",
				}
				if ep.Overrides.TrustedOriginsStatic {
					origins := slices.Clone(ep.Overrides.TrustedOrigins)
					slices.Sort(origins)
					if origins == nil {
						origins = []string{}
					}
					csrfContract.TrustedOrigins = origins
					if len(origins) == 0 {
						csrfContract.TrustedOriginsState = "STATIC_EMPTY"
					} else {
						csrfContract.TrustedOriginsState = "STATIC_NON_EMPTY"
					}
				} else {
					csrfContract.TrustedOriginsState = "UNKNOWN"
					st.addDiag(Diagnostic{
						SchemaVersion: GraphVersion, RuleID: "GOORT-SEC-003", Severity: SeverityWarn, Axis: "security",
						EntrypointID: ep.ID, Verdict: VerdictUnknown,
						Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "csrf_trusted_origins"},
						SourceLocation: makeSourceLocation(dir, pkg.Fset, newCall.Pos()),
						Message:        "Options.TrustedOrigins is dynamic and cannot be statically verified.",
						Remediation:    "Declare Options.TrustedOrigins using a static []string literal of constant strings.",
						NextAction:     ActionEscalateToHuman,
					})
				}

				graph.ContractEntrypoints = append(graph.ContractEntrypoints, ContractEntrypoint{
					EntrypointID:      ep.ID,
					GlobalConcurrency: globalConc,
					CSRFContract:      csrfContract,
				})
				graph.StructureEntrypoints = append(graph.StructureEntrypoints, StructureEntrypoint{
					EntrypointID:   ep.ID,
					ExplicitAppID:  ep.ExplicitAppID,
					PackagePath:    pkg.PkgPath,
					FuncName:       fnDecl.Name.Name,
					SourceLocation: makeSourceLocation(dir, pkg.Fset, newCall.Pos()),
				})

				// Resolve route arguments (args[1:])
				routeCalls := st.resolveRouteArgs(pkg, newCall.Args[1:], ep.ID)
				seenOpIDs := make(map[string]bool)
				seenMethodPath := make(map[string]bool)

				for _, rc := range routeCalls {
					reachableBuilders[rc.call] = true
					cop, sop, ok := st.extractOperation(rc.pkg, rc.call, rc.bi, rc.name, rc.id, ep)
					if !ok {
						continue
					}
					if seenOpIDs[cop.OperationID] {
						st.addDiag(Diagnostic{
							SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-002", Severity: SeverityError, Axis: "structure",
							EntrypointID: ep.ID, OperationID: cop.OperationID, Verdict: VerdictViolated,
							Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "operation_uniqueness"},
							SourceLocation: sop.SourceLocation,
							Message:        fmt.Sprintf("Duplicate operationId %q within entrypoint %q.", cop.OperationID, ep.ID),
							Remediation:    "Ensure each route in an App has a unique Spec.ID.", NextAction: ActionFix,
						})
						continue
					}
					mpKey := cop.Method + " " + cop.RoutePattern
					if seenMethodPath[mpKey] {
						st.addDiag(Diagnostic{
							SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-002", Severity: SeverityError, Axis: "structure",
							EntrypointID: ep.ID, OperationID: cop.OperationID, Verdict: VerdictViolated,
							Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_pattern_uniqueness"},
							SourceLocation: sop.SourceLocation,
							Message:        fmt.Sprintf("Conflicting route %q within entrypoint %q.", mpKey, ep.ID),
							Remediation:    "Use distinct Method + Path combinations within an App.", NextAction: ActionFix,
						})
						continue
					}
					seenOpIDs[cop.OperationID] = true
					seenMethodPath[mpKey] = true

					graph.ContractOperations = append(graph.ContractOperations, cop)
					graph.StructureOperations = append(graph.StructureOperations, sop)
				}
			}
		}
	}

	// Report orphan routes (builder calls not reachable from any goort.New).
	for call, site := range allBuilders {
		if reachableBuilders[call] {
			continue
		}
		var opID string
		if len(call.Args) >= 1 {
			if specLit, ok := unwrapParens(call.Args[0]).(*ast.CompositeLit); ok {
				for _, elt := range specLit.Elts {
					if kv, ok := elt.(*ast.KeyValueExpr); ok {
						if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "ID" {
							opID, _ = evalStringConst(site.pkg, kv.Value)
						}
					}
				}
			}
		}
		loc := makeSourceLocation(dir, site.pkg.Fset, call.Pos())
		graph.OrphanRoutes = append(graph.OrphanRoutes, OrphanRoute{
			Builder:        site.name,
			OperationID:    opID,
			SourceLocation: loc,
		})
		st.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AUTH-002", Severity: SeverityWarn, Axis: "security",
			OperationID: opID, Verdict: VerdictUnknown,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "entrypoint_reachability"},
			SourceLocation: loc,
			Message:        "Route declaration is not statically reachable from any goort.New entrypoint.",
			Remediation:    "Register this route in a goort.New entrypoint or remove dead route code.", NextAction: ActionFix,
		})
	}

	// Populate explicit Evidence Projection items reflecting P0c-1 static boundaries.
	graph.EvidenceItems = []EvidenceItem{
		{
			Subject:  "business_authorization",
			Verdict:  VerdictUnknown,
			Evidence: Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "boundary_declaration_only"},
			Note:     "Handler-internal business authorization is outside static AGC proof.",
		},
		{
			Subject:  "csrf_boundary",
			Verdict:  VerdictSatisfied,
			Evidence: Evidence{Kind: EvidenceStatic, Enforcement: EnforcementEnforced, Coverage: "goort_app_boundary_only"},
			Note:     "Enforced by net/http.CrossOriginProtection subject to HTTPS/Host/Fetch-Metadata preconditions.",
		},
		{
			Subject:  "observer_overload_resilience",
			Verdict:  VerdictUnknown,
			Evidence: Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "boundary_declaration_only"},
		},
		{
			Subject:  "runtime_cancellation_preemption",
			Verdict:  VerdictUnknown,
			Evidence: Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "cooperative_context_only"},
		},
		{
			Subject:  "sensitive_memory_dump",
			Verdict:  VerdictUnknown,
			Evidence: Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "formatter_slog_json_sinks_only"},
		},
	}

	graph.Diagnostics = st.diags
	cp, sp, ep := graph.Finalize()
	return AnalysisResult{
		Graph:               graph,
		Contract:            cp,
		Structure:           sp,
		Evidence:            ep,
		HasMandatoryUnknown: st.hasMandUnknown,
	}
}

func (st *analyzerState) indexFunctions() {
	for _, pkg := range st.pkgs {
		if pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				fnDecl, ok := decl.(*ast.FuncDecl)
				if !ok || fnDecl.Name == nil {
					continue
				}
				if obj, ok := pkg.TypesInfo.Defs[fnDecl.Name].(*types.Func); ok {
					st.funcMap[obj] = funcEntry{pkg: pkg, decl: fnDecl}
				}
			}
		}
	}
}

func (st *analyzerState) findFuncDecl(fn *types.Func) (*LoadedPackage, *ast.FuncDecl) {
	if fe, ok := st.funcMap[fn]; ok {
		return fe.pkg, fe.decl
	}
	return nil, nil
}

func (st *analyzerState) addDiag(d Diagnostic) {
	st.diags = append(st.diags, d)
}

func isGoortNewCall(pkg *LoadedPackage, call *ast.CallExpr) bool {
	if pkg.TypesInfo == nil {
		return false
	}
	ident := calledIdent(call.Fun)
	if ident == nil {
		return false
	}
	fn, ok := pkg.TypesInfo.Uses[ident].(*types.Func)
	return ok && fn.Pkg() != nil && fn.Pkg().Path() == goortPkgPath && fn.Name() == "New"
}

func (st *analyzerState) resolveEntrypoint(pkg *LoadedPackage, fnDecl *ast.FuncDecl, newCall *ast.CallExpr) (entrypointResolved, bool) {
	var ep entrypointResolved
	ep.ID = pkg.PkgPath + "." + fnDecl.Name.Name
	ep.Overrides.TrustedOriginsStatic = true
	defaultGlobal := 48
	ep.Overrides.GlobalConcurrency = &defaultGlobal

	if len(newCall.Args) < 2 {
		st.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "entrypoint_resolution"},
			SourceLocation: makeSourceLocation(st.rootDir, pkg.Fset, newCall.Pos()),
			Message:        "goort.New requires Options and at least one Route.",
			Remediation:    "Provide Options and static Route arguments.", NextAction: ActionFix,
		})
		return ep, false
	}

	optArg := unwrapParens(newCall.Args[0])
	optLit, ok := optArg.(*ast.CompositeLit)
	if !ok {
		// Check if it's an identifier referencing a package-level var/const or unknown
		ep.Overrides.TrustedOriginsStatic = false
		ep.Overrides.GlobalConcurrency = nil
		ep.Overrides.GlobalConcurrencyDynamic = true
		ep.Overrides.ReadConcurrencyDynamic = true
		ep.Overrides.WriteConcurrencyDynamic = true
		ep.Overrides.MaxConcurrencyDynamic = true
		ep.Overrides.DeadlineDynamic = true
		ep.Overrides.MaxBodyBytesDynamic = true
		ep.Overrides.MaxResponseBytesDynamic = true
		return ep, true
	}

	for _, elt := range optLit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		k, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch k.Name {
		case "AppID":
			v, ok := evalStringConst(pkg, kv.Value)
			if !ok {
				st.addDiag(Diagnostic{
					SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
					EntrypointID: ep.ID, Verdict: VerdictViolated,
					Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "entrypoint_id"},
					SourceLocation: makeSourceLocation(st.rootDir, pkg.Fset, kv.Value.Pos()),
					Message:        "Options.AppID must be a compile-time string constant.",
					Remediation:    "Use a string constant for Options.AppID.", NextAction: ActionFix,
				})
				return ep, false
			}
			if v != "" {
				ep.ID = v
				ep.ExplicitAppID = true
			}
		case "TrustedOrigins":
			sl, ok := unwrapParens(kv.Value).(*ast.CompositeLit)
			if !ok {
				ep.Overrides.TrustedOriginsStatic = false
				continue
			}
			var origins []string
			allConst := true
			for _, item := range sl.Elts {
				s, ok := evalStringConst(pkg, item)
				if !ok {
					allConst = false
					break
				}
				origins = append(origins, s)
			}
			if !allConst {
				ep.Overrides.TrustedOriginsStatic = false
			} else {
				csrfChecker := http.NewCrossOriginProtection()
				for _, orig := range origins {
					if err := csrfChecker.AddTrustedOrigin(orig); err != nil {
						st.addDiag(Diagnostic{
							SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "security",
							EntrypointID: ep.ID, Verdict: VerdictViolated,
							Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "csrf_trusted_origins"},
							SourceLocation: makeSourceLocation(st.rootDir, pkg.Fset, kv.Value.Pos()),
							Message:        fmt.Sprintf("Invalid static Options.TrustedOrigins entry %q: %v", orig, err),
							Remediation:    "Use valid scheme://host[:port] origins accepted by net/http.CrossOriginProtection.",
							NextAction:     ActionFix,
						})
					}
				}
				ep.Overrides.TrustedOrigins = origins
			}
		case "MaxGlobalConcurrency":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.MaxGlobalConcurrency")
				} else if n > 0 {
					v := int(n)
					ep.Overrides.GlobalConcurrency = &v
				}
			} else {
				ep.Overrides.GlobalConcurrency = nil
				ep.Overrides.GlobalConcurrencyDynamic = true
			}
		case "MaxReadConcurrency":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.MaxReadConcurrency")
				} else if n > 0 {
					v := int(n)
					ep.Overrides.ReadConcurrency = &v
				}
			} else {
				ep.Overrides.ReadConcurrencyDynamic = true
			}
		case "MaxWriteConcurrency":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.MaxWriteConcurrency")
				} else if n > 0 {
					v := int(n)
					ep.Overrides.WriteConcurrency = &v
				}
			} else {
				ep.Overrides.WriteConcurrencyDynamic = true
			}
		case "MaxConcurrency":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.MaxConcurrency")
				} else if n > 0 {
					v := int(n)
					ep.Overrides.MaxConcurrency = &v
				}
			} else {
				ep.Overrides.MaxConcurrencyDynamic = true
			}
		case "Deadline":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.Deadline")
				} else if n > 0 {
					ns := n
					ep.Overrides.DeadlineNs = &ns
				}
			} else {
				ep.Overrides.DeadlineDynamic = true
			}
		case "MaxBodyBytes":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.MaxBodyBytes")
				} else if n > 0 {
					ep.Overrides.MaxBodyBytes = &n
				}
			} else {
				ep.Overrides.MaxBodyBytesDynamic = true
			}
		case "MaxResponseBytes":
			if n, ok := evalIntConst(pkg, kv.Value); ok {
				if n < 0 {
					st.addNegativeSREDiag(pkg, kv.Value, ep.ID, "Options.MaxResponseBytes")
				} else if n > 0 {
					ep.Overrides.MaxResponseBytes = &n
				}
			} else {
				ep.Overrides.MaxResponseBytesDynamic = true
			}
		}
	}

	return ep, true
}

type resolvedCall struct {
	pkg  *LoadedPackage
	call *ast.CallExpr
	bi   builderInfo
	name string
	id   *ast.Ident
}

func (st *analyzerState) resolveRouteArgs(pkg *LoadedPackage, args []ast.Expr, epID string) []resolvedCall {
	var out []resolvedCall
	for _, arg := range args {
		arg = unwrapParens(arg)
		switch e := arg.(type) {
		case *ast.CallExpr:
			if bi, name, fnIdent, ok := matchBuilderCall(pkg, e); ok {
				out = append(out, resolvedCall{pkg: pkg, call: e, bi: bi, name: name, id: fnIdent})
				continue
			}
			// Could be a canonical Routes(...) []goort.Route function call when combined with "..."
			out = append(out, st.resolveRouteSliceCall(pkg, e, epID)...)
		case *ast.CompositeLit:
			for _, elt := range e.Elts {
				if c, ok := unwrapParens(elt).(*ast.CallExpr); ok {
					if bi, name, fnIdent, isB := matchBuilderCall(pkg, c); isB {
						out = append(out, resolvedCall{pkg: pkg, call: c, bi: bi, name: name, id: fnIdent})
						continue
					}
				}
				st.addDynamicRouteDiag(pkg, elt, epID, "Non-canonical element inside []goort.Route literal.")
			}
		default:
			st.addDynamicRouteDiag(pkg, arg, epID, "Dynamic or non-canonical route expression passed to goort.New.")
		}
	}
	return out
}

func (st *analyzerState) resolveRouteSliceCall(pkg *LoadedPackage, call *ast.CallExpr, epID string) []resolvedCall {
	ident := calledIdent(call.Fun)
	if ident == nil || pkg.TypesInfo == nil {
		st.addDynamicRouteDiag(pkg, call, epID, "Unresolvable route slice call.")
		return nil
	}
	fnObj, ok := pkg.TypesInfo.Uses[ident].(*types.Func)
	if !ok {
		st.addDynamicRouteDiag(pkg, call, epID, "Dynamic function call for []goort.Route.")
		return nil
	}
	targetPkg, fnDecl := st.findFuncDecl(fnObj)
	if targetPkg == nil || fnDecl == nil || fnDecl.Body == nil {
		st.addDynamicRouteDiag(pkg, call, epID, "External or unresolvable []goort.Route provider function.")
		return nil
	}

	// Ensure body contains no if/switch/for/append and has a single static slice literal return.
	var hasControlFlow bool
	var returns []*ast.ReturnStmt
	ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.IfStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.ForStmt, *ast.RangeStmt:
			hasControlFlow = true
			return false
		case *ast.CallExpr:
			if id, ok := s.Fun.(*ast.Ident); ok && id.Name == "append" {
				hasControlFlow = true
				return false
			}
		case *ast.ReturnStmt:
			returns = append(returns, s)
		}
		return true
	})

	if hasControlFlow || len(returns) != 1 || len(returns[0].Results) != 1 {
		st.addDynamicRouteDiag(targetPkg, fnDecl, epID, "Routes provider function must return a single static goort.Route or []goort.Route literal without control flow or append.")
		return nil
	}
	retExpr := unwrapParens(returns[0].Results[0])
	if singleCall, ok := retExpr.(*ast.CallExpr); ok {
		if bi, name, fnIdent, isB := matchBuilderCall(targetPkg, singleCall); isB {
			return []resolvedCall{{pkg: targetPkg, call: singleCall, bi: bi, name: name, id: fnIdent}}
		}
	}
	lit, ok := retExpr.(*ast.CompositeLit)
	if !ok {
		st.addDynamicRouteDiag(targetPkg, returns[0], epID, "Routes provider must return a slice literal or direct builder call.")
		return nil
	}
	var out []resolvedCall
	for _, elt := range lit.Elts {
		c, ok := unwrapParens(elt).(*ast.CallExpr)
		if !ok {
			st.addDynamicRouteDiag(targetPkg, elt, epID, "Routes slice literal must contain direct builder calls.")
			continue
		}
		bi, name, fnIdent, isB := matchBuilderCall(targetPkg, c)
		if !isB {
			st.addDynamicRouteDiag(targetPkg, c, epID, "Routes slice literal element is not a canonical GOort route builder.")
			continue
		}
		out = append(out, resolvedCall{pkg: targetPkg, call: c, bi: bi, name: name, id: fnIdent})
	}
	return out
}

func (st *analyzerState) addDynamicRouteDiag(pkg *LoadedPackage, node ast.Node, epID, msg string) {
	st.addDiag(Diagnostic{
		SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
		EntrypointID: epID, Verdict: VerdictViolated,
		Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_slice_resolution"},
		SourceLocation: makeSourceLocation(st.rootDir, pkg.Fset, node.Pos()),
		Message:        msg,
		Remediation:    "Use static []goort.Route slice literals and direct canonical builders.",
		NextAction:     ActionFix,
	})
}

func (st *analyzerState) addNegativeSREDiag(pkg *LoadedPackage, node ast.Node, epID, field string) {
	st.addDiag(Diagnostic{
		SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "reliability",
		EntrypointID: epID, Verdict: VerdictViolated,
		Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "sre_options"},
		SourceLocation: makeSourceLocation(st.rootDir, pkg.Fset, node.Pos()),
		Message:        fmt.Sprintf("%s must not be negative (goort.New rejects negative SRE limits).", field),
		Remediation:    "Use 0 (default) or a positive constant value.",
		NextAction:     ActionFix,
	})
}

func resolveEffectiveLimits(method, profile string, ov optionsOverrides) LimitsContract {
	var sreOpts schema.SREOptions
	if ov.GlobalConcurrency != nil {
		sreOpts.MaxGlobalConcurrency = *ov.GlobalConcurrency
	}
	if ov.ReadConcurrency != nil {
		sreOpts.MaxReadConcurrency = *ov.ReadConcurrency
	}
	if ov.WriteConcurrency != nil {
		sreOpts.MaxWriteConcurrency = *ov.WriteConcurrency
	}
	if ov.MaxConcurrency != nil {
		sreOpts.MaxConcurrency = *ov.MaxConcurrency
	}
	if ov.DeadlineNs != nil {
		sreOpts.Deadline = time.Duration(*ov.DeadlineNs)
	}
	if ov.MaxBodyBytes != nil {
		sreOpts.MaxBodyBytes = *ov.MaxBodyBytes
	}
	if ov.MaxResponseBytes != nil {
		sreOpts.MaxResponseBytes = *ov.MaxResponseBytes
	}

	resolved, err := schema.ResolveEffectiveLimits(sreOpts, profile, method)
	if err != nil {
		return LimitsContract{}
	}

	dlMs := resolved.DeadlineMs
	dlNs := resolved.DeadlineNs
	body := resolved.MaxBodyBytes
	resp := resolved.MaxResponseBytes
	profConc := resolved.MaxProfileConcurrency

	out := LimitsContract{
		DeadlineMs:            &dlMs,
		DeadlineNs:            &dlNs,
		MaxBodyBytes:          &body,
		MaxResponseBytes:      &resp,
		MaxProfileConcurrency: &profConc,
		MaxGlobalConcurrency:  ov.GlobalConcurrency,
	}
	if ov.DeadlineDynamic {
		out.DeadlineMs = nil
		out.DeadlineNs = nil
	}
	if ov.MaxBodyBytesDynamic && method != "GET" && method != "HEAD" && resolved.Profile != schema.ProfileInteractiveRead {
		out.MaxBodyBytes = nil
	}
	if ov.MaxResponseBytesDynamic {
		out.MaxResponseBytes = nil
	}
	if ov.MaxConcurrencyDynamic ||
		(resolved.Profile == schema.ProfileInteractiveRead && ov.ReadConcurrencyDynamic && ov.MaxConcurrency == nil) ||
		(resolved.Profile == schema.ProfileInteractiveWrite && ov.WriteConcurrencyDynamic && ov.MaxConcurrency == nil) {
		out.MaxProfileConcurrency = nil
	}
	if ov.GlobalConcurrencyDynamic {
		out.MaxGlobalConcurrency = nil
	}
	return out
}
