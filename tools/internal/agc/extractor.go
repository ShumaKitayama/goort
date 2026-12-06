package agc

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"net/http"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/schemaparity"
)

const (
	goortPkgPath   = "github.com/ShumaKitayama/goort"
	privacyPkgPath = "github.com/ShumaKitayama/goort/internal/privacy"
)

type builderInfo struct {
	Method      string
	AccessLevel string
}

var canonicalBuilders = map[string]builderInfo{
	"PublicGet":    {http.MethodGet, "public"},
	"PublicPost":   {http.MethodPost, "public"},
	"PublicPut":    {http.MethodPut, "public"},
	"PublicPatch":  {http.MethodPatch, "public"},
	"PublicDelete": {http.MethodDelete, "public"},
	"AuthGet":      {http.MethodGet, "auth"},
	"AuthPost":     {http.MethodPost, "auth"},
	"AuthPut":      {http.MethodPut, "auth"},
	"AuthPatch":    {http.MethodPatch, "auth"},
	"AuthDelete":   {http.MethodDelete, "auth"},
	"TenantGet":    {http.MethodGet, "tenant"},
	"TenantPost":   {http.MethodPost, "tenant"},
	"TenantPut":    {http.MethodPut, "tenant"},
	"TenantPatch":  {http.MethodPatch, "tenant"},
	"TenantDelete": {http.MethodDelete, "tenant"},
}

func calledIdent(fun ast.Expr) *ast.Ident {
	switch e := fun.(type) {
	case *ast.IndexExpr:
		return calledIdent(e.X)
	case *ast.IndexListExpr:
		return calledIdent(e.X)
	case *ast.SelectorExpr:
		return e.Sel
	case *ast.Ident:
		return e
	default:
		return nil
	}
}

func matchBuilderCall(pkg *LoadedPackage, call *ast.CallExpr) (builderInfo, string, *ast.Ident, bool) {
	ident := calledIdent(call.Fun)
	if ident == nil || pkg.TypesInfo == nil {
		return builderInfo{}, "", nil, false
	}
	fn, ok := pkg.TypesInfo.Uses[ident].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != goortPkgPath {
		return builderInfo{}, "", nil, false
	}
	bi, ok := canonicalBuilders[fn.Name()]
	return bi, fn.Name(), ident, ok
}

