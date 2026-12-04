package agc

import (
	"go/ast"
	"go/types"
)

// checkPackageUnsafeWithSensitive implements GOORT-PRIV-003:
// warns when a package that references Sensitive[T] also imports "unsafe".
func checkPackageUnsafeWithSensitive(rootDir string, pkg *LoadedPackage) []Diagnostic {
	hasUnsafe := false
	var unsafePos = pkg.Syntax[0].Package
	for _, f := range pkg.Syntax {
		for _, imp := range f.Imports {
			if imp.Path != nil && imp.Path.Value == `"unsafe"` {
				hasUnsafe = true
				unsafePos = imp.Pos()
			}
		}
	}
	if !hasUnsafe {
		return nil
	}

	usesSensitive := false
	for _, obj := range pkg.TypesInfo.Uses {
		if tn, ok := obj.(*types.TypeName); ok && tn.Pkg() != nil {
			p := tn.Pkg().Path()
			if (p == goortPkgPath || p == privacyPkgPath) && tn.Name() == "Sensitive" {
				usesSensitive = true
				break
			}
		}
	}
	if !usesSensitive {
		return nil
	}

	return []Diagnostic{{
		SchemaVersion: GraphVersion,
		RuleID:        "GOORT-PRIV-003",
		Severity:      SeverityWarn,
		Axis:          "privacy",
		Verdict:       VerdictUnknown,
		Evidence: Evidence{
			Kind:        EvidenceStatic,
			Enforcement: EnforcementUnknown,
			Coverage:    "package_imports_and_type_uses",
		},
		SourceLocation: makeSourceLocation(rootDir, pkg.Fset, unsafePos),
		Message:        "Package references Sensitive types while importing unsafe; memory isolation cannot be statically verified.",
		Remediation:    "Remove unsafe usage or isolate Sensitive handling from unsafe code and escalate for security review.",
		NextAction:     ActionEscalateToHuman,
	}}
}

// checkHandlerContextBackground implements GOORT-REL-001:
// warns on direct context.Background() / context.TODO() calls inside a handler body.
func checkHandlerContextBackground(rootDir string, pkg *LoadedPackage, fnDecl *ast.FuncDecl, entrypointID, opID string) []Diagnostic {
	if fnDecl == nil || fnDecl.Body == nil || pkg == nil || pkg.TypesInfo == nil {
		return nil
	}
	var diags []Diagnostic
	ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident := calledIdent(call.Fun)
		if ident == nil {
			return true
		}
		fn, ok := pkg.TypesInfo.Uses[ident].(*types.Func)
		if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "context" {
			return true
		}
		if fn.Name() == "Background" || fn.Name() == "TODO" {
			diags = append(diags, Diagnostic{
				SchemaVersion: GraphVersion,
				RuleID:        "GOORT-REL-001",
				Severity:      SeverityWarn,
				Axis:          "reliability",
				EntrypointID:  entrypointID,
				OperationID:   opID,
				Verdict:       VerdictUnknown,
				Evidence: Evidence{
					Kind:        EvidenceStatic,
					Enforcement: EnforcementUnknown,
					Coverage:    "handler_ast_body_direct_calls",
				},
				SourceLocation: makeSourceLocation(rootDir, pkg.Fset, call.Pos()),
				Message:        "Handler calls context." + fn.Name() + "() directly, which may break request cancellation propagation.",
				Remediation:    "Propagate the handler's request Context instead of creating a detached context.",
				NextAction:     ActionFix,
			})
		}
		return true
	})
	return diags
}
