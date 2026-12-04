package analyzer

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"reflect"
	"strings"

	"github.com/goort-dev/goort/internal/schema"
	"golang.org/x/tools/go/packages"
)

const (
	CanonicalFixturePkg = "github.com/goort-dev/goort/spike/fixture"
	CanonicalPrivacyPkg = "github.com/goort-dev/goort/internal/privacy"
)

// AnalyzePackage loads the target Go package pattern from dir and extracts the
// normalized Application Graph IR from canonical GOort route declarations.
func AnalyzePackage(dir string, pattern string) (schema.Graph, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedDeps |
			packages.NeedTypes |
			packages.NeedSyntax |
			packages.NeedTypesInfo,
		Dir: dir,
	}
	pkgs, err := packages.Load(cfg, pattern)
	if err != nil {
		return schema.Graph{}, fmt.Errorf("analyzer: load %s: %w", pattern, err)
	}
	if len(pkgs) == 0 {
		return schema.Graph{}, fmt.Errorf("analyzer: no packages matched %s", pattern)
	}

	var loadErrs []string
	for _, p := range pkgs {
		for _, e := range p.Errors {
			loadErrs = append(loadErrs, e.Error())
		}
	}
	if len(loadErrs) > 0 {
		return schema.Graph{}, fmt.Errorf("analyzer: type/load errors: %s", strings.Join(loadErrs, "; "))
	}

	graph := schema.Graph{
		SchemaVersion: schema.SchemaVersion,
		PolicyVersion: schema.PolicyVersion,
	}
	seenIDs := make(map[string]struct{})

	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			var inspectErr error
			ast.Inspect(file, func(n ast.Node) bool {
				if inspectErr != nil {
					return false
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				op, matched, err := extractOperationFromCall(pkg, call)
				if err != nil {
					inspectErr = err
					return false
				}
				if !matched {
					return true
				}
				if _, dup := seenIDs[op.ID]; dup {
					inspectErr = fmt.Errorf("analyzer: duplicate operation ID %q", op.ID)
					return false
				}
				seenIDs[op.ID] = struct{}{}
				graph.Operations = append(graph.Operations, op)
				return true
			})
			if inspectErr != nil {
				return schema.Graph{}, inspectErr
			}
		}
	}

	return graph, nil
}

func extractOperationFromCall(pkg *packages.Package, call *ast.CallExpr) (schema.Operation, bool, error) {
	var op schema.Operation
	fnIdent := calledFuncIdent(call.Fun)
	if fnIdent == nil {
		return op, false, nil
	}
	obj, ok := pkg.TypesInfo.Uses[fnIdent]
	if !ok {
		return op, false, nil
	}
	fn, ok := obj.(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != CanonicalFixturePkg {
		return op, false, nil
	}

	var method, accessLevel string
	switch fn.Name() {
	case "PublicGet":
		method, accessLevel = "GET", "public"
	case "AuthGet":
		method, accessLevel = "GET", "auth"
	case "TenantPost":
		method, accessLevel = "POST", "tenant"
	default:
		return op, false, nil
	}

	inst, ok := pkg.TypesInfo.Instances[fnIdent]
	if !ok || inst.TypeArgs == nil || inst.TypeArgs.Len() != 2 {
		return op, true, fmt.Errorf("analyzer: %s call missing 2 generic type arguments", fn.Name())
	}
	inType := types.Unalias(inst.TypeArgs.At(0))
	outType := types.Unalias(inst.TypeArgs.At(1))

	if len(call.Args) != 2 {
		return op, true, fmt.Errorf("analyzer: %s expects 2 arguments, got %d", fn.Name(), len(call.Args))
	}
	specLit, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		return op, true, fmt.Errorf("analyzer: %s spec must be a struct literal", fn.Name())
	}

	op, err := parseSpecLiteral(pkg, specLit, method, accessLevel)
	if err != nil {
		return op, true, err
	}

	inSchema, err := buildInputFromTypes(inType)
	if err != nil {
		return op, true, fmt.Errorf("operation %s input: %w", op.ID, err)
	}
	outSchema, err := buildOutputFromTypes(outType)
	if err != nil {
		return op, true, fmt.Errorf("operation %s output: %w", op.ID, err)
	}
	op.Input = inSchema
	op.Output = outSchema
	return op, true, nil
}

func calledFuncIdent(fun ast.Expr) *ast.Ident {
	switch e := fun.(type) {
	case *ast.IndexExpr:
		return calledFuncIdent(e.X)
	case *ast.IndexListExpr:
		return calledFuncIdent(e.X)
	case *ast.SelectorExpr:
		return e.Sel
	case *ast.Ident:
		return e
	default:
		return nil
	}
}

