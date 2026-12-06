package agc

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// LoadedPackage decouples the AGC core from *packages.Package so P0c-2 can swap
// or benchmark alternative loaders without altering extraction or rule logic.
type LoadedPackage struct {
	PkgPath         string
	Name            string
	CompiledGoFiles []string
	Fset            *token.FileSet
	Syntax          []*ast.File
	Types           *types.Package
	TypesInfo       *types.Info
	Imports         map[string]*LoadedPackage
}

// Loader loads Go packages for static analysis without building or executing target code.
type Loader interface {
	Load(dir string, patterns []string, buildFlags []string) ([]*LoadedPackage, error)
}

// LoadError indicates a go/packages load failure or Go syntax/type error (Exit Code 2).
type LoadError struct {
	Err error
}

func (e LoadError) Error() string {
	return e.Err.Error()
}

func (e LoadError) Unwrap() error {
	return e.Err
}

// FreshPackagesLoader performs a fresh, uncached go/packages load.
type FreshPackagesLoader struct {
	Env []string
}

func (l FreshPackagesLoader) Load(dir string, patterns []string, buildFlags []string) ([]*LoadedPackage, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	fset := token.NewFileSet()
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedDeps |
			packages.NeedTypes |
			packages.NeedSyntax |
			packages.NeedTypesInfo,
		Dir:        dir,
		Fset:       fset,
		BuildFlags: buildFlags,
		Env:        l.Env,
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, LoadError{Err: fmt.Errorf("packages.Load: %w", err)}
	}
	if len(pkgs) == 0 {
		return nil, LoadError{Err: fmt.Errorf("no packages matched %v", patterns)}
	}

	var errs []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			errs = append(errs, e.Error())
		}
	})
	if len(errs) > 0 {
		return nil, LoadError{Err: fmt.Errorf("go/packages errors: %s", strings.Join(errs, "; "))}
	}

	cache := make(map[*packages.Package]*LoadedPackage)
	var convert func(p *packages.Package) *LoadedPackage
	convert = func(p *packages.Package) *LoadedPackage {
		if lp, ok := cache[p]; ok {
			return lp
		}
		lp := &LoadedPackage{
			PkgPath:         p.PkgPath,
			Name:            p.Name,
			CompiledGoFiles: p.CompiledGoFiles,
			Fset:            fset,
			Syntax:          p.Syntax,
			Types:           p.Types,
			TypesInfo:       p.TypesInfo,
			Imports:         make(map[string]*LoadedPackage, len(p.Imports)),
		}
		cache[p] = lp
		for k, imp := range p.Imports {
			lp.Imports[k] = convert(imp)
		}
		return lp
	}

	out := make([]*LoadedPackage, len(pkgs))
	for i, p := range pkgs {
		out[i] = convert(p)
	}
	return out, nil
}
