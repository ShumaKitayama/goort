package agc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"go/build"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// BuildContext captures the deterministic build environment affecting AGC analysis.
type BuildContext struct {
	GoVersion        string   `json:"go_version"`
	GOOS             string   `json:"goos"`
	GOARCH           string   `json:"goarch"`
	CGOEnabled       string   `json:"cgo_enabled"`
	BuildFlags       []string `json:"build_flags,omitempty"`
	Patterns         []string `json:"patterns,omitempty"`
	Dir              string   `json:"dir"`
	WorkspaceRoot    string   `json:"workspace_root"`
	GoModPath        string   `json:"go_mod_path,omitempty"`
	GoModHash        string   `json:"go_mod_hash,omitempty"`
	GoSumPath        string   `json:"go_sum_path,omitempty"`
	GoSumHash        string   `json:"go_sum_hash,omitempty"`
	GoWorkPath       string   `json:"go_work_path,omitempty"`
	GoWorkHash       string   `json:"go_work_hash,omitempty"`
	GoWorkSumHash    string   `json:"go_work_sum_hash,omitempty"`
	GoWorkMode       string   `json:"go_work_mode,omitempty"`
	GoFlagsEnv       string   `json:"goflags_env,omitempty"`
	GoExperiment     string   `json:"goexperiment,omitempty"`
	GoEnv            string   `json:"goenv,omitempty"`
	GoEnvHash        string   `json:"goenv_hash,omitempty"`
	GoPackagesDriver string   `json:"gopackagesdriver,omitempty"`
	HasVendor        bool     `json:"has_vendor,omitzero"`
	LocalReplaceHash string   `json:"local_replace_hash,omitempty"`
	UntrackedReplace bool     `json:"untracked_replace,omitzero"`
}

// ResolveBuildContext resolves the deterministic BuildContext for dir, patterns, and buildFlags.
func ResolveBuildContext(dir string, patterns []string, buildFlags []string) (BuildContext, error) {
	return ResolveBuildContextWithEnv(dir, patterns, buildFlags, nil)
}