func (a *analyzerState) extractOperation(
	pkg *LoadedPackage,
	call *ast.CallExpr,
	bi builderInfo,
	builderName string,
	fnIdent *ast.Ident,
	ep entrypointResolved,
) (ContractOperation, StructureOperation, bool) {
	loc := makeSourceLocation(a.rootDir, pkg.Fset, call.Pos())
	var cop ContractOperation
	var sop StructureOperation

	if len(call.Args) != 2 {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_builder_call"},
			SourceLocation: loc,
			Message:        fmt.Sprintf("%s expects 2 arguments, got %d", builderName, len(call.Args)),
			Remediation:    "Pass a static Spec struct literal and a direct handler function.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	inst, ok := pkg.TypesInfo.Instances[fnIdent]
	if !ok || inst.TypeArgs == nil || inst.TypeArgs.Len() != 2 {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-003", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_type_args"},
			SourceLocation: loc,
			Message:        fmt.Sprintf("%s missing generic type arguments [I, O]", builderName),
			Remediation:    "Ensure handler signature matches func(ctx, I) (O, error).",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}
	inType := types.Unalias(inst.TypeArgs.At(0))
	outType := types.Unalias(inst.TypeArgs.At(1))

	specLit, ok := unwrapParens(call.Args[0]).(*ast.CompositeLit)
	if !ok {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AUTH-001", Severity: SeverityError, Axis: "security",
			EntrypointID: ep.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_spec_literal"},
			SourceLocation: loc,
			Message:        "Route Spec must be a static struct literal.",
			Remediation:    "Inline the Spec as a struct literal with compile-time constant fields.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	spec, ok := a.parseSpec(pkg, specLit, bi, ep.ID)
	if !ok {
		return cop, sop, false
	}

	handlerSym, handlerPkg, handlerDecl, ok := a.resolveHandler(pkg, call.Args[1], ep.ID, spec.ID)
	if !ok {
		return cop, sop, false
	}

	inSchema, err := schemaparity.BuildInputSchemaFromTypes(inType)
	if err != nil {
		ruleID, axis := classifySchemaError(err, true)
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: ruleID, Severity: SeverityError, Axis: axis,
			EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "input_dto_type_graph"},
			SourceLocation: loc,
			Message:        err.Error(),
			Remediation:    "Fix the input DTO type or struct tags to conform to GOort Schema IR.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	hasBody := hasBodyField(inType)
	if bi.Method == http.MethodGet && hasBody {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-003", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "http_method_body"},
			SourceLocation: loc,
			Message:        "GET routes must not declare a Body section.",
			Remediation:    "Remove the Body section from the GET input struct.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	isNoContent := isNoContentType(outType)
	if isNoContent && spec.SuccessStatus != http.StatusNoContent {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-003", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "nocontent_status"},
			SourceLocation: loc,
			Message:        fmt.Sprintf("NoContent output requires HTTP 204 status (got %d).", spec.SuccessStatus),
			Remediation:    "Set Spec.Status to http.StatusNoContent (204).",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}
	if !isNoContent && spec.SuccessStatus == http.StatusNoContent {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-003", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "nocontent_status"},
			SourceLocation: loc,
			Message:        "HTTP 204 status requires goort.NoContent output type.",
			Remediation:    "Use goort.NoContent as the handler output type or change Spec.Status.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	outSchema := []schema.FieldSchema{}
	if !isNoContent {
		outSchema, err = schemaparity.BuildOutputSchemaFromTypes(outType)
		if err != nil {
			ruleID, axis := classifySchemaError(err, false)
			a.addDiag(Diagnostic{
				SchemaVersion: GraphVersion, RuleID: ruleID, Severity: SeverityError, Axis: axis,
				EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
				Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "output_dto_type_graph"},
				SourceLocation: loc,
				Message:        err.Error(),
				Remediation:    "Remove unsupported or Sensitive fields from the output DTO.",
				NextAction:     ActionFix,
			})
			return cop, sop, false
		}
	}

	if _, _, err := schema.ParseAndValidatePath(spec.Path, inSchema.Path); err != nil {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-003", Severity: SeverityError, Axis: "structure",
			EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "path_pattern"},
			SourceLocation: loc,
			Message:        err.Error(),
			Remediation:    "Ensure path pattern variables match Input.Path fields 1-to-1.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	// Check handler body for GOORT-REL-001 (context.Background / context.TODO).
	a.diags = append(a.diags, checkHandlerContextBackground(a.rootDir, handlerPkg, handlerDecl, ep.ID, spec.ID)...)

	effProfile := spec.Profile
	if effProfile == "" {
		if bi.Method == http.MethodGet || bi.Method == http.MethodHead {
			effProfile = "InteractiveRead"
		} else {
			effProfile = "InteractiveWrite"
		}
	}

	limits := resolveEffectiveLimits(bi.Method, effProfile, ep.Overrides)
	if hasBody && (effProfile == schema.ProfileInteractiveRead || (!ep.Overrides.MaxBodyBytesDynamic && limits.MaxBodyBytes != nil && *limits.MaxBodyBytes <= 0)) {
		msg := "InteractiveRead profile is not allowed on routes with a Body; use InteractiveWrite."
		if effProfile != schema.ProfileInteractiveRead {
			msg = "Routes with a Body must resolve a positive effective MaxBodyBytes."
		}
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-SRE-001", Severity: SeverityError, Axis: "reliability",
			EntrypointID: ep.ID, OperationID: spec.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "effective_body_limit"},
			SourceLocation: loc,
			Message:        msg,
			Remediation:    "Use InteractiveWrite (or default profile) and ensure effective MaxBodyBytes > 0 for routes with a Body.",
			NextAction:     ActionFix,
		})
		return cop, sop, false
	}

	sensitiveFields := collectSensitiveFields(inSchema)
	if sensitiveFields == nil {
		sensitiveFields = []string{}
	}
	if spec.Errors == nil {
		spec.Errors = []ErrorContract{}
	}

	cop = ContractOperation{
		EntrypointID:  ep.ID,
		OperationID:   spec.ID,
		Method:        bi.Method,
		RoutePattern:  spec.Path,
		SuccessStatus: spec.SuccessStatus,
		InputSchema:   inSchema,
		OutputSchema:  outSchema,
		ErrorSpecs:    spec.Errors,
		Access: AccessContract{
			Level:      bi.AccessLevel,
			Permission: spec.Permission,
		},
		Privacy: PrivacyContract{
			SensitiveInputFields: sensitiveFields,
		},
		Reliability: ReliabilityContract{
			Profile:         effProfile,
			EffectiveLimits: limits,
		},
	}

	sop = StructureOperation{
		EntrypointID:   ep.ID,
		OperationID:    spec.ID,
		HandlerSymbol:  handlerSym,
		SourceLocation: loc,
		Dependencies:   collectTypeDependencies(inType, outType),
	}
	return cop, sop, true
}

