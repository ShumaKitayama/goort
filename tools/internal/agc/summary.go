package agc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

const SummaryVersion = "goort.agc.summary/v1"

// PackageSummary is the normalized, JSON-serializable per-package IR for incremental AGC.
// It contains zero AST nodes, types.Type values, reflect.Value, pointers to compiler state, or secrets.
type PackageSummary struct {
	SummaryVersion string                  `json:"summaryVersion"`
	PkgPath        string                  `json:"pkgPath"`
	Imports        []string                `json:"imports,omitempty"`
	ExportDigest   string                  `json:"exportDigest"`
	SummaryDigest  string                  `json:"summaryDigest,omitempty"`
	Builders       []BuilderSummary        `json:"builders,omitempty"`
	RouteProviders []RouteProviderSummary  `json:"routeProviders,omitempty"`
	Entrypoints    []EntrypointSummary     `json:"entrypoints,omitempty"`
	Diagnostics    []Diagnostic            `json:"diagnostics,omitempty"`
}

// BuilderSummary captures a single canonical goort route builder call within a package.
type BuilderSummary struct {
	Key            string             `json:"key"`
	BuilderName    string             `json:"builderName"`
	Profile        string             `json:"profile"`
	SourceLocation SourceLocation     `json:"sourceLocation"`
	ContractOp     ContractOperation  `json:"contractOp"`
	StructureOp    StructureOperation `json:"structureOp"`
	Diagnostics    []Diagnostic       `json:"diagnostics,omitempty"`
	Valid          bool               `json:"valid"`
}

