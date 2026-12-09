package sdkgen

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const maxToolOutputBytes = 16 << 20 // 16 MiB

// GenerateOutput captures the operations and validation metadata emitted by generate.mjs.
type GenerateOutput struct {
	Operations                []OperationMapping        `json:"operations"`
	RuntimeRequestValidation  string                    `json:"runtimeRequestValidation"`
	RuntimeResponseValidation string                    `json:"runtimeResponseValidation"`
	ValidationCoverage        []ValidationCoverageEntry `json:"validationCoverage"`
	DecoderPolicy             DecoderPolicy             `json:"decoderPolicy"`
}

// ToolchainRunner abstracts the pinned Node + @hey-api/openapi-ts toolchain.
type ToolchainRunner interface {
	Probe(ctx context.Context) (GeneratorMeta, error)
	Generate(ctx context.Context, openapiJSON []byte, outDir string) (GenerateOutput, error)
}

// NodeRunner executes the pinned local tools/sdkgen/generate.mjs without npm/npx or shell.
type NodeRunner struct {
	ToolchainDir string
	NodeBin      string
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, fmt.Errorf("toolchain output exceeded %d byte limit", l.max)
	}
	return l.buf.Write(p)
}

func resolveToolchainDir(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", fmt.Errorf("resolve toolchain dir: %w", err)
		}
		return abs, nil
	}
	if env := strings.TrimSpace(os.Getenv("GOORT_SDKGEN_DIR")); env != "" {
		abs, err := filepath.Abs(env)
		if err != nil {
			return "", fmt.Errorf("resolve GOORT_SDKGEN_DIR: %w", err)
		}
		return abs, nil
	}
	for _, defaultInstalled := range []string{"/tmp/goort-p1a4-tools", "/tmp/goort-p1a3-tools"} {
		if _, err := os.Stat(filepath.Join(defaultInstalled, "node_modules", "@hey-api", "openapi-ts", "package.json")); err == nil {
			if _, vErr := os.Stat(filepath.Join(defaultInstalled, "node_modules", "valibot", "package.json")); vErr == nil {
				return defaultInstalled, nil
			}
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd: %w", err)
	}
	cur := wd
	for {
		cand := filepath.Join(cur, "tools", "sdkgen", "generate.mjs")
		if _, err := os.Stat(cand); err == nil {
			return filepath.Dir(cand), nil
		}
		candAlt := filepath.Join(cur, "sdkgen", "generate.mjs")
		if _, err := os.Stat(candAlt); err == nil {
			return filepath.Dir(candAlt), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", errors.New("sdkgen toolchain directory not found; set --toolchain-dir or GOORT_SDKGEN_DIR")
}

func checkRegularNoSymlink(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlink toolchain file %s", path)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("toolchain file %s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func resolveNodeBin(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", fmt.Errorf("resolve node binary: %w", err)
		}
		info, err := os.Lstat(abs)
		if err != nil {
			return "", fmt.Errorf("stat node binary: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlink node binary %s", abs)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return "", fmt.Errorf("node binary %s is not executable", abs)
		}
		return abs, nil
	}
	p, err := exec.LookPath("node")
	if err != nil {
		return "", fmt.Errorf("node binary not found on PATH: %w", err)
	}
	return p, nil
}

func (r NodeRunner) validateToolchain() (dir, nodeBin, lockSHA, cfgSHA, scriptSHA, combinedDigest string, err error) {
	dir, err = resolveToolchainDir(r.ToolchainDir)
	if err != nil {
		return "", "", "", "", "", "", err
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return "", "", "", "", "", "", fmt.Errorf("stat toolchain dir: %w", err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
		return "", "", "", "", "", "", fmt.Errorf("invalid toolchain dir %s", dir)
	}

	if _, err := checkRegularNoSymlink(filepath.Join(dir, "package.json")); err != nil {
		return "", "", "", "", "", "", err
	}
	lockSHA, err = checkRegularNoSymlink(filepath.Join(dir, "package-lock.json"))
	if err != nil {
		return "", "", "", "", "", "", fmt.Errorf("missing or invalid package-lock.json: %w", err)
	}
	if !strings.EqualFold(lockSHA, PinnedLockfileSHA256) {
		return "", "", "", "", "", "", fmt.Errorf("sdkgen package-lock.json sha256 mismatch: got %s want %s", lockSHA, PinnedLockfileSHA256)
	}
	cfgSHA, err = checkRegularNoSymlink(filepath.Join(dir, "config.json"))
	if err != nil {
		return "", "", "", "", "", "", fmt.Errorf("missing or invalid config.json: %w", err)
	}
	if !strings.EqualFold(cfgSHA, PinnedConfigSHA256) {
		return "", "", "", "", "", "", fmt.Errorf("sdkgen config.json sha256 mismatch: got %s want %s", cfgSHA, PinnedConfigSHA256)
	}
	scriptSHA, err = checkRegularNoSymlink(filepath.Join(dir, "generate.mjs"))
	if err != nil {
		return "", "", "", "", "", "", fmt.Errorf("missing or invalid generate.mjs: %w", err)
	}
	if !strings.EqualFold(scriptSHA, PinnedScriptSHA256) {
		return "", "", "", "", "", "", fmt.Errorf("sdkgen generate.mjs sha256 mismatch: got %s want %s", scriptSHA, PinnedScriptSHA256)
	}

	heyPkgPath := filepath.Join(dir, "node_modules", "@hey-api", "openapi-ts", "package.json")
	if _, err := os.Stat(heyPkgPath); err != nil {
		return "", "", "", "", "", "", fmt.Errorf("pinned @hey-api/openapi-ts not installed in %s (run npm ci --prefix %s --ignore-scripts): %w", dir, dir, err)
	}
	valibotPkgPath := filepath.Join(dir, "node_modules", "valibot", "package.json")
	if _, err := os.Stat(valibotPkgPath); err != nil {
		return "", "", "", "", "", "", fmt.Errorf("pinned valibot not installed in %s (run npm ci --prefix %s --ignore-scripts): %w", dir, dir, err)
	}
	nmSHA, err := ComputeNodeModulesTreeSHA256(dir)
	if err != nil {
		return "", "", "", "", "", "", fmt.Errorf("verify installed node_modules tree: %w", err)
	}
	if !strings.EqualFold(nmSHA, PinnedNodeModulesTreeSHA256) {
		return "", "", "", "", "", "", fmt.Errorf("sdkgen node_modules tree sha256 mismatch: got %s want %s", nmSHA, PinnedNodeModulesTreeSHA256)
	}

	nodeBin, err = resolveNodeBin(r.NodeBin)
	if err != nil {
		return "", "", "", "", "", "", err
	}

	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00", lockSHA, cfgSHA, scriptSHA)
	combinedDigest = hex.EncodeToString(h.Sum(nil))
	return dir, nodeBin, lockSHA, cfgSHA, scriptSHA, combinedDigest, nil
}

// VerifyPinnedTSC verifies the pinned TypeScript compiler entrypoint and library
// against their expected SHA-256 digests before any child process is spawned (Issue #21).
func VerifyPinnedTSC(toolchainDir string) (string, error) {
	dir, err := resolveToolchainDir(toolchainDir)
	if err != nil {
		return "", err
	}
	tscEntry := filepath.Join(dir, "node_modules", "typescript", "bin", "tsc")
	entrySHA, err := checkRegularNoSymlink(tscEntry)
	if err != nil {
		return "", fmt.Errorf("invalid pinned tsc entrypoint %s: %w", tscEntry, err)
	}
	if !strings.EqualFold(entrySHA, PinnedTSCEntrySHA256) {
		return "", fmt.Errorf("tsc entrypoint sha256 mismatch: got %s want %s", entrySHA, PinnedTSCEntrySHA256)
	}
	tscLib := filepath.Join(dir, "node_modules", "typescript", "lib", "tsc.js")
	libSHA, err := checkRegularNoSymlink(tscLib)
	if err != nil {
		return "", fmt.Errorf("invalid pinned tsc library %s: %w", tscLib, err)
	}
	if !strings.EqualFold(libSHA, PinnedTSCLibSHA256) {
		return "", fmt.Errorf("tsc library sha256 mismatch: got %s want %s", libSHA, PinnedTSCLibSHA256)
	}
	nmSHA, err := ComputeNodeModulesTreeSHA256(dir)
	if err != nil {
		return "", fmt.Errorf("verify installed node_modules tree: %w", err)
	}
	if !strings.EqualFold(nmSHA, PinnedNodeModulesTreeSHA256) {
		return "", fmt.Errorf("tsc node_modules tree sha256 mismatch: got %s want %s", nmSHA, PinnedNodeModulesTreeSHA256)
	}
	return tscEntry, nil
}

// ComputeNodeModulesTreeSHA256 computes a deterministic SHA-256 over all regular files
// inside <toolchainDir>/node_modules (excluding npm's .bin shims and .package-lock.json),
// rejecting any symlinks so tampered compiler/generator dependencies are caught before spawn.
func ComputeNodeModulesTreeSHA256(toolchainDir string) (string, error) {
	dir, err := resolveToolchainDir(toolchainDir)
	if err != nil {
		return "", err
	}
	nmRoot := filepath.Join(dir, "node_modules")
	info, err := os.Lstat(nmRoot)
	if err != nil {
		return "", fmt.Errorf("stat node_modules: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("refusing non-directory or symlink node_modules: %s", nmRoot)
	}

	var relPaths []string
	err = filepath.WalkDir(nmRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(nmRoot, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if d.IsDir() {
			if slash == ".bin" {
				return fs.SkipDir
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing symlinked directory in node_modules: %s", slash)
			}
			return nil
		}
		if slash == ".package-lock.json" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlinked file in node_modules: %s", slash)
		}
		if d.Type().IsRegular() {
			relPaths = append(relPaths, slash)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(relPaths)

	h := sha256.New()
	_, _ = h.Write([]byte("goort.sdkgen.node_modules/v1\n"))
	for _, rel := range relPaths {
		full := filepath.Join(nmRoot, filepath.FromSlash(rel))
		f, err := os.Open(full)
		if err != nil {
			return "", fmt.Errorf("open %s: %w", rel, err)
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return "", fmt.Errorf("stat %s: %w", rel, err)
		}
		_, _ = fmt.Fprintf(h, "%d:%s\x00%d:", len(rel), rel, st.Size())
		if _, err := io.Copy(h, f); err != nil {
			_ = f.Close()
			return "", fmt.Errorf("hash %s: %w", rel, err)
		}
		_ = f.Close()
		_, _ = h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func makeIsolatedTempDir() (string, error) {
	dir, err := os.MkdirTemp("", "goort-sdkgen-*")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func sanitizedNodeEnv(nodeBin, tmpDir string) []string {
	nodeDir := filepath.Dir(nodeBin)
	return []string{
		"PATH=" + nodeDir + ":/usr/bin:/bin",
		"HOME=" + tmpDir,
		"TMPDIR=" + tmpDir,
		"LC_ALL=C",
		"NO_COLOR=1",
		"NODE_OPTIONS=",
	}
}

func runNodeCmd(ctx context.Context, nodeBin, workDir, tmpDir string, args ...string) ([]byte, []byte, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultCmdTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, nodeBin, args...)
	cmd.Dir = workDir
	cmd.Env = sanitizedNodeEnv(nodeBin, tmpDir)
	var stdout, stderr limitedBuffer
	stdout.max = maxToolOutputBytes
	stderr.max = maxToolOutputBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if ctx.Err() != nil {
		return stdout.buf.Bytes(), stderr.buf.Bytes(), ctx.Err()
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.buf.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.buf.Bytes(), stderr.buf.Bytes(), fmt.Errorf("sdkgen node process failed: %s", msg)
	}
	return stdout.buf.Bytes(), stderr.buf.Bytes(), nil
}

// Probe verifies the pinned local Node + @hey-api/openapi-ts toolchain.
func (r NodeRunner) Probe(ctx context.Context) (GeneratorMeta, error) {
	dir, nodeBin, lockSHA, cfgSHA, scriptSHA, combined, err := r.validateToolchain()
	if err != nil {
		return GeneratorMeta{}, err
	}
	tmpDir, err := makeIsolatedTempDir()
	if err != nil {
		return GeneratorMeta{}, err
	}
	defer os.RemoveAll(tmpDir)

	stdout, _, err := runNodeCmd(ctx, nodeBin, dir, tmpDir, filepath.Join(dir, "generate.mjs"), "--probe")
	if err != nil {
		return GeneratorMeta{}, err
	}
	var probe struct {
		Package           string `json:"package"`
		Version           string `json:"version"`
		TypeScriptVersion string `json:"typescriptVersion"`
		ValidatorPackage  string `json:"validatorPackage"`
		ValidatorVersion  string `json:"validatorVersion"`
		NodeVersion       string `json:"nodeVersion"`
		Profile           string `json:"profile"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &probe); err != nil {
		return GeneratorMeta{}, fmt.Errorf("parse sdkgen probe output: %w", err)
	}
	if probe.Package != PinnedHeyAPIPackage || probe.Version != PinnedHeyAPIVersion {
		return GeneratorMeta{}, fmt.Errorf("unexpected generator %s@%s (expected %s@%s)",
			probe.Package, probe.Version, PinnedHeyAPIPackage, PinnedHeyAPIVersion)
	}
	if probe.TypeScriptVersion != PinnedTypeScriptVer {
		return GeneratorMeta{}, fmt.Errorf("unexpected typescript version %q (expected %q)",
			probe.TypeScriptVersion, PinnedTypeScriptVer)
	}
	if probe.ValidatorPackage != PinnedValidatorPackage || probe.ValidatorVersion != PinnedValidatorVersion {
		return GeneratorMeta{}, fmt.Errorf("unexpected validator %s@%s (expected %s@%s)",
			probe.ValidatorPackage, probe.ValidatorVersion, PinnedValidatorPackage, PinnedValidatorVersion)
	}
	if probe.Profile != DefaultProfile {
		return GeneratorMeta{}, fmt.Errorf("unexpected sdkgen profile %q (expected %q)",
			probe.Profile, DefaultProfile)
	}

	return GeneratorMeta{
		Package:           probe.Package,
		Version:           probe.Version,
		TypeScriptVersion: probe.TypeScriptVersion,
		ValidatorPackage:  probe.ValidatorPackage,
		ValidatorVersion:  probe.ValidatorVersion,
		NodeVersion:       probe.NodeVersion,
		Profile:           probe.Profile,
		LockfileSHA256:    lockSHA,
		ConfigSHA256:      cfgSHA,
		ScriptSHA256:      scriptSHA,
		ToolchainDigest:   combined,
	}, nil
}

// Generate runs the pinned generator against openapiJSON into outDir.
func (r NodeRunner) Generate(ctx context.Context, openapiJSON []byte, outDir string) (GenerateOutput, error) {
	dir, nodeBin, _, _, _, _, err := r.validateToolchain()
	if err != nil {
		return GenerateOutput{}, err
	}
	tmpDir, err := makeIsolatedTempDir()
	if err != nil {
		return GenerateOutput{}, err
	}
	defer os.RemoveAll(tmpDir)

	specPath := filepath.Join(tmpDir, "openapi.json")
	if err := os.WriteFile(specPath, openapiJSON, 0o600); err != nil {
		return GenerateOutput{}, err
	}

	stdout, _, err := runNodeCmd(ctx, nodeBin, dir, tmpDir, filepath.Join(dir, "generate.mjs"), "--input", specPath, "--out", outDir)
	if err != nil {
		return GenerateOutput{}, err
	}
	var out GenerateOutput
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &out); err != nil {
		return GenerateOutput{}, fmt.Errorf("parse sdkgen output metadata: %w", err)
	}
	return out, nil
}
