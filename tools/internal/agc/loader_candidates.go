package agc

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/gcexportdata"
	"golang.org/x/tools/go/packages"
)

// LimitedPackagesLoader (Candidate A) omits NeedDeps from go/packages.Config.
type LimitedPackagesLoader struct{}

func (l LimitedPackagesLoader) Load(dir string, patterns []string, buildFlags []string) ([]*LoadedPackage, error) {
	return l.LoadContext(context.Background(), dir, patterns, buildFlags)
}

func (l LimitedPackagesLoader) LoadContext(ctx context.Context, dir string, patterns []string, buildFlags []string) ([]*LoadedPackage, error) {
	return l.LoadContextWithEnv(ctx, dir, patterns, buildFlags, nil)
}

func (LimitedPackagesLoader) LoadContextWithEnv(ctx context.Context, dir string, patterns []string, buildFlags []string, env []string) ([]*LoadedPackage, error) {
	if err := ctx.Err(); err != nil {
		return nil, LoadError{Err: err}
	}
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	fset := token.NewFileSet()
	cfg := &packages.Config{
		Context: ctx,
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedTypes |
			packages.NeedSyntax |
			packages.NeedTypesInfo,
		Dir:        dir,
		Fset:       fset,
		BuildFlags: buildFlags,
		Env:        env,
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

	out := make([]*LoadedPackage, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, convert(p))
	}
	return out, nil
}

// ExportDataLoader (Candidate B) uses `go list -json -compiled -export -deps` +
// `go/parser` + `go/types` + `gcexportdata` with a single-session shared package map.
type ExportDataLoader struct {
	// TargetFilter optionally restricts which packages are parsed/type-checked from source
	// (keyed by PkgPath). When nil, all non-stdlib target packages matched by patterns are loaded.
	TargetFilter map[string]bool
}

type goListPkg struct {
	Dir             string            `json:"Dir"`
	ImportPath      string            `json:"ImportPath"`
	Name            string            `json:"Name"`
	Standard        bool              `json:"Standard"`
	Export          string            `json:"Export"`
	CompiledGoFiles []string          `json:"CompiledGoFiles"`
	Imports         []string          `json:"Imports"`
	ImportMap       map[string]string `json:"ImportMap"`
	Match           []string          `json:"Match"`
	Error           *struct {
		Err string `json:"Err"`
	} `json:"Error"`
}

func (l ExportDataLoader) Load(dir string, patterns []string, buildFlags []string) ([]*LoadedPackage, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	args := make([]string, 0, 5+len(buildFlags)+len(patterns))
	args = append(args, "list", "-json", "-compiled", "-export", "-deps")
	args = append(args, buildFlags...)
	args = append(args, patterns...)

	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, LoadError{Err: fmt.Errorf("go list: %s", msg)}
	}

	pkgByPath, roots, err := decodeGoListStream(stdout.Bytes())
	if err != nil {
		return nil, LoadError{Err: err}
	}
	if len(roots) == 0 {
		return nil, LoadError{Err: fmt.Errorf("no packages matched %v", patterns)}
	}

	// Determine which packages need source parse + typecheck:
	// All matched root packages (and any internal workspace dependency if TargetFilter is nil).
	rootSet := make(map[string]bool, len(roots))
	for _, r := range roots {
		rootSet[r.ImportPath] = true
	}

	fset := token.NewFileSet()
	sharedTypes := make(map[string]*types.Package)
	loaded := make(map[string]*LoadedPackage)

	var loadPkg func(importPath string) (*LoadedPackage, error)
	loadPkg = func(importPath string) (*LoadedPackage, error) {
		if lp, ok := loaded[importPath]; ok {
			return lp, nil
		}
		gp, ok := pkgByPath[importPath]
		if !ok {
			return nil, fmt.Errorf("missing package metadata for %s", importPath)
		}
		if gp.Error != nil {
			return nil, fmt.Errorf("%s: %s", importPath, gp.Error.Err)
		}

		needSource := rootSet[importPath]
		if l.TargetFilter != nil {
			needSource = l.TargetFilter[importPath]
		}

		absFiles := make([]string, len(gp.CompiledGoFiles))
		for i, f := range gp.CompiledGoFiles {
			if filepath.IsAbs(f) {
				absFiles[i] = f
			} else {
				absFiles[i] = filepath.Join(gp.Dir, f)
			}
		}
		lp := &LoadedPackage{
			PkgPath:         gp.ImportPath,
			Name:            gp.Name,
			CompiledGoFiles: absFiles,
			Fset:            fset,
			Imports:         make(map[string]*LoadedPackage, len(gp.Imports)),
		}
		// Pre-register to break any hypothetical cycle (Go forbids import cycles anyway).
		loaded[importPath] = lp

		for _, rawImp := range gp.Imports {
			if rawImp == "C" || rawImp == "unsafe" {
				continue
			}
			resolvedImp := rawImp
			if mapped, ok := gp.ImportMap[rawImp]; ok {
				resolvedImp = mapped
			}
			impLP, err := loadPkg(resolvedImp)
			if err != nil {
				return nil, err
			}
			lp.Imports[rawImp] = impLP
		}

		if !needSource {
			// Load *types.Package from export data if available.
			if tp, err := readExportData(gp, fset, sharedTypes); err == nil && tp != nil {
				lp.Types = tp
				return lp, nil
			}
			// Fallback to source if export data is missing (rare, e.g. empty/special package).
		}

		if err := parseAndTypeCheck(gp, lp, fset, sharedTypes, pkgByPath); err != nil {
			return nil, err
		}
		return lp, nil
	}

	out := make([]*LoadedPackage, 0, len(roots))
	for _, r := range roots {
		lp, err := loadPkg(r.ImportPath)
		if err != nil {
			return nil, LoadError{Err: err}
		}
		out = append(out, lp)
	}
	return out, nil
}