type parsedSpec struct {
	ID            string
	Path          string
	Permission    string
	Profile       string
	SuccessStatus int
	Errors        []ErrorContract
}

func (a *analyzerState) parseSpec(pkg *LoadedPackage, lit *ast.CompositeLit, bi builderInfo, epID string) (parsedSpec, bool) {
	loc := makeSourceLocation(a.rootDir, pkg.Fset, lit.Pos())
	var sp parsedSpec
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			a.addDiag(Diagnostic{
				SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
				EntrypointID: epID, Verdict: VerdictViolated,
				Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_spec_literal"},
				SourceLocation: loc, Message: "Spec literal must use keyed fields.",
				Remediation: "Use explicit field names in Spec struct literal.", NextAction: ActionFix,
			})
			return sp, false
		}
		keyIdent, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch keyIdent.Name {
		case "ID":
			v, ok := evalStringConst(pkg, kv.Value)
			if !ok {
				a.addSpecConstErr(pkg, kv.Value.Pos(), epID, "ID")
				return sp, false
			}
			sp.ID = v
		case "Path":
			v, ok := evalStringConst(pkg, kv.Value)
			if !ok {
				a.addSpecConstErr(pkg, kv.Value.Pos(), epID, "Path")
				return sp, false
			}
			sp.Path = v
		case "Permission":
			v, ok := evalStringConst(pkg, kv.Value)
			if !ok {
				a.addDiag(Diagnostic{
					SchemaVersion: GraphVersion, RuleID: "GOORT-AUTH-001", Severity: SeverityError, Axis: "security",
					EntrypointID: epID, Verdict: VerdictViolated,
					Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_permission"},
					SourceLocation: makeSourceLocation(a.rootDir, pkg.Fset, kv.Value.Pos()),
					Message:        "Spec.Permission must be a compile-time string constant.",
					Remediation:    "Replace dynamic permission expression with a constant string.", NextAction: ActionFix,
				})
				return sp, false
			}
			sp.Permission = v
		case "Profile":
			v, ok := evalStringConst(pkg, kv.Value)
			if !ok {
				a.addSpecConstErr(pkg, kv.Value.Pos(), epID, "Profile")
				return sp, false
			}
			sp.Profile = v
		case "Status":
			n, ok := evalIntConst(pkg, kv.Value)
			if !ok {
				a.addSpecConstErr(pkg, kv.Value.Pos(), epID, "Status")
				return sp, false
			}
			sp.SuccessStatus = int(n)
		case "Errors":
			errs, ok := a.parseErrorSpecs(pkg, kv.Value, epID)
			if !ok {
				return sp, false
			}
			sp.Errors = errs
		}
	}

	if err := schema.ValidateOperationID(sp.ID); err != nil {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-003", Severity: SeverityError, Axis: "structure",
			EntrypointID: epID, OperationID: sp.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "operation_id"},
			SourceLocation: loc, Message: err.Error(),
			Remediation: "Use lowercase dot-separated ASCII operation ID (e.g. orders.create).", NextAction: ActionFix,
		})
		return sp, false
	}
	if bi.AccessLevel == "tenant" && sp.Permission == "" {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AUTH-001", Severity: SeverityError, Axis: "security",
			EntrypointID: epID, OperationID: sp.ID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "tenant_permission"},
			SourceLocation: loc, Message: "Tenant route requires non-empty constant Permission.",
			Remediation: "Specify a constant Permission in TenantSpec.", NextAction: ActionFix,
		})
		return sp, false
	}
	if sp.SuccessStatus == 0 {
		if bi.AccessLevel == "tenant" && bi.Method == http.MethodPost {
			sp.SuccessStatus = http.StatusCreated
		} else {
			sp.SuccessStatus = http.StatusOK
		}
	}
	return sp, true
}