// ResolveBuildContextWithEnv uses the Go subprocess environment when explicitly supplied.
func ResolveBuildContextWithEnv(dir string, patterns []string, buildFlags, env []string) (BuildContext, error) {
	getenv := os.Getenv
	if env != nil {
		values := make(map[string]string, len(env))
		for _, entry := range env {
			if key, value, ok := strings.Cut(entry, "="); ok {
				values[key] = value
			}
		}
		getenv = func(key string) string { return values[key] }
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return BuildContext{}, err
	}
	if realDir, err := filepath.EvalSymlinks(absDir); err == nil {
		absDir = realDir
	}

	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}

	goos := getenv("GOOS")
	if goos == "" {
		goos = build.Default.GOOS
	}
	goarch := getenv("GOARCH")
	if goarch == "" {
		goarch = build.Default.GOARCH
	}
	cgo := getenv("CGO_ENABLED")
	if cgo == "" {
		if build.Default.CgoEnabled {
			cgo = "1"
		} else {
			cgo = "0"
		}
	}

	goWorkMode := getenv("GOWORK")
	var goWorkPath, goModPath, goSumPath string
	var wsRoot string

	cur := absDir
	for {
		if goWorkPath == "" && goWorkMode != "off" {
			cand := filepath.Join(cur, "go.work")
			if _, err := os.Stat(cand); err == nil {
				goWorkPath = cand
			}
		}
		if goModPath == "" {
			cand := filepath.Join(cur, "go.mod")
			if _, err := os.Stat(cand); err == nil {
				goModPath = cand
				sumCand := filepath.Join(cur, "go.sum")
				if _, err := os.Stat(sumCand); err == nil {
					goSumPath = sumCand
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	if goWorkMode != "" && goWorkMode != "off" && filepath.IsAbs(goWorkMode) {
		goWorkPath = goWorkMode
	}

	switch {
	case goWorkPath != "":
		wsRoot = filepath.Dir(goWorkPath)
	case goModPath != "":
		wsRoot = filepath.Dir(goModPath)
	default:
		wsRoot = absDir
	}

	goEnv := getenv("GOENV")
	goFlagsEnv := getenv("GOFLAGS")
	hasVendor := false
	for _, f := range buildFlags {
		if f == "-mod=vendor" {
			hasVendor = true
		}
	}
	if strings.Contains(goFlagsEnv, "-mod=vendor") {
		hasVendor = true
	}
	if _, err := os.Stat(filepath.Join(wsRoot, "vendor")); err == nil {
		hasVendor = true
	}

	var goWorkSumHash string
	if goWorkPath != "" {
		goWorkSumHash = hashFileIfExists(goWorkPath + ".sum")
	}

	localRepHash, untrackedRep := hashLocalReplaces(goModPath, goWorkPath)

	bc := BuildContext{
		GoVersion:        runtime.Version(),
		GOOS:             goos,
		GOARCH:           goarch,
		CGOEnabled:       cgo,
		BuildFlags:       slices.Clone(buildFlags),
		Patterns:         slices.Clone(patterns),
		Dir:              absDir,
		WorkspaceRoot:    wsRoot,
		GoModPath:        goModPath,
		GoModHash:        hashFileIfExists(goModPath),
		GoSumPath:        goSumPath,
		GoSumHash:        hashFileIfExists(goSumPath),
		GoWorkPath:       goWorkPath,
		GoWorkHash:       hashFileIfExists(goWorkPath),
		GoWorkSumHash:    goWorkSumHash,
		GoWorkMode:       goWorkMode,
		GoFlagsEnv:       goFlagsEnv,
		GoExperiment:     getenv("GOEXPERIMENT"),
		GoEnv:            goEnv,
		GoEnvHash:        hashFileIfExists(goEnv),
		GoPackagesDriver: getenv("GOPACKAGESDRIVER"),
		HasVendor:        hasVendor,
		LocalReplaceHash: localRepHash,
		UntrackedReplace: untrackedRep,
	}
	return bc, nil
}

// Cacheable reports whether this BuildContext is safe for incremental caching.
func (bc BuildContext) Cacheable() (bool, string) {
	for _, f := range bc.BuildFlags {
		if strings.HasPrefix(f, "-overlay") || strings.HasPrefix(f, "--overlay") {
			return false, "unsupported build flag: -overlay"
		}
		if strings.HasPrefix(f, "-toolexec") || strings.HasPrefix(f, "--toolexec") {
			return false, "unsupported build flag: -toolexec"
		}
		if strings.HasPrefix(f, "-modfile") || strings.HasPrefix(f, "--modfile") {
			return false, "unsupported build flag: -modfile"
		}
	}
	if bc.GoFlagsEnv != "" {
		for _, tok := range strings.Fields(bc.GoFlagsEnv) {
			if strings.HasPrefix(tok, "-overlay") || strings.HasPrefix(tok, "-toolexec") || strings.HasPrefix(tok, "-modfile") {
				return false, "unsupported GOFLAGS: " + tok
			}
		}
	}
	if bc.GoPackagesDriver != "" && bc.GoPackagesDriver != "off" {
		return false, "unsupported GOPACKAGESDRIVER: " + bc.GoPackagesDriver
	}
	if bc.HasVendor {
		return false, "vendor mode or vendor/ directory present (fallback-fresh)"
	}
	if bc.UntrackedReplace {
		return false, "untracked local replace target (fallback-fresh)"
	}
	if bc.GoWorkMode != "" && bc.GoWorkMode != "off" {
		rel, err := filepath.Rel(bc.WorkspaceRoot, bc.GoWorkMode)
		if err != nil || strings.HasPrefix(rel, "..") {
			return false, "external GOWORK outside workspace"
		}
	}
	return true, ""
}

// Digest returns a deterministic length-prefixed SHA-256 digest of the BuildContext.
func (bc BuildContext) Digest() string {
	h := sha256.New()
	writeLenStr(h, "v2-buildctx")
	writeLenStr(h, bc.GoVersion)
	writeLenStr(h, bc.GOOS)
	writeLenStr(h, bc.GOARCH)
	writeLenStr(h, bc.CGOEnabled)
	writeLenSlice(h, bc.BuildFlags)
	writeLenSlice(h, bc.Patterns)
	writeLenStr(h, bc.Dir)
	writeLenStr(h, bc.WorkspaceRoot)
	writeLenStr(h, bc.GoModHash)
	writeLenStr(h, bc.GoSumHash)
	writeLenStr(h, bc.GoWorkHash)
	writeLenStr(h, bc.GoWorkSumHash)
	writeLenStr(h, bc.GoWorkMode)
	writeLenStr(h, bc.GoFlagsEnv)
	writeLenStr(h, bc.GoExperiment)
	writeLenStr(h, bc.GoEnv)
	writeLenStr(h, bc.GoEnvHash)
	writeLenStr(h, bc.LocalReplaceHash)
	return hex.EncodeToString(h.Sum(nil))
}

func hashLocalReplaces(goModPath, goWorkPath string) (string, bool) {
	var targets []string
	for _, modFile := range []string{goModPath, goWorkPath} {
		if modFile == "" {
			continue
		}
		data, err := os.ReadFile(modFile)
		if err != nil {
			continue
		}
		baseDir := filepath.Dir(modFile)
		for line := range strings.SplitSeq(string(data), "\n") {
			line = strings.TrimSpace(line)
			if i := strings.Index(line, "//"); i >= 0 {
				line = strings.TrimSpace(line[:i])
			}
			_, rhs, ok := strings.Cut(line, "=>")
			if !ok {
				continue
			}
			fields := strings.Fields(strings.TrimSpace(rhs))
			if len(fields) != 1 {
				// Versioned module replace (not local path)
				continue
			}
			target := fields[0]
			if !strings.HasPrefix(target, ".") && !filepath.IsAbs(target) && !strings.Contains(target, string(filepath.Separator)) {
				continue
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(baseDir, target)
			}
			targets = append(targets, filepath.Clean(target))
		}
	}
	if len(targets) == 0 {
		return "", false
	}
	slices.Sort(targets)
	targets = slices.Compact(targets)

	h := sha256.New()
	fileCount := 0
	for _, tgt := range targets {
		writeLenStr(h, tgt)
		err := filepath.WalkDir(tgt, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == ".goort" || name == "node_modules" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") && d.Name() != "go.mod" {
				return nil
			}
			fileCount++
			if fileCount > 500 {
				return fs.SkipAll
			}
			writeLenStr(h, path)
			writeLenStr(h, hashFileIfExists(path))
			return nil
		})
		if err != nil || fileCount > 500 {
			return "", true
		}
	}
	return hex.EncodeToString(h.Sum(nil)), false
}

func writeLenStr(w io.Writer, s string) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(len(s)))
	_, _ = w.Write(buf[:])
	_, _ = io.WriteString(w, s)
}

func writeLenSlice(w io.Writer, ss []string) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(len(ss)))
	_, _ = w.Write(buf[:])
	for _, s := range ss {
		writeLenStr(w, s)
	}
}

func hashFileIfExists(path string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