func decodeGoListStream(data []byte) (map[string]*goListPkg, []*goListPkg, error) {
	byPath := make(map[string]*goListPkg)
	var roots []*goListPkg

	// `go list -json` outputs concatenated JSON objects separated by whitespace.
	dec := bytes.TrimSpace(data)
	for len(dec) > 0 {
		end := findJSONObjectEnd(dec)
		if end <= 0 {
			return nil, nil, fmt.Errorf("invalid go list json stream")
		}
		var gp goListPkg
		if err := json.Unmarshal(dec[:end], &gp); err != nil {
			return nil, nil, fmt.Errorf("unmarshal go list json: %w", err)
		}
		if gp.Error != nil {
			return nil, nil, fmt.Errorf("go list error in %s: %s", gp.ImportPath, gp.Error.Err)
		}
		byPath[gp.ImportPath] = &gp
		if len(gp.Match) > 0 {
			roots = append(roots, &gp)
		}
		dec = bytes.TrimSpace(dec[end:])
	}
	return byPath, roots, nil
}

func findJSONObjectEnd(b []byte) int {
	depth := 0
	inStr := false
	escaped := false
	for i, c := range b {
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

type exportImporter struct {
	fset        *token.FileSet
	sharedTypes map[string]*types.Package
	pkgByPath   map[string]*goListPkg
	current     *goListPkg
}

func (imp *exportImporter) Import(path string) (*types.Package, error) {
	return imp.ImportFrom(path, "", 0)
}

func (imp *exportImporter) ImportFrom(path, _ string, _ types.ImportMode) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	resolved := path
	if imp.current != nil {
		if mapped, ok := imp.current.ImportMap[path]; ok {
			resolved = mapped
		}
	}
	if tp, ok := imp.sharedTypes[resolved]; ok && tp.Complete() {
		return tp, nil
	}
	gp, ok := imp.pkgByPath[resolved]
	if !ok {
		return nil, fmt.Errorf("package %s not found in go list graph", resolved)
	}
	tp, err := readExportData(gp, imp.fset, imp.sharedTypes)
	if err != nil {
		return nil, err
	}
	return tp, nil
}

func readExportData(gp *goListPkg, fset *token.FileSet, sharedTypes map[string]*types.Package) (*types.Package, error) {
	if tp, ok := sharedTypes[gp.ImportPath]; ok && tp.Complete() {
		return tp, nil
	}
	if gp.Export == "" {
		return nil, fmt.Errorf("no export file for %s", gp.ImportPath)
	}
	f, err := os.Open(gp.Export)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r, err := gcexportdata.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("gcexportdata.NewReader(%s): %w", gp.ImportPath, err)
	}
	tp, err := gcexportdata.Read(r, fset, sharedTypes, gp.ImportPath)
	if err != nil {
		return nil, fmt.Errorf("gcexportdata.Read(%s): %w", gp.ImportPath, err)
	}
	sharedTypes[gp.ImportPath] = tp
	return tp, nil
}

func parseAndTypeCheck(gp *goListPkg, lp *LoadedPackage, fset *token.FileSet, sharedTypes map[string]*types.Package, pkgByPath map[string]*goListPkg) error {
	files := make([]*ast.File, 0, len(lp.CompiledGoFiles))
	for _, filename := range lp.CompiledGoFiles {
		af, err := parser.ParseFile(fset, filename, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parse %s: %w", filename, err)
		}
		files = append(files, af)
	}
	lp.Syntax = files

	info := &types.Info{
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Instances:  make(map[*ast.Ident]types.Instance),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Implicits:  make(map[ast.Node]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
		Scopes:     make(map[ast.Node]*types.Scope),
	}
	cfg := &types.Config{
		Importer: &exportImporter{
			fset:        fset,
			sharedTypes: sharedTypes,
			pkgByPath:   pkgByPath,
			current:     gp,
		},
	}
	tp, err := cfg.Check(gp.ImportPath, fset, files, info)
	if err != nil {
		return fmt.Errorf("typecheck %s: %w", gp.ImportPath, err)
	}
	sharedTypes[gp.ImportPath] = tp
	lp.Types = tp
	lp.TypesInfo = info
	return nil
}

// Unused import guard for io/filepath/slices if needed later
var _ = io.EOF
var _ = filepath.Join
var _ = slices.Sort[[]string]