func (a *analyzerState) addSpecConstErr(pkg *LoadedPackage, pos interface{ IsValid() bool }, epID, field string) {
	_ = pos
	a.addDiag(Diagnostic{
		SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
		EntrypointID: epID, Verdict: VerdictViolated,
		Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "route_spec_const"},
		SourceLocation: makeSourceLocation(a.rootDir, pkg.Fset, pkg.Syntax[0].Package),
		Message:        fmt.Sprintf("Spec.%s must be a compile-time constant.", field),
		Remediation:    "Use a compile-time constant in Spec.", NextAction: ActionFix,
	})
}

func (a *analyzerState) parseErrorSpecs(pkg *LoadedPackage, expr ast.Expr, epID string) ([]ErrorContract, bool) {
	lit, ok := unwrapParens(expr).(*ast.CompositeLit)
	if !ok {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
			EntrypointID: epID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "error_specs"},
			SourceLocation: makeSourceLocation(a.rootDir, pkg.Fset, expr.Pos()),
			Message:        "Spec.Errors must be a static slice literal.",
			Remediation:    "Inline ErrorSpec entries as a slice literal.", NextAction: ActionFix,
		})
		return nil, false
	}
	out := make([]ErrorContract, 0, len(lit.Elts))
	for _, elt := range lit.Elts {
		item, ok := unwrapParens(elt).(*ast.CompositeLit)
		if !ok {
			return nil, false
		}
		var ec ErrorContract
		for _, f := range item.Elts {
			kv, ok := f.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			k, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch k.Name {
			case "Code":
				v, ok := evalStringConst(pkg, kv.Value)
				if !ok {
					return nil, false
				}
				ec.Code = v
			case "Status":
				n, ok := evalIntConst(pkg, kv.Value)
				if !ok {
					return nil, false
				}
				ec.Status = int(n)
			case "Type":
				v, ok := evalStringConst(pkg, kv.Value)
				if !ok {
					return nil, false
				}
				ec.Type = v
			case "Title":
				v, ok := evalStringConst(pkg, kv.Value)
				if !ok {
					return nil, false
				}
				ec.Title = v
			}
		}
		if ec.Title == "" && ec.Status != 0 {
			ec.Title = http.StatusText(ec.Status)
		}
		if ec.Type == "" && ec.Code != "" {
			ec.Type = "https://goort.dev/problems/" + ec.Code
		}
		out = append(out, ec)
	}
	return out, true
}

