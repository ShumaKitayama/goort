package analysis

import (
	"go/ast"
	"go/token"
	"path/filepath"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"golang.org/x/tools/go/analysis"
)

// Analyzer runs package-local GOort static rules using the shared AGC rule engine.
var Analyzer = &analysis.Analyzer{
	Name: "goort",
	Doc:  "Checks GOort package-local privacy, schema, auth, and reliability contracts.",
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	if len(pass.Files) == 0 {
		return nil, nil
	}

	compiledFiles := make([]string, 0, len(pass.Files))
	for _, f := range pass.Files {
		if tf := pass.Fset.File(f.Pos()); tf != nil {
			compiledFiles = append(compiledFiles, tf.Name())
		}
	}

	imports := make(map[string]*agc.LoadedPackage)
	for _, imp := range pass.Pkg.Imports() {
		imports[imp.Path()] = &agc.LoadedPackage{
			PkgPath: imp.Path(),
			Name:    imp.Name(),
			Types:   imp,
		}
	}

	lp := &agc.LoadedPackage{
		PkgPath:         pass.Pkg.Path(),
		Name:            pass.Pkg.Name(),
		CompiledGoFiles: compiledFiles,
		Fset:            pass.Fset,
		Syntax:          pass.Files,
		Types:           pass.Pkg,
		TypesInfo:       pass.TypesInfo,
		Imports:         imports,
	}

	diags := agc.AnalyzePackageLocal("", lp)
	for _, d := range diags {
		pos := findPos(pass.Fset, pass.Files, d.SourceLocation)
		pass.Reportf(pos, "[%s] (%s) %s | remediation: %s", d.RuleID, d.Severity, d.Message, d.Remediation)
	}
	return nil, nil
}

func findPos(fset *token.FileSet, files []*ast.File, loc agc.SourceLocation) token.Pos {
	if loc.File != "" && loc.Line > 0 {
		target := filepath.ToSlash(loc.File)
		for _, f := range files {
			tf := fset.File(f.Pos())
			if tf == nil {
				continue
			}
			if filepath.ToSlash(tf.Name()) == target {
				if loc.Line <= tf.LineCount() {
					lineStart := tf.LineStart(loc.Line)
					if loc.Column > 1 {
						return lineStart + token.Pos(loc.Column-1)
					}
					return lineStart
				}
			}
		}
	}
	return files[0].Package
}