func parseSpecLiteral(pkg *packages.Package, lit *ast.CompositeLit, method, accessLevel string) (schema.Operation, error) {
	op := schema.Operation{
		Method: method,
		Access: schema.AccessSpec{Level: accessLevel},
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return op, errors.New("analyzer: spec literal must use keyed fields")
		}
		keyIdent, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch keyIdent.Name {
		case "ID":
			s, err := evalStringConst(pkg, kv.Value)
			if err != nil {
				return op, fmt.Errorf("spec.ID: %w", err)
			}
			op.ID = s
		case "Path":
			s, err := evalStringConst(pkg, kv.Value)
			if err != nil {
				return op, fmt.Errorf("spec.Path: %w", err)
			}
			op.Path = s
		case "Permission":
			s, err := evalStringConst(pkg, kv.Value)
			if err != nil {
				return op, fmt.Errorf("spec.Permission: %w", err)
			}
			op.Access.Permission = s
		case "Status":
			n, err := evalIntConst(pkg, kv.Value)
			if err != nil {
				return op, fmt.Errorf("spec.Status: %w", err)
			}
			op.SuccessStatus = int(n)
		case "Profile":
			s, err := evalStringConst(pkg, kv.Value)
			if err != nil {
				return op, fmt.Errorf("spec.Profile: %w", err)
			}
			op.Limits = limitsForProfile(s)
		case "Errors":
			errs, err := parseErrorSpecs(pkg, kv.Value)
			if err != nil {
				return op, fmt.Errorf("spec.Errors: %w", err)
			}
			op.Errors = errs
		}
	}
	if op.ID == "" || op.Path == "" {
		return op, errors.New("analyzer: spec must define non-empty ID and Path")
	}
	if op.Limits.Profile == "" {
		if method == "GET" {
			op.Limits = limitsForProfile("InteractiveRead")
		} else {
			op.Limits = limitsForProfile("InteractiveWrite")
		}
	}
	return op, nil
}

func limitsForProfile(profile string) schema.LimitsSpec {
	if profile == "InteractiveRead" {
		return schema.LimitsSpec{
			Profile:        "InteractiveRead",
			DeadlineMs:     5000,
			MaxBodyBytes:   0,
			MaxRespBytes:   4 * 1024 * 1024,
			MaxConcurrency: 32,
		}
	}
	return schema.LimitsSpec{
		Profile:        "InteractiveWrite",
		DeadlineMs:     10000,
		MaxBodyBytes:   1 * 1024 * 1024,
		MaxRespBytes:   4 * 1024 * 1024,
		MaxConcurrency: 16,
	}
}

func parseErrorSpecs(pkg *packages.Package, expr ast.Expr) ([]schema.ErrorSpec, error) {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil, errors.New("Errors must be a slice literal")
	}
	var out []schema.ErrorSpec
	for _, elt := range lit.Elts {
		item, ok := elt.(*ast.CompositeLit)
		if !ok {
			return nil, errors.New("ErrorSpec element must be a struct literal")
		}
		var es schema.ErrorSpec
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
				v, err := evalStringConst(pkg, kv.Value)
				if err != nil {
					return nil, err
				}
				es.Code = v
			case "Status":
				n, err := evalIntConst(pkg, kv.Value)
				if err != nil {
					return nil, err
				}
				es.Status = int(n)
			case "Type":
				v, err := evalStringConst(pkg, kv.Value)
				if err != nil {
					return nil, err
				}
				es.Type = v
			case "Title":
				v, err := evalStringConst(pkg, kv.Value)
				if err != nil {
					return nil, err
				}
				es.Title = v
			}
		}
		out = append(out, es)
	}
	return out, nil
}

func evalStringConst(pkg *packages.Package, expr ast.Expr) (string, error) {
	tv, ok := pkg.TypesInfo.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", fmt.Errorf("expected string constant at %v", expr.Pos())
	}
	return constant.StringVal(tv.Value), nil
}

func evalIntConst(pkg *packages.Package, expr ast.Expr) (int64, error) {
	tv, ok := pkg.TypesInfo.Types[expr]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.Int {
		return 0, fmt.Errorf("expected int constant at %v", expr.Pos())
	}
	v, ok := constant.Int64Val(tv.Value)
	if !ok {
		return 0, fmt.Errorf("integer constant overflow at %v", expr.Pos())
	}
	return v, nil
}