func (a *analyzerState) resolveHandler(pkg *LoadedPackage, expr ast.Expr, epID, opID string) (string, *LoadedPackage, *ast.FuncDecl, bool) {
	expr = unwrapParens(expr)
	if _, isLit := expr.(*ast.FuncLit); isLit {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
			EntrypointID: epID, OperationID: opID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "handler_symbol"},
			SourceLocation: makeSourceLocation(a.rootDir, pkg.Fset, expr.Pos()),
			Message:        "Anonymous function / closure handlers are forbidden in canonical route declarations.",
			Remediation:    "Extract the handler to a named function or concrete receiver method.", NextAction: ActionFix,
		})
		return "", nil, nil, false
	}

	var fnObj *types.Func
	switch e := expr.(type) {
	case *ast.Ident:
		fnObj, _ = pkg.TypesInfo.Uses[e].(*types.Func)
	case *ast.SelectorExpr:
		if sel, ok := pkg.TypesInfo.Selections[e]; ok {
			fnObj, _ = sel.Obj().(*types.Func)
		} else {
			fnObj, _ = pkg.TypesInfo.Uses[e.Sel].(*types.Func)
		}
	}
	if fnObj == nil {
		a.addDiag(Diagnostic{
			SchemaVersion: GraphVersion, RuleID: "GOORT-AGC-001", Severity: SeverityError, Axis: "structure",
			EntrypointID: epID, OperationID: opID, Verdict: VerdictViolated,
			Evidence:       Evidence{Kind: EvidenceStatic, Enforcement: EnforcementNotEnforced, Coverage: "handler_symbol"},
			SourceLocation: makeSourceLocation(a.rootDir, pkg.Fset, expr.Pos()),
			Message:        "Handler must be a direct named function or concrete receiver method value.",
			Remediation:    "Pass a statically resolvable function or method value.", NextAction: ActionFix,
		})
		return "", nil, nil, false
	}

	sym := fnObj.FullName()
	declPkg, decl := a.findFuncDecl(fnObj)
	return sym, declPkg, decl, true
}

func classifySchemaError(err error, isInput bool) (ruleID, axis string) {
	msg := err.Error()
	if strings.Contains(msg, "Sensitive") {
		if isInput {
			return "GOORT-PRIV-002", "privacy"
		}
		return "GOORT-PRIV-001", "privacy"
	}
	return "GOORT-AGC-003", "structure"
}

func hasBodyField(t types.Type) bool {
	st, ok := types.Unalias(t).Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := range st.NumFields() {
		if st.Field(i).Name() == "Body" {
			return true
		}
	}
	return false
}

func isNoContentType(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	return named.Obj().Pkg().Path() == goortPkgPath && named.Obj().Name() == "NoContent"
}

func collectSensitiveFields(in schema.InputSchema) []string {
	var out []string
	var walk func(prefix string, fields []schema.FieldSchema)
	walk = func(prefix string, fields []schema.FieldSchema) {
		for _, f := range fields {
			path := f.Name
			if prefix != "" {
				path = prefix + "." + f.Name
			}
			if f.Privacy == schema.PrivacySensitive {
				out = append(out, path)
			}
			if len(f.Children) > 0 {
				walk(path, f.Children)
			}
			if f.Element != nil && f.Element.Privacy == schema.PrivacySensitive {
				out = append(out, path+"[]")
			}
		}
	}
	walk("body", in.Body)
	slices.Sort(out)
	return out
}

func collectTypeDependencies(inType, outType types.Type) []string {
	seen := make(map[string]struct{})
	var addType func(t types.Type)
	addType = func(t types.Type) {
		t = types.Unalias(t)
		if named, ok := t.(*types.Named); ok && named.Obj() != nil && named.Obj().Pkg() != nil {
			key := named.Obj().Pkg().Path() + "." + named.Obj().Name()
			if _, exists := seen[key]; exists {
				return
			}
			seen[key] = struct{}{}
		}
		switch u := t.Underlying().(type) {
		case *types.Pointer:
			addType(u.Elem())
		case *types.Slice:
			addType(u.Elem())
		case *types.Struct:
			for i := range u.NumFields() {
				addType(u.Field(i).Type())
			}
		}
	}
	addType(inType)
	addType(outType)
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func evalStringConst(pkg *LoadedPackage, expr ast.Expr) (string, bool) {
	if pkg.TypesInfo == nil {
		return "", false
	}
	tv, ok := pkg.TypesInfo.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(tv.Value), true
}

func evalIntConst(pkg *LoadedPackage, expr ast.Expr) (int64, bool) {
	if pkg.TypesInfo == nil {
		return 0, false
	}
	tv, ok := pkg.TypesInfo.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.Int {
		return 0, false
	}
	v, ok := constant.Int64Val(tv.Value)
	return v, ok
}

func unwrapParens(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}
