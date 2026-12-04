package agc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"go/build"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// BuildContext captures the deterministic build environment affecting AGC analysis.
type BuildContext struct {
	GoVersion     string   `json:"go_version"`
	GOOS          string   `json:"goos"`
	GOARCH        string   `json:"goarch"`
	CGOEnabled    string   `json:"cgo_enabled"`
	BuildFlags    []string `json:"build_flags,omitempty"`
	Patterns      []string `json:"patterns,omitempty"`
	Dir           string   `json:"dir"`
	WorkspaceRoot string   `json:"workspace_root"`
	GoModPath     string   `json:"go_mod_path,omitempty"`
	GoModHash     string   `json:"go_mod_hash,omitempty"`
	GoSumPath     string   `json:"go_sum_path,omitempty"`
	GoSumHash     string   `json:"go_sum_hash,omitempty"`
	GoWorkPath    string   `json:"go_work_path,omitempty"`
	GoWorkHash    string   `json:"go_work_hash,omitempty"`
	GoWorkMode    string   `json:"go_work_mode,omitempty"`
	GoFlagsEnv    string   `json:"goflags_env,omitempty"`
	GoExperiment  string   `json:"goexperiment,omitempty"`
}

// ResolveBuildContext resolves the deterministic BuildContext for dir, patterns, and buildFlags.
func ResolveBuildContext(dir string, patterns []string, buildFlags []string) (BuildContext, error) {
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

	goos := os.Getenv("GOOS")
	if goos == "" {
		goos = build.Default.GOOS
	}
	goarch := os.Getenv("GOARCH")
	if goarch == "" {
		goarch = build.Default.GOARCH
	}
	cgo := os.Getenv("CGO_ENABLED")
	if cgo == "" {
		if build.Default.CgoEnabled {
			cgo = "1"
		} else {
			cgo = "0"
		}
	}

	goWorkMode := os.Getenv("GOWORK")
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

	bc := BuildContext{
		GoVersion:     runtime.Version(),
		GOOS:          goos,
		GOARCH:        goarch,
		CGOEnabled:    cgo,
		BuildFlags:    slices.Clone(buildFlags),
		Patterns:      slices.Clone(patterns),
		Dir:           absDir,
		WorkspaceRoot: wsRoot,
		GoModPath:     goModPath,
		GoModHash:     hashFileIfExists(goModPath),
		GoSumPath:     goSumPath,
		GoSumHash:     hashFileIfExists(goSumPath),
		GoWorkPath:    goWorkPath,
		GoWorkHash:    hashFileIfExists(goWorkPath),
		GoWorkMode:    goWorkMode,
		GoFlagsEnv:    os.Getenv("GOFLAGS"),
		GoExperiment:  os.Getenv("GOEXPERIMENT"),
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
	writeLenStr(h, "v1-buildctx")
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
	writeLenStr(h, bc.GoWorkMode)
	writeLenStr(h, bc.GoFlagsEnv)
	writeLenStr(h, bc.GoExperiment)
	return hex.EncodeToString(h.Sum(nil))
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