func buildInputFromTypes(t types.Type) (schema.InputSchema, error) {
	var res schema.InputSchema
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return res, fmt.Errorf("input type must be a struct, got %s", t.String())
	}
	for i := range st.NumFields() {
		f := st.Field(i)
		if f.Anonymous() {
			return res, fmt.Errorf("anonymous embedded section %s is not supported", f.Name())
		}
		ft := types.Unalias(f.Type())
		secStruct, ok := ft.Underlying().(*types.Struct)
		if !ok {
			return res, fmt.Errorf("input section %s must be a struct, got %s", f.Name(), ft.String())
		}
		switch f.Name() {
		case "Path":
			fields, err := extractTypeFields("path", secStruct)
			if err != nil {
				return res, err
			}
			res.Path = fields
		case "Query":
			fields, err := extractTypeFields("query", secStruct)
			if err != nil {
				return res, err
			}
			res.Query = fields
		case "Headers":
			fields, err := extractTypeFields("header", secStruct)
			if err != nil {
				return res, err
			}
			res.Headers = fields
		case "Body":
			fields, err := extractTypeFields("body", secStruct)
			if err != nil {
				return res, err
			}
			res.Body = fields
		default:
			return res, fmt.Errorf("unsupported input section %q", f.Name())
		}
	}
	return res, nil
}

func buildOutputFromTypes(t types.Type) ([]schema.FieldSchema, error) {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil, fmt.Errorf("output type must be a struct, got %s", t.String())
	}
	return extractTypeFields("output", st)
}

func extractTypeFields(location string, st *types.Struct) ([]schema.FieldSchema, error) {
	fields := make([]schema.FieldSchema, 0, st.NumFields())
	for i := range st.NumFields() {
		f := st.Field(i)
		if !f.Exported() {
			continue
		}
		if f.Anonymous() {
			return nil, fmt.Errorf("anonymous embedded field %s.%s is not supported", location, f.Name())
		}
		tag := reflect.StructTag(st.Tag(i))
		rules, err := schema.ParseGoortTag(tag.Get("goort"))
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", location, f.Name(), err)
		}

		wireType, nullable, isSensitive, err := classifyGoType(f.Type())
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", location, f.Name(), err)
		}

		var wireName string
		var stringEncoded bool
		var optional bool
		switch location {
		case "path", "query", "header":
			wireName = tag.Get(location)
			if wireName == "" {
				return nil, fmt.Errorf("%s.%s missing %s struct tag", location, f.Name(), location)
			}
			optional = !rules.Required
		case "body", "output":
			var skip bool
			wireName, stringEncoded, optional, skip = schema.ParseJSONTag(tag.Get("json"), f.Name())
			if skip {
				continue
			}
			if !rules.Required && nullable {
				optional = true
			}
			if location == "output" && !optional {
				optional = false
			}
		}

		fs := schema.FieldSchema{
			GoName:        f.Name(),
			WireName:      wireName,
			Type:          wireType,
			Nullable:      nullable,
			Optional:      optional,
			StringEncoded: stringEncoded,
			Sensitive:     isSensitive,
			Rules:         rules,
		}
		if err := schema.ValidateFieldContract(location, fs); err != nil {
			return nil, err
		}
		fields = append(fields, fs)
	}
	return fields, nil
}

func classifyGoType(t types.Type) (wireType string, nullable bool, isSensitive bool, err error) {
	t = types.Unalias(t)
	if isSensitiveStringType(t) {
		return "sensitive_string", false, true, nil
	}
	if ptr, ok := t.(*types.Pointer); ok {
		elem := types.Unalias(ptr.Elem())
		if b, ok := elem.Underlying().(*types.Basic); ok && b.Kind() == types.String && !isSensitiveStringType(elem) {
			return "string", true, false, nil
		}
		return "", false, false, fmt.Errorf("unsupported pointer type *%s", elem.String())
	}
	if b, ok := t.Underlying().(*types.Basic); ok {
		switch b.Kind() {
		case types.String:
			return "string", false, false, nil
		case types.Bool:
			return "bool", false, false, nil
		case types.Int32:
			return "int32", false, false, nil
		case types.Int64:
			return "int64", false, false, nil
		case types.Int, types.Uint:
			return "", false, false, fmt.Errorf("unsupported type %s (v0.1 rejects int/uint/map/any)", b.Name())
		}
	}
	switch t.Underlying().(type) {
	case *types.Map, *types.Interface:
		return "", false, false, fmt.Errorf("unsupported type %s (v0.1 rejects int/uint/map/any)", t.String())
	default:
		return "", false, false, fmt.Errorf("unsupported type %s", t.String())
	}
}

func isSensitiveStringType(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	if named.Obj().Pkg().Path() != CanonicalPrivacyPkg || named.Obj().Name() != "Sensitive" {
		return false
	}
	args := named.TypeArgs()
	if args == nil || args.Len() != 1 {
		return false
	}
	arg := types.Unalias(args.At(0))
	b, ok := arg.Underlying().(*types.Basic)
	return ok && b.Kind() == types.String
}

// Keep token import referenced if needed for future source location formatting.
var _ = token.NoPos