// RouteProviderSummary captures a function returning goort.Route or []goort.Route.
type RouteProviderSummary struct {
	FuncName    string       `json:"funcName"`
	BuilderKeys []string     `json:"builderKeys,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// RouteArgRef captures one argument in goort.New(opts, args...).
type RouteArgRef struct {
	Kind        string       `json:"kind"` // "builder", "provider", "diag"
	BuilderKeys []string     `json:"builderKeys,omitempty"`
	ProviderPkg string       `json:"providerPkg,omitempty"`
	ProviderFn  string       `json:"providerFn,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics,omitempty"`
}

// OptionsSummary is the JSON-serializable form of optionsOverrides.
type OptionsSummary struct {
	AppID                    string   `json:"appId,omitempty"`
	TrustedOrigins           []string `json:"trustedOrigins,omitempty"`
	TrustedOriginsStatic     bool     `json:"trustedOriginsStatic"`
	GlobalConcurrency        *int     `json:"globalConcurrency,omitzero"`
	GlobalConcurrencyDynamic bool     `json:"globalConcurrencyDynamic,omitzero"`
	ReadConcurrency          *int     `json:"readConcurrency,omitzero"`
	ReadConcurrencyDynamic   bool     `json:"readConcurrencyDynamic,omitzero"`
	WriteConcurrency         *int     `json:"writeConcurrency,omitzero"`
	WriteConcurrencyDynamic  bool     `json:"writeConcurrencyDynamic,omitzero"`
	MaxConcurrency           *int     `json:"maxConcurrency,omitzero"`
	MaxConcurrencyDynamic    bool     `json:"maxConcurrencyDynamic,omitzero"`
	DeadlineNs               *int64   `json:"deadlineNs,omitzero"`
	DeadlineDynamic          bool     `json:"deadlineDynamic,omitzero"`
	MaxBodyBytes             *int64   `json:"maxBodyBytes,omitzero"`
	MaxBodyBytesDynamic      bool     `json:"maxBodyBytesDynamic,omitzero"`
	MaxResponseBytes         *int64   `json:"maxResponseBytes,omitzero"`
	MaxResponseBytesDynamic  bool     `json:"maxResponseBytesDynamic,omitzero"`
}

// EntrypointSummary captures a single goort.New(...) call within a function declaration.
type EntrypointSummary struct {
	EntrypointID   string         `json:"entrypointId"`
	ExplicitAppID  bool           `json:"explicitAppId,omitzero"`
	PackagePath    string         `json:"packagePath"`
	FuncName       string         `json:"funcName"`
	SourceLocation SourceLocation `json:"sourceLocation"`
	Overrides      OptionsSummary `json:"overrides"`
	CSRFContract   CSRFContract   `json:"csrfContract"`
	RouteRefs      []RouteArgRef  `json:"routeRefs,omitempty"`
}

func builderKey(loc SourceLocation) string {
	return fmt.Sprintf("%s:%d:%d", loc.File, loc.Line, loc.Column)
}

func toOptionsSummary(ov optionsOverrides) OptionsSummary {
	return OptionsSummary{
		AppID:                    ov.AppID,
		TrustedOrigins:           slices.Clone(ov.TrustedOrigins),
		TrustedOriginsStatic:     ov.TrustedOriginsStatic,
		GlobalConcurrency:        ov.GlobalConcurrency,
		GlobalConcurrencyDynamic: ov.GlobalConcurrencyDynamic,
		ReadConcurrency:          ov.ReadConcurrency,
		ReadConcurrencyDynamic:   ov.ReadConcurrencyDynamic,
		WriteConcurrency:         ov.WriteConcurrency,
		WriteConcurrencyDynamic:  ov.WriteConcurrencyDynamic,
		MaxConcurrency:           ov.MaxConcurrency,
		MaxConcurrencyDynamic:    ov.MaxConcurrencyDynamic,
		DeadlineNs:               ov.DeadlineNs,
		DeadlineDynamic:          ov.DeadlineDynamic,
		MaxBodyBytes:             ov.MaxBodyBytes,
		MaxBodyBytesDynamic:      ov.MaxBodyBytesDynamic,
		MaxResponseBytes:         ov.MaxResponseBytes,
		MaxResponseBytesDynamic:  ov.MaxResponseBytesDynamic,
	}
}

func fromOptionsSummary(os OptionsSummary) optionsOverrides {
	return optionsOverrides{
		AppID:                    os.AppID,
		TrustedOrigins:           slices.Clone(os.TrustedOrigins),
		TrustedOriginsStatic:     os.TrustedOriginsStatic,
		GlobalConcurrency:        os.GlobalConcurrency,
		GlobalConcurrencyDynamic: os.GlobalConcurrencyDynamic,
		ReadConcurrency:          os.ReadConcurrency,
		ReadConcurrencyDynamic:   os.ReadConcurrencyDynamic,
		WriteConcurrency:         os.WriteConcurrency,
		WriteConcurrencyDynamic:  os.WriteConcurrencyDynamic,
		MaxConcurrency:           os.MaxConcurrency,
		MaxConcurrencyDynamic:    os.MaxConcurrencyDynamic,
		DeadlineNs:               os.DeadlineNs,
		DeadlineDynamic:          os.DeadlineDynamic,
		MaxBodyBytes:             os.MaxBodyBytes,
		MaxBodyBytesDynamic:      os.MaxBodyBytesDynamic,
		MaxResponseBytes:         os.MaxResponseBytes,
		MaxResponseBytesDynamic:  os.MaxResponseBytesDynamic,
	}
}

// ComputeExportDigest hashes all exported declarations in pkg.Types.Scope().
func ComputeExportDigest(pkg *LoadedPackage) string {
	if pkg == nil || pkg.Types == nil || pkg.Types.Scope() == nil {
		return ""
	}
	scope := pkg.Types.Scope()
	names := scope.Names()
	slices.Sort(names)

	h := sha256.New()
	writeLenStr(h, pkg.PkgPath)
	for _, name := range names {
		obj := scope.Lookup(name)
		if obj == nil || !obj.Exported() {
			continue
		}
		writeLenStr(h, name)
		writeLenStr(h, obj.Type().String())
		if tn, ok := obj.(*types.TypeName); ok {
			if st, ok := tn.Type().Underlying().(*types.Struct); ok {
				for i := range st.NumFields() {
					f := st.Field(i)
					writeLenStr(h, f.Name())
					writeLenStr(h, f.Type().String())
					writeLenStr(h, st.Tag(i))
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ExtractPackageSummary extracts a normalized PackageSummary from a single LoadedPackage.
func ExtractPackageSummary(rootDir string, pkg *LoadedPackage) PackageSummary {
	imps := make([]string, 0, len(pkg.Imports))
	for impPath := range pkg.Imports {
		imps = append(imps, impPath)
	}
	slices.Sort(imps)

	sum := PackageSummary{
		SummaryVersion: SummaryVersion,
		PkgPath:        pkg.PkgPath,
		Imports:        imps,
		ExportDigest:   ComputeExportDigest(pkg),
		Diagnostics:    checkPackageUnsafeWithSensitive(rootDir, pkg),
	}

	st := &analyzerState{
		rootDir: rootDir,
		pkgs:    []*LoadedPackage{pkg},
		funcMap: make(map[*types.Func]funcEntry),
	}
	st.indexFunctions()

	// 1. Collect all builder calls in this package.
	builderKeysByCall := make(map[*ast.CallExpr]string)
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			bi, name, fnIdent, isB := matchBuilderCall(pkg, call)
			if !isB {
				return true
			}
			loc := makeSourceLocation(rootDir, pkg.Fset, call.Pos())
			key := builderKey(loc)
			builderKeysByCall[call] = key

			// Extract operation with neutral entrypoint; effective limits will be recomputed during aggregation.
			prevLen := len(st.diags)
			cop, sop, valid := st.extractOperation(pkg, call, bi, name, fnIdent, entrypointResolved{})
			var bDiags []Diagnostic
			if len(st.diags) > prevLen {
				bDiags = slices.Clone(st.diags[prevLen:])
				st.diags = st.diags[:prevLen]
			}
			if !valid && len(call.Args) >= 1 {
				// Still extract OperationID for potential orphan reporting if needed.
				if specLit, ok := unwrapParens(call.Args[0]).(*ast.CompositeLit); ok {
					for _, elt := range specLit.Elts {
						if kv, ok := elt.(*ast.KeyValueExpr); ok {
							if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "ID" {
								cop.OperationID, _ = evalStringConst(pkg, kv.Value)
							}
						}
					}
				}
			}

			sum.Builders = append(sum.Builders, BuilderSummary{
				Key:            key,
				BuilderName:    name,
				Profile:        cop.Reliability.Profile,
				SourceLocation: loc,
				ContractOp:     cop,
				StructureOp:    sop,
				Diagnostics:    bDiags,
				Valid:          valid,
			})
			return true
		})
	}

	// 2. Collect route provider functions (returning goort.Route or []goort.Route) and goort.New entrypoints.
	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			fnDecl, ok := decl.(*ast.FuncDecl)
			if !ok || fnDecl.Body == nil || fnDecl.Name == nil {
				continue
			}

			// Check if function returns goort.Route or []goort.Route (for cross-package route providers).
			if isRouteProviderSignature(pkg, fnDecl) {
				rp := extractRouteProviderSummary(rootDir, pkg, fnDecl, builderKeysByCall)
				sum.RouteProviders = append(sum.RouteProviders, rp)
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
					sum.Diagnostics = append(sum.Diagnostics, Diagnostic{
						SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
						Verdict:        VerdictViolated,
						Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "entrypoint_resolution"},
						SourceLocation: makeSourceLocation(rootDir, pkg.Fset, c.Pos()),
						Message:        "Multiple goort.New calls inside the same function are not allowed in canonical syntax.",
						Remediation:    "Split each goort.New entrypoint into its own dedicated function.", NextAction: ActionFix,
					})
				}
				continue
			}

			newCall := newCalls[0]
			prevLen := len(st.diags)
			ep, ok := st.resolveEntrypoint(pkg, fnDecl, newCall)
			if len(st.diags) > prevLen {
				sum.Diagnostics = append(sum.Diagnostics, st.diags[prevLen:]...)
				st.diags = st.diags[:prevLen]
			}
			if !ok {
				continue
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
			}

			epSum := EntrypointSummary{
				EntrypointID:   ep.ID,
				ExplicitAppID:  ep.ExplicitAppID,
				PackagePath:    pkg.PkgPath,
				FuncName:       fnDecl.Name.Name,
				SourceLocation: makeSourceLocation(rootDir, pkg.Fset, newCall.Pos()),
				Overrides:      toOptionsSummary(ep.Overrides),
				CSRFContract:   csrfContract,
			}

			for _, arg := range newCall.Args[1:] {
				epSum.RouteRefs = append(epSum.RouteRefs, extractRouteArgRef(rootDir, pkg, arg, builderKeysByCall))
			}
			sum.Entrypoints = append(sum.Entrypoints, epSum)
		}
	}

	// Sort slices for deterministic SummaryDigest.
	slices.SortFunc(sum.Builders, func(a, b BuilderSummary) int {
		return strings.Compare(a.Key, b.Key)
	})
	slices.SortFunc(sum.RouteProviders, func(a, b RouteProviderSummary) int {
		return strings.Compare(a.FuncName, b.FuncName)
	})
	slices.SortFunc(sum.Entrypoints, func(a, b EntrypointSummary) int {
		return strings.Compare(a.EntrypointID, b.EntrypointID)
	})

	sum.SummaryDigest = computeSummaryDigest(sum)
	return sum
}

func computeSummaryDigest(sum PackageSummary) string {
	sum.SummaryDigest = ""
	b, _ := json.Marshal(sum, json.Deterministic(true))
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func isRouteProviderSignature(pkg *LoadedPackage, fnDecl *ast.FuncDecl) bool {
	if pkg.TypesInfo == nil || fnDecl.Recv != nil {
		return false
	}
	obj, ok := pkg.TypesInfo.Defs[fnDecl.Name].(*types.Func)
	if !ok {
		return false
	}
	sig, ok := obj.Type().(*types.Signature)
	if !ok || sig.Results().Len() != 1 {
		return false
	}
	resType := sig.Results().At(0).Type()
	if sl, ok := resType.(*types.Slice); ok {
		resType = sl.Elem()
	}
	named, ok := resType.(*types.Named)
	return ok && named.Obj() != nil && named.Obj().Pkg() != nil &&
		named.Obj().Pkg().Path() == goortPkgPath && named.Obj().Name() == "Route"
}

func extractRouteProviderSummary(rootDir string, pkg *LoadedPackage, fnDecl *ast.FuncDecl, builderKeysByCall map[*ast.CallExpr]string) RouteProviderSummary {
	rp := RouteProviderSummary{FuncName: fnDecl.Name.Name}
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
		rp.Diagnostics = append(rp.Diagnostics, makeDynamicRouteDiag(rootDir, pkg, fnDecl, "Routes provider function must return a single static goort.Route or []goort.Route literal without control flow or append."))
		return rp
	}

	retExpr := unwrapParens(returns[0].Results[0])
	if singleCall, ok := retExpr.(*ast.CallExpr); ok {
		if key, ok := builderKeysByCall[singleCall]; ok {
			rp.BuilderKeys = []string{key}
			return rp
		}
	}
	lit, ok := retExpr.(*ast.CompositeLit)
	if !ok {
		rp.Diagnostics = append(rp.Diagnostics, makeDynamicRouteDiag(rootDir, pkg, returns[0], "Routes provider must return a slice literal or direct builder call."))
		return rp
	}
	for _, elt := range lit.Elts {
		c, ok := unwrapParens(elt).(*ast.CallExpr)
		if !ok {
			rp.Diagnostics = append(rp.Diagnostics, makeDynamicRouteDiag(rootDir, pkg, elt, "Routes slice literal must contain direct builder calls."))
			continue
		}
		key, ok := builderKeysByCall[c]
		if !ok {
			rp.Diagnostics = append(rp.Diagnostics, makeDynamicRouteDiag(rootDir, pkg, c, "Routes slice literal element is not a canonical GOort route builder."))
			continue
		}
		rp.BuilderKeys = append(rp.BuilderKeys, key)
	}
	return rp
}

func extractRouteArgRef(rootDir string, pkg *LoadedPackage, arg ast.Expr, builderKeysByCall map[*ast.CallExpr]string) RouteArgRef {
	arg = unwrapParens(arg)
	switch e := arg.(type) {
	case *ast.CallExpr:
		if key, ok := builderKeysByCall[e]; ok {
			return RouteArgRef{Kind: "builder", BuilderKeys: []string{key}}
		}
		ident := calledIdent(e.Fun)
		if ident == nil || pkg.TypesInfo == nil {
			return RouteArgRef{Kind: "diag", Diagnostics: []Diagnostic{makeDynamicRouteDiag(rootDir, pkg, e, "Unresolvable route slice call.")}}
		}
		fnObj, ok := pkg.TypesInfo.Uses[ident].(*types.Func)
		if !ok {
			return RouteArgRef{Kind: "diag", Diagnostics: []Diagnostic{makeDynamicRouteDiag(rootDir, pkg, e, "Dynamic function call for []goort.Route.")}}
		}
		if fnObj.Pkg() == nil {
			return RouteArgRef{Kind: "diag", Diagnostics: []Diagnostic{makeDynamicRouteDiag(rootDir, pkg, e, "External or unresolvable []goort.Route provider function.")}}
		}
		return RouteArgRef{
			Kind:        "provider",
			ProviderPkg: fnObj.Pkg().Path(),
			ProviderFn:  fnObj.Name(),
			Diagnostics: []Diagnostic{makeDynamicRouteDiag(rootDir, pkg, e, "External or unresolvable []goort.Route provider function.")}, // fallback if provider not found in summaries
		}
	case *ast.CompositeLit:
		ref := RouteArgRef{Kind: "builder"}
		for _, elt := range e.Elts {
			if c, ok := unwrapParens(elt).(*ast.CallExpr); ok {
				if key, isB := builderKeysByCall[c]; isB {
					ref.BuilderKeys = append(ref.BuilderKeys, key)
					continue
				}
			}
			ref.Diagnostics = append(ref.Diagnostics, makeDynamicRouteDiag(rootDir, pkg, elt, "Non-canonical element inside []goort.Route literal."))
		}
		return ref
	default:
		return RouteArgRef{Kind: "diag", Diagnostics: []Diagnostic{makeDynamicRouteDiag(rootDir, pkg, arg, "Dynamic or non-canonical route expression passed to goort.New.")}}
	}
}

func makeDynamicRouteDiag(rootDir string, pkg *LoadedPackage, node ast.Node, msg string) Diagnostic {
	return Diagnostic{
		SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
		Verdict:        VerdictViolated,
		Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_slice_resolution"},
		SourceLocation: makeSourceLocation(rootDir, pkg.Fset, node.Pos()),
		Message:        msg,
		Remediation:    "Use static []goort.Route slice literals and direct canonical builders.",
		NextAction:     ActionFix,
	}
}

// AggregateSummaries combines per-package summaries into the exact same AnalysisResult as AnalyzeWithLoader.
func AggregateSummaries(patterns []string, buildFlags []string, summaries []*PackageSummary) AnalysisResult {
	// Sort summaries by PkgPath for deterministic aggregation.
	sorted := slices.Clone(summaries)
	slices.SortFunc(sorted, func(a, b *PackageSummary) int {
		return strings.Compare(a.PkgPath, b.PkgPath)
	})

	graph := CanonicalGraph{
		GraphVersion:    GraphVersion,
		SchemaIRVersion: SchemaIRVersion,
		BuildIdentity: BuildIdentity{
			Patterns:   slices.Clone(patterns),
			BuildFlags: slices.Clone(buildFlags),
		},
		RuntimeRegistryParity: ParityRecord{Status: "NOT_RUN"},
	}

	var diags []Diagnostic
	builderByPkgKey := make(map[string]map[string]BuilderSummary)
	providerByPkgFn := make(map[string]map[string]RouteProviderSummary)
	reachable := make(map[string]map[string]bool)

	for _, s := range sorted {
		graph.Packages = append(graph.Packages, PackageNode{
			PkgPath: s.PkgPath,
			Imports: slices.Clone(s.Imports),
		})
		diags = append(diags, s.Diagnostics...)

		bm := make(map[string]BuilderSummary, len(s.Builders))
		for _, b := range s.Builders {
			bm[b.Key] = b
		}
		builderByPkgKey[s.PkgPath] = bm

		pm := make(map[string]RouteProviderSummary, len(s.RouteProviders))
		for _, p := range s.RouteProviders {
			pm[p.FuncName] = p
		}
		providerByPkgFn[s.PkgPath] = pm
		reachable[s.PkgPath] = make(map[string]bool)
	}

	seenEntrypoints := make(map[string]bool)
	var hasMandUnknown bool

	for _, s := range sorted {
		for _, ep := range s.Entrypoints {
			if seenEntrypoints[ep.EntrypointID] {
				diags = append(diags, Diagnostic{
					SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-002", Severity: SeverityError, Axis: "structure",
					EntrypointID: ep.EntrypointID, Verdict: VerdictViolated,
					Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "entrypoint_uniqueness"},
					SourceLocation: ep.SourceLocation,
					Message:        fmt.Sprintf("Duplicate entrypointId %q.", ep.EntrypointID),
					Remediation:    "Assign a unique Options.AppID to each goort.New entrypoint.", NextAction: ActionFix,
				})
				continue
			}
			seenEntrypoints[ep.EntrypointID] = true

			graph.ContractEntrypoints = append(graph.ContractEntrypoints, ContractEntrypoint{
				EntrypointID:      ep.EntrypointID,
				GlobalConcurrency: ep.Overrides.GlobalConcurrency,
				CSRFContract:      ep.CSRFContract,
			})
			if ep.CSRFContract.TrustedOriginsState == "UNKNOWN" {
				diags = append(diags, Diagnostic{
					SchemaVersion: GraphVersion, RuleID: "GOORT-SEC-003", Severity: SeverityWarn, Axis: "security",
					EntrypointID: ep.EntrypointID, Verdict: VerdictUnknown,
					Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "csrf_trusted_origins"},
					SourceLocation: ep.SourceLocation,
					Message:        "Options.TrustedOrigins is dynamic and cannot be statically verified.",
					Remediation:    "Declare Options.TrustedOrigins using a static []string literal of constant strings.",
					NextAction:     ActionEscalateToHuman,
				})
			}
			graph.StructureEntrypoints = append(graph.StructureEntrypoints, StructureEntrypoint{
				EntrypointID:   ep.EntrypointID,
				ExplicitAppID:  ep.ExplicitAppID,
				PackagePath:    ep.PackagePath,
				FuncName:       ep.FuncName,
				SourceLocation: ep.SourceLocation,
			})

			ov := fromOptionsSummary(ep.Overrides)
			seenOpIDs := make(map[string]bool)
			seenMethodPath := make(map[string]bool)

			type routeRefTarget struct {
				pkgPath string
				key     string
			}
			var targets []routeRefTarget

			for _, rr := range ep.RouteRefs {
				switch rr.Kind {
				case "builder":
					for _, k := range rr.BuilderKeys {
						targets = append(targets, routeRefTarget{pkgPath: s.PkgPath, key: k})
					}
					for _, d := range rr.Diagnostics {
						d.EntrypointID = ep.EntrypointID
						diags = append(diags, d)
					}
				case "provider":
					pm := providerByPkgFn[rr.ProviderPkg]
					rp, ok := pm[rr.ProviderFn]
					if !ok {
						for _, d := range rr.Diagnostics {
							d.EntrypointID = ep.EntrypointID
							diags = append(diags, d)
						}
						continue
					}
					for _, d := range rp.Diagnostics {
						d.EntrypointID = ep.EntrypointID
						diags = append(diags, d)
					}
					for _, k := range rp.BuilderKeys {
						targets = append(targets, routeRefTarget{pkgPath: rr.ProviderPkg, key: k})
					}
				case "diag":
					for _, d := range rr.Diagnostics {
						d.EntrypointID = ep.EntrypointID
						diags = append(diags, d)
					}
				}
			}

			for _, tgt := range targets {
				reachable[tgt.pkgPath][tgt.key] = true
				b, ok := builderByPkgKey[tgt.pkgPath][tgt.key]
				if !ok {
					continue
				}
				for _, d := range b.Diagnostics {
					d.EntrypointID = ep.EntrypointID
					diags = append(diags, d)
				}
				if !b.Valid {
					continue
				}

				cop := b.ContractOp
				sop := b.StructureOp
				cop.EntrypointID = ep.EntrypointID
				sop.EntrypointID = ep.EntrypointID
				cop.Reliability.EffectiveLimits = resolveEffectiveLimits(cop.Method, b.Profile, ov)

				if seenOpIDs[cop.OperationID] {
					diags = append(diags, Diagnostic{
						SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-002", Severity: SeverityError, Axis: "structure",
						EntrypointID: ep.EntrypointID, OperationID: cop.OperationID, Verdict: VerdictViolated,
						Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "operation_uniqueness"},
						SourceLocation: sop.SourceLocation,
						Message:        fmt.Sprintf("Duplicate operationId %q within entrypoint %q.", cop.OperationID, ep.EntrypointID),
						Remediation:    "Ensure each route in an App has a unique Spec.ID.", NextAction: ActionFix,
					})
					continue
				}
				mpKey := cop.Method + " " + cop.RoutePattern
				if seenMethodPath[mpKey] {
					diags = append(diags, Diagnostic{
						SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-002", Severity: SeverityError, Axis: "structure",
						EntrypointID: ep.EntrypointID, OperationID: cop.OperationID, Verdict: VerdictViolated,
						Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_pattern_uniqueness"},
						SourceLocation: sop.SourceLocation,
						Message:        fmt.Sprintf("Conflicting route %q within entrypoint %q.", mpKey, ep.EntrypointID),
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

	// Report orphan routes across all packages.
	for _, s := range sorted {
		for _, b := range s.Builders {
			if reachable[s.PkgPath][b.Key] {
				continue
			}
			graph.OrphanRoutes = append(graph.OrphanRoutes, OrphanRoute{
				Builder:        b.BuilderName,
				OperationID:    b.ContractOp.OperationID,
				SourceLocation: b.SourceLocation,
			})
			diags = append(diags, Diagnostic{
				SchemaVersion: GraphVersion, RuleID: "GOORT-AUTH-002", Severity: SeverityWarn, Axis: "security",
				OperationID: b.ContractOp.OperationID, Verdict: VerdictUnknown,
				Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementUnknown, Coverage: "entrypoint_reachability"},
				SourceLocation: b.SourceLocation,
				Message:        "Route declaration is not statically reachable from any goort.New entrypoint.",
				Remediation:    "Register this route in a goort.New entrypoint or remove dead route code.", NextAction: ActionFix,
			})
		}
	}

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

	graph.Diagnostics = diags
	cp, sp, ep := graph.Finalize()
	return AnalysisResult{
		Graph:               graph,
		Contract:            cp,
		Structure:           sp,
		Evidence:            ep,
		HasMandatoryUnknown: hasMandUnknown,
	}
}
