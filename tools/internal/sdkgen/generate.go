package sdkgen

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
)

// Generate runs Fresh AGC -> OpenAPI 3.1.1 projection -> offline OAS validation ->
// pinned TS SDK generation, and either checks for drift (--check) or safely publishes to --out.
func Generate(ctx context.Context, req Request) (Result, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultGenerateTimeout)
		defer cancel()
	}

	totalStart := time.Now()
	mode := "generate"
	if req.Check {
		mode = "check"
	}

	res := Result{
		Report: GenerationReport{
			ReportVersion: ReportVersion,
			Mode:          mode,
			Status:        "ERROR",
			Output:        OutputSummary{ManagedPaths: []string{}},
			Drift: DriftSummary{
				Added:   []string{},
				Removed: []string{},
				Changed: []string{},
				Reasons: []string{},
			},
			Verification: VerificationSummary{
				StaticAnalysis:            "FAIL",
				RuntimeRequestValidation:  "NOT_RUN",
				RuntimeResponseValidation: "NOT_RUN",
				RuntimeRegistryParity:     "NOT_RUN",
				BusinessAuthorization:     "UNKNOWN",
				TrustTier:                 "Tier 0 (local_untrusted)",
				Note:                      "Generates TypeScript SDK with Valibot runtime request/response/problem validation; does not validate runtime registry parity or business authorization.",
			},
			NextAction: agc.ActionFix,
		},
	}

	if strings.TrimSpace(req.Dir) == "" {
		return res, errors.New("--dir is required")
	}
	if len(req.Patterns) > 0 && !(len(req.Patterns) == 1 && req.Patterns[0] == "./...") {
		return res, errors.New("package pattern filtering is forbidden for goort gen sdk; full-module evaluation (./...) is required")
	}
	absOut, err := validateOutputPath(req.OutDir, req.Dir)
	if err != nil {
		return res, err
	}
	absDir, err := filepath.Abs(req.Dir)
	if err != nil {
		return res, fmt.Errorf("resolve --dir: %w", err)
	}

	fpBefore, err := fingerprintGoSources(absDir)
	if err != nil {
		return res, fmt.Errorf("fingerprint source: %w", err)
	}

	tAGC := time.Now()
	svc := agc.NewService()
	chk := svc.Check(ctx, agc.CommonRequest{
		Dir:        absDir,
		Patterns:   []string{"./..."},
		BuildFlags: req.BuildFlags,
		NoCache:    true,
	})
	res.Execution.FreshAGCMS = float64(time.Since(tAGC).Microseconds()) / 1000.0
	res.AGCResult = chk
	if ctx.Err() != nil {
		res.Execution.FailedStage = "fresh_agc"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, ctx.Err()
	}

	fpAfter, err := fingerprintGoSources(absDir)
	if err != nil || fpAfter != fpBefore {
		res.Execution.FailedStage = "fresh_agc"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, errors.New("source files modified during SDK generation")
	}

	if chk.Analysis.LoadErr != nil {
		res.Execution.FailedStage = "fresh_agc"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("fresh AGC load error: %w", chk.Analysis.LoadErr)
	}
	if chk.Analysis.HasMandatoryUnknown {
		res.Execution.FailedStage = "fresh_agc"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, errors.New("fresh AGC reported mandatory UNKNOWN items")
	}
	for _, d := range chk.Diagnostics {
		if d.Severity == agc.SeverityError {
			res.Execution.FailedStage = "fresh_agc"
			res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
			return res, fmt.Errorf("fresh AGC error diagnostic %s: %s", d.RuleID, d.Message)
		}
	}

	tProj := time.Now()
	proj, err := openapi.Project(chk.Analysis, openapi.Options{
		Entrypoint:     req.Entrypoint,
		Title:          req.Title,
		APIVersion:     req.APIVersion,
		AuthScheme:     req.AuthScheme,
		AuthCookieName: req.AuthCookieName,
	})
	res.Execution.ProjectionMS = float64(time.Since(tProj).Microseconds()) / 1000.0
	if err != nil {
		res.Execution.FailedStage = "openapi_projection"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("project OpenAPI: %w", err)
	}
	res.OpenAPIJSON = proj.JSON
	res.Report.EntrypointID = proj.EntrypointID
	res.Report.EntrypointDigest = proj.EntrypointDigest
	res.Report.OpenAPISHA256 = proj.SHA256
	res.Report.ProjectionVersion = openapi.ProjectionVersion

	if err := openapi.ValidateNoExternalRefs(proj.JSON); err != nil {
		res.Execution.FailedStage = "openapi_validation"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("external ref check: %w", err)
	}
	if err := openapi.ValidateOAS311Bytes(proj.JSON); err != nil {
		res.Execution.FailedStage = "openapi_validation"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("OAS 3.1.1 validation: %w", err)
	}

	runner := req.Runner
	if runner == nil {
		runner = NodeRunner{
			ToolchainDir: req.ToolchainDir,
			NodeBin:      req.NodeBin,
		}
	}

	genMeta, err := runner.Probe(ctx)
	if err != nil {
		res.Execution.FailedStage = "toolchain_probe"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("probe sdkgen toolchain: %w", err)
	}
	res.Report.Generator = genMeta

	stageDir, err := makeIsolatedTempDir()
	if err != nil {
		res.Execution.FailedStage = "sdk_generate"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, err
	}
	defer os.RemoveAll(stageDir)

	tGen := time.Now()
	genOut, err := runner.Generate(ctx, proj.JSON, stageDir)
	res.Execution.GenerateMS = float64(time.Since(tGen).Microseconds()) / 1000.0
	if err != nil {
		res.Execution.FailedStage = "sdk_generate"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, err
	}
	ops := genOut.Operations

	fileBytes, managedFiles, aggDigest, err := collectGeneratedFiles(stageDir)
	if err != nil {
		res.Execution.FailedStage = "sdk_collect"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, err
	}

	flags := slices.Clone(req.BuildFlags)
	if flags == nil {
		flags = []string{}
	}
	if ops == nil {
		ops = []OperationMapping{}
	}
	coverage := genOut.ValidationCoverage
	if coverage == nil {
		coverage = []ValidationCoverageEntry{}
	}
	var validatorDigest string
	for _, mf := range managedFiles {
		if mf.Path == "goort-validators.gen.ts" {
			validatorDigest = mf.SHA256
			break
		}
	}
	if validatorDigest == "" {
		res.Execution.FailedStage = "sdk_collect"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, errors.New("missing generated goort-validators.gen.ts")
	}

	manifest := SDKManifest{
		ManifestVersion:   ManifestVersion,
		EntrypointID:      proj.EntrypointID,
		EntrypointDigest:  proj.EntrypointDigest,
		GraphVersion:      agc.GraphVersion,
		SchemaIRVersion:   agc.SchemaIRVersion,
		ProjectionVersion: openapi.ProjectionVersion,
		OpenAPIVersion:    "3.1.1",
		OpenAPISHA256:     proj.SHA256,
		ProjectionOptions: ProjectionOptions{
			Title:          req.Title,
			APIVersion:     req.APIVersion,
			AuthScheme:     req.AuthScheme,
			AuthCookieName: req.AuthCookieName,
			BuildFlags:     flags,
		},
		Generator:                 genMeta,
		RuntimeRequestValidation:  genOut.RuntimeRequestValidation,
		RuntimeResponseValidation: genOut.RuntimeResponseValidation,
		ValidatorBinding: ValidatorBindingSummary{
			OperationCount:  len(ops),
			ValidatorFile:   "goort-validators.gen.ts",
			ValidatorDigest: validatorDigest,
		},
		ValidationCoverage: coverage,
		DecoderPolicy:      genOut.DecoderPolicy,
		Operations:         ops,
		Files:              managedFiles,
		AggregateDigest:    aggDigest,
	}
	manifestBytes, err := json.Marshal(manifest, json.Deterministic(true))
	if err != nil {
		res.Execution.FailedStage = "sdk_manifest"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("marshal manifest: %w", err)
	}
	manifestRaw, err := schema.CanonicalJSON(manifest)
	if err != nil {
		_ = manifestBytes
		res.Execution.FailedStage = "sdk_manifest"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, fmt.Errorf("canonicalize manifest: %w", err)
	}
	manifestRaw = append(manifestRaw, '\n')
	res.Manifest = manifest

	managedPaths := make([]string, 0, len(managedFiles)+1)
	for _, mf := range managedFiles {
		managedPaths = append(managedPaths, mf.Path)
	}
	managedPaths = append(managedPaths, manifestFileName)
	slices.Sort(managedPaths)

	res.Report.Output = OutputSummary{
		AggregateDigest: aggDigest,
		FileCount:       len(managedFiles) + 1,
		OperationCount:  len(ops),
		ManagedPaths:    managedPaths,
	}
	res.Report.Verification.StaticAnalysis = "PASS"
	res.Report.Verification.RuntimeRequestValidation = genOut.RuntimeRequestValidation
	res.Report.Verification.RuntimeResponseValidation = genOut.RuntimeResponseValidation

	tPub := time.Now()
	if req.Check {
		drift, err := checkDrift(absOut, proj.EntrypointID, fileBytes, manifestRaw)
		res.Execution.PublishMS = float64(time.Since(tPub).Microseconds()) / 1000.0
		if err != nil {
			res.Execution.FailedStage = "drift_check"
			res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
			return res, err
		}
		res.Report.Drift = drift
		if drift.Detected {
			res.Report.Status = "FAIL"
			res.Report.NextAction = agc.ActionFix
			res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
			return res, errors.New(strings.Join(drift.Reasons, "; "))
		}
		res.Report.Status = "PASS"
		res.Report.NextAction = agc.ActionNone
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, nil
	}

	if err := publishSDKDir(absOut, proj.EntrypointID, fileBytes, manifestRaw); err != nil {
		res.Execution.PublishMS = float64(time.Since(tPub).Microseconds()) / 1000.0
		res.Execution.FailedStage = "publish"
		res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
		return res, err
	}
	res.Execution.PublishMS = float64(time.Since(tPub).Microseconds()) / 1000.0
	res.Report.Status = "PASS"
	res.Report.NextAction = agc.ActionNone
	res.Execution.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
	return res, nil
}

func fingerprintGoSources(root string) (string, error) {
	var rels []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == ".goort" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum" {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rels = append(rels, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(rels)
	h := sha256.New()
	for _, rel := range rels {
		f, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(h, "%s\x00", filepath.ToSlash(rel))
		_, copyErr := io.Copy(h, f)
		_ = f.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
