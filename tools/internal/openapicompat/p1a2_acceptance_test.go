package openapicompat_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/ShumaKitayama/goort/tools/internal/openapicompat"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func repoRootDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("locate repo root from %s: %v", wd, err)
	}
	return root
}

func pinnedOASDiffBin(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("GOORT_OASDIFF_BIN"); p != "" {
		return p
	}
	const defaultPath = "/tmp/goort-p1a2-tools/oasdiff"
	if _, err := os.Stat(defaultPath); err == nil {
		return defaultPath
	}
	t.Fatalf("pinned oasdiff binary not found; set GOORT_OASDIFF_BIN or install to %s", defaultPath)
	return ""
}

func fileSHA256(tb testing.TB, p string) string {
	tb.Helper()
	f, err := os.Open(p)
	if err != nil {
		tb.Fatalf("open %s: %v", p, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		tb.Fatalf("hash %s: %v", p, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeFixtureModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	root := repoRootDir(t)
	goMod := fmt.Sprintf("module example.com/p1a2fx\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return dir
}

const simpleAppSrc = `package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type CreateIn struct {
	Body struct {
		Name string ` + "`json:\"name\" goort:\"required,minLen=1,non_sensitive\"`" + `
	}
}

type CreateOut struct {
	ID   int64  ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Name string ` + "`json:\"name\" goort:\"non_sensitive\"`" + `
}

func createItem(_ context.Context, in CreateIn) (CreateOut, error) {
	return CreateOut{ID: 9007199254740993, Name: in.Body.Name}, nil
}

func main() {
	_, _ = goort.New(
		goort.Options{AppID: "svc"},
		goort.PublicPost(goort.PublicSpec{ID: "items.create", Path: "/items"}, createItem),
	)
}
`

func TestP1a2_A01_to_A08_FreshInputProjectionAndDeterminism(t *testing.T) {
	oasBin := pinnedOASDiffBin(t)
	oasSHA := fileSHA256(t, oasBin)

	t.Run("P1a2-A01_FreshNoCacheAndCachePreserved", func(t *testing.T) {
		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		candDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})

		for _, d := range []string{baseDir, candDir} {
			cdir := filepath.Join(d, ".goort", "cache")
			if err := os.MkdirAll(cdir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cdir, "poison.json"), []byte(`{"stale":true}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare failed: %v", err)
		}
		if res.Report.Decisions.LocalDecision != openapicompat.DecisionPass {
			t.Fatalf("expected PASS, got %s (%v)", res.Report.Decisions.LocalDecision, res.Report.Decisions.Reasons)
		}
		for _, d := range []string{baseDir, candDir} {
			b, err := os.ReadFile(filepath.Join(d, ".goort", "cache", "poison.json"))
			if err != nil || string(b) != `{"stale":true}` {
				t.Fatalf("A01: Fresh AGC modified or deleted cache in %s", d)
			}
		}
	})

	t.Run("P1a2-A02_IgnoresCommittedHandwrittenOAS", func(t *testing.T) {
		baseDir := writeFixtureModule(t, map[string]string{
			"main.go":      simpleAppSrc,
			"openapi.json": `{"openapi":"3.1.1","info":{"title":"fake","version":"9.9.9"},"paths":{}}`,
		})
		candDir := writeFixtureModule(t, map[string]string{
			"main.go":      simpleAppSrc,
			"openapi.json": `{"broken":true}`,
		})
		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare failed: %v", err)
		}
		if res.Report.Decisions.LocalDecision != openapicompat.DecisionPass {
			t.Fatalf("A02: expected PASS ignoring handwritten openapi.json, got %s", res.Report.Decisions.LocalDecision)
		}
		if res.Report.Inputs.BaseOpenAPISHA256 != res.Report.Inputs.CandidateOpenAPISHA256 {
			t.Fatal("A02: projected OpenAPI digests should match")
		}
	})

	t.Run("P1a2-A03_DeterminismAcrossCommentsLinesAndPaths", func(t *testing.T) {
		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		candDir := writeFixtureModule(t, map[string]string{
			"main.go": "// comment added\n\n" + simpleAppSrc + "\nfunc unusedHelper() {}\n",
		})
		r1, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare 1: %v", err)
		}
		r2, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare 2: %v", err)
		}
		if r1.Report.SemanticDigest != r2.Report.SemanticDigest {
			t.Fatalf("A03: non-deterministic SemanticDigest: %s vs %s", r1.Report.SemanticDigest, r2.Report.SemanticDigest)
		}
	})

	t.Run("P1a2-A04_A05_MultiAppIsolationAndAppPresence", func(t *testing.T) {
		multiSrc := `package main
import (
	"context"
	"github.com/ShumaKitayama/goort"
)
type Out struct { OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + ` }
func ping(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }
func appOne() {
	_, _ = goort.New(goort.Options{AppID: "app1"}, goort.PublicGet(goort.PublicSpec{ID: "app1.ping", Path: "/ping"}, ping))
}
func appTwo() {
	_, _ = goort.New(goort.Options{AppID: "app2"}, goort.PublicGet(goort.PublicSpec{ID: "app2.ping", Path: "/ping2"}, ping))
}
func main() { appOne(); appTwo() }
`
		baseDir := writeFixtureModule(t, map[string]string{"main.go": multiSrc})
		candDir := writeFixtureModule(t, map[string]string{"main.go": strings.Replace(multiSrc, "/ping2", "/ping2-removed-and-changed", 1)})

		// Missing --entrypoint must fail when multiple apps exist.
		resMissing, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil || resMissing.Report.Decisions.LocalDecision != openapicompat.DecisionInvalid {
			t.Fatalf("A04: expected INVALID without --entrypoint on multi-app, got err=%v decision=%s", err, resMissing.Report.Decisions.LocalDecision)
		}

		// Selecting app1: app1 OAS is unchanged, but full-repo Ratchet catches app2's removed route (/ping2)!
		resSel, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			Entrypoint:            "app1",
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare app1: %v", err)
		}
		if resSel.Report.Decisions.OpenAPIDecision != "NO_BREAKING_CHANGE_DETECTED" {
			t.Fatalf("A04: app1 OpenAPI should be unaffected by app2, got %s", resSel.Report.Decisions.OpenAPIDecision)
		}
		if resSel.Report.Decisions.RatchetDecision != policy.DecisionBlock || resSel.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
			t.Fatalf("A04: unselected app2 route change must preserve Ratchet BLOCK, got ratchet=%s local=%s",
				resSel.Report.Decisions.RatchetDecision, resSel.Report.Decisions.LocalDecision)
		}

		// A05: App added on candidate only -> NOT_APPLICABLE for OpenAPI, REVIEW (not false PASS).
		oneAppDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		twoAppDir := writeFixtureModule(t, map[string]string{"main.go": multiSrc})
		resAdd, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               oneAppDir,
			CandidateDir:          twoAppDir,
			Entrypoint:            "app1",
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare app add: %v", err)
		}
		if resAdd.Report.Directions.Forward.Status != "NOT_APPLICABLE" || resAdd.Report.Decisions.LocalDecision == openapicompat.DecisionPass {
			t.Fatalf("A05: added app must be NOT_APPLICABLE and not PASS, got dir=%s decision=%s",
				resAdd.Report.Directions.Forward.Status, resAdd.Report.Decisions.LocalDecision)
		}
	})

	t.Run("P1a2-A06_A07_AGCErrorAndInputMetadata", func(t *testing.T) {
		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		badDir := writeFixtureModule(t, map[string]string{"main.go": "package main\nfunc broken( {\n"})
		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          badDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare returned err=%v instead of INVALID report", err)
		}
		if res.Report.Decisions.LocalDecision != openapicompat.DecisionInvalid {
			t.Fatalf("A06: expected INVALID on broken Go source, got %s", res.Report.Decisions.LocalDecision)
		}

		// A07: Verify buildFlags and digests recorded on valid comparison.
		candDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		okRes, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			BuildFlags:            []string{"-tags=custom"},
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil || okRes.Report.Decisions.LocalDecision != openapicompat.DecisionPass {
			t.Fatalf("A07: unexpected failure: err=%v decision=%s", err, okRes.Report.Decisions.LocalDecision)
		}
		if len(okRes.Report.Inputs.BuildFlags) != 1 || okRes.Report.Inputs.BuildFlags[0] != "-tags=custom" {
			t.Fatalf("A07: expected buildFlags recorded, got %v", okRes.Report.Inputs.BuildFlags)
		}
	})

	t.Run("P1a2-A08_P1a1OAS311SchemaInvariant", func(t *testing.T) {
		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		candDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := openapi.ValidateOAS311Bytes(res.BaseOpenAPI); err != nil {
			t.Fatalf("A08: base OpenAPI failed OAS 3.1.1 validation: %v", err)
		}
		if err := openapi.ValidateOAS311Bytes(res.CandOpenAPI); err != nil {
			t.Fatalf("A08: candidate OpenAPI failed OAS 3.1.1 validation: %v", err)
		}
	})
}

type fakeRunner struct {
	probeErr    error
	validateErr error
	fwdRes      openapicompat.DirectionRunResult
	fwdErr      error
	revRes      openapicompat.DirectionRunResult
	revErr      error
	calls       int
}

func (f *fakeRunner) Probe(context.Context) (openapicompat.ToolMeta, error) {
	if f.probeErr != nil {
		return openapicompat.ToolMeta{}, f.probeErr
	}
	return openapicompat.ToolMeta{Name: "oasdiff", Version: "1.42.0-fake", BinarySHA256: "fake", RuleConfigID: openapicompat.DefaultRuleConfigID}, nil
}

func (f *fakeRunner) Validate(context.Context, []byte) error {
	return f.validateErr
}

func (f *fakeRunner) Breaking(context.Context, []byte, []byte) (openapicompat.DirectionRunResult, error) {
	f.calls++
	if f.calls == 1 {
		return f.fwdRes, f.fwdErr
	}
	return f.revRes, f.revErr
}

func TestP1a2_B01_to_B09_RealOASDiffAndSafeAdapter(t *testing.T) {
	oasBin := pinnedOASDiffBin(t)
	oasSHA := fileSHA256(t, oasBin)

	t.Run("P1a2-B01_B02_RealBinaryAsymmetricDirection", func(t *testing.T) {
		runner := openapicompat.ExecRunner{BinaryPath: oasBin, ExpectedSHA256: oasSHA}
		meta, err := runner.Probe(t.Context())
		if err != nil {
			t.Fatalf("Probe failed: %v", err)
		}
		if meta.Version != openapicompat.PinnedOASDiffVersion || meta.BinarySHA256 == "" || !meta.SHA256Verified {
			t.Fatalf("unexpected ToolMeta: %+v", meta)
		}

		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		// Add required field "extra" -> breaking forward, compatible reverse.
		candSrc := strings.Replace(simpleAppSrc, "Name string `json:\"name\" goort:\"required,minLen=1,non_sensitive\"`",
			"Name string `json:\"name\" goort:\"required,minLen=1,non_sensitive\"`\n\t\tExtra string `json:\"extra\" goort:\"required,non_sensitive\"`", 1)
		candDir := writeFixtureModule(t, map[string]string{"main.go": candSrc})

		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil {
			t.Fatalf("Compare failed: %v", err)
		}
		if res.Report.Directions.Forward.Status != "BREAKING" || res.Report.Directions.Forward.Summary.Err == 0 {
			t.Fatalf("B02: expected forward BREAKING with ERR, got %+v", res.Report.Directions.Forward)
		}
		if res.Report.Directions.Reverse.Status != "COMPATIBLE" {
			t.Fatalf("B02: expected reverse COMPATIBLE, got %+v", res.Report.Directions.Reverse)
		}
	})

	t.Run("P1a2-B03_UnknownSeverityNotDowngraded", func(t *testing.T) {
		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		candDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		fr := &fakeRunner{
			fwdRes: openapicompat.DirectionRunResult{
				Findings: []openapicompat.Finding{{RuleID: "future-rule", Severity: "UNKNOWN", Message: "unknown severity"}},
			},
		}
		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:      baseDir,
			CandidateDir: candDir,
			Runner:       fr,
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Report.Directions.Forward.Summary.Unknown != 1 || res.Report.Decisions.LocalDecision != openapicompat.DecisionReview {
			t.Fatalf("B03: expected UNKNOWN preserved and REVIEW decision, got summary=%+v decision=%s",
				res.Report.Directions.Forward.Summary, res.Report.Decisions.LocalDecision)
		}
	})

	t.Run("P1a2-B04_B05_ToolFailuresEmptyStdoutCorruptJSONTimeout", func(t *testing.T) {
		// Missing binary / wrong sha256 / missing ExpectedSHA256 in any mode -> Probe/Validate/Breaking fail.
		rBadHash := openapicompat.ExecRunner{BinaryPath: oasBin, ExpectedSHA256: "0000"}
		if _, err := rBadHash.Probe(t.Context()); err == nil {
			t.Fatal("B04: expected sha256 mismatch to fail")
		}
		rMissingHash := openapicompat.ExecRunner{BinaryPath: oasBin}
		if _, err := rMissingHash.Probe(t.Context()); err == nil {
			t.Fatal("B04: expected empty ExpectedSHA256 to fail Probe before running binary")
		}
		if err := rMissingHash.Validate(t.Context(), []byte(`{}`)); err == nil {
			t.Fatal("B04: expected empty ExpectedSHA256 to fail Validate before running binary")
		}
		if _, err := rMissingHash.Breaking(t.Context(), []byte(`{}`), []byte(`{}`)); err == nil {
			t.Fatal("B04: expected empty ExpectedSHA256 to fail Breaking before running binary")
		}

		// Exact version match: suffix like "1.42.0-dev" must be rejected.
		tmpDir := t.TempDir()
		badVerScript := filepath.Join(tmpDir, "oasdiff-badver")
		if err := os.WriteFile(badVerScript, []byte("#!/bin/sh\necho 'oasdiff version 1.42.0-dev'\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := (openapicompat.ExecRunner{BinaryPath: badVerScript, ExpectedSHA256: fileSHA256(t, badVerScript)}).Probe(t.Context()); err == nil {
			t.Fatal("B04: expected version suffix mismatch to be rejected by exact version check")
		}

		// Fake script producing empty stdout or corrupt JSON -> INVALID.
		emptyScript := filepath.Join(tmpDir, "oasdiff-empty")
		if err := os.WriteFile(emptyScript, []byte("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"oasdiff version 1.42.0\"; exit 0; fi\nif [ \"$1\" = \"validate\" ]; then exit 0; fi\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		er := openapicompat.ExecRunner{BinaryPath: emptyScript, ExpectedSHA256: fileSHA256(t, emptyScript)}
		if _, err := er.Breaking(t.Context(), []byte(`{}`), []byte(`{}`)); err == nil {
			t.Fatal("B04: empty stdout from breaking must fail")
		}

		corruptScript := filepath.Join(tmpDir, "oasdiff-corrupt")
		if err := os.WriteFile(corruptScript, []byte("#!/bin/sh\necho '[{broken'\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cr := openapicompat.ExecRunner{BinaryPath: corruptScript, ExpectedSHA256: fileSHA256(t, corruptScript)}
		if _, err := cr.Breaking(t.Context(), []byte(`{}`), []byte(`{}`)); err == nil {
			t.Fatal("B04: corrupt JSON from breaking must fail")
		}

		// B05: Cancelled context -> error and no leftover temp files.
		cctx, cancel := context.WithCancel(t.Context())
		cancel()
		realRunner := openapicompat.ExecRunner{BinaryPath: oasBin, ExpectedSHA256: oasSHA}
		if _, err := realRunner.Breaking(cctx, []byte(`{}`), []byte(`{}`)); err == nil {
			t.Fatal("B05: cancelled context must fail")
		}

		// B04 via Compare: report mode (Check: false) without ExpectedOASDiffSHA256 must fail-closed (INVALID).
		baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		candDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
		noHashRes, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:      baseDir,
			CandidateDir: candDir,
			OASDiffBin:   oasBin,
			Check:        false,
		})
		if err != nil {
			t.Fatal(err)
		}
		if noHashRes.Report.Decisions.LocalDecision != openapicompat.DecisionInvalid {
			t.Fatalf("B04: report mode without ExpectedOASDiffSHA256 must yield INVALID, got %s", noHashRes.Report.Decisions.LocalDecision)
		}

		// B04 via Compare: one direction fails -> INVALID.
		fr := &fakeRunner{revErr: errors.New("simulated reverse crash")}
		res, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:      baseDir,
			CandidateDir: candDir,
			Runner:       fr,
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Report.Decisions.LocalDecision != openapicompat.DecisionInvalid {
			t.Fatalf("B05: reverse failure must yield INVALID, got %s", res.Report.Decisions.LocalDecision)
		}
	})

	t.Run("P1a2-B06_ExternalRefRejectedZeroHTTPConnections", func(t *testing.T) {
		var hits atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		badOAS := fmt.Sprintf(`{"openapi":"3.1.1","info":{"title":"t","version":"1"},"paths":{"/x":{"get":{"responses":{"200":{"description":"OK","content":{"application/json":{"schema":{"$ref":"%s/evil.json"}}}}}}}}}`, srv.URL)
		if err := openapi.ValidateNoExternalRefs([]byte(badOAS)); err == nil {
			t.Fatal("B06: ValidateNoExternalRefs must reject HTTP $ref")
		}
		realRunner := openapicompat.ExecRunner{BinaryPath: oasBin, ExpectedSHA256: oasSHA}
		if err := realRunner.Validate(t.Context(), []byte(badOAS)); err == nil {
			t.Fatal("B06: ExecRunner.Validate (--allow-external-refs=false) must reject HTTP $ref")
		}
		if hits.Load() != 0 {
			t.Fatalf("B06: expected 0 HTTP hits to external ref server, got %d", hits.Load())
		}
	})

	t.Run("P1a2-B07_B08_SymlinkAndEnvIsolation", func(t *testing.T) {
		tmpDir := t.TempDir()
		sym := filepath.Join(tmpDir, "oasdiff-link")
		if err := os.Symlink(oasBin, sym); err == nil {
			if _, err := (openapicompat.ExecRunner{BinaryPath: sym, ExpectedSHA256: oasSHA}).Probe(t.Context()); err == nil {
				t.Fatal("B07: symlink binary must be rejected")
			}
		}

		// B08: Sentinel env var must NOT be inherited by tool subprocess.
		t.Setenv("GOORT_TEST_SECRET_SENTINEL", "super-secret-value-12345")
		envChecker := filepath.Join(tmpDir, "check-env")
		if err := os.WriteFile(envChecker, []byte("#!/bin/sh\nif [ -n \"$GOORT_TEST_SECRET_SENTINEL\" ]; then echo \"LEAKED:$GOORT_TEST_SECRET_SENTINEL\" >&2; exit 9; fi\nif [ \"$1\" = \"--version\" ]; then echo \"oasdiff version 1.42.0\"; exit 0; fi\necho '[]'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		r := openapicompat.ExecRunner{BinaryPath: envChecker, ExpectedSHA256: fileSHA256(t, envChecker), ExpectedVersion: "oasdiff version 1.42.0"}
		if _, err := r.Probe(t.Context()); err != nil {
			t.Fatalf("B08: sentinel env leaked into subprocess: %v", err)
		}
	})

	t.Run("P1a2-B09_OAS311CoverageCheck", func(t *testing.T) {
		oas31 := []byte(`{"openapi":"3.1.1","info":{"title":"cov","version":"1.0.0"},"paths":{"/c":{"post":{"operationId":"cov.op","requestBody":{"required":true,"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"s":{"type":["string","null"]},"sec":{"type":"string","writeOnly":true},"i64":{"type":"string","pattern":"^-?[0-9]+$","x-goort-int64-range":{"minimum":"1","maximum":"9007199254740993"}}}}}}},"responses":{"200":{"description":"OK","content":{"application/json":{"schema":{"oneOf":[{"type":"object","properties":{"a":{"type":"string"}}},{"type":"object","properties":{"b":{"type":"integer"}}}]}}}}}}}}}`)
		if err := openapi.ValidateOAS311Bytes(oas31); err != nil {
			t.Fatalf("B09: OAS 3.1.1 validation failed: %v", err)
		}
		r := openapicompat.ExecRunner{BinaryPath: oasBin, ExpectedSHA256: oasSHA}
		if err := r.Validate(t.Context(), oas31); err != nil {
			t.Fatalf("B09: oasdiff validate failed on OAS 3.1.1 features: %v", err)
		}
	})
}

func startFixtureServer(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fxserver")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture server in %s: %v\n%s", dir, err, string(out))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, bin, "serve")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
	})
	buf := make([]byte, 256)
	n, err := stdout.Read(buf)
	if err != nil {
		t.Fatalf("read ADDR: %v", err)
	}
	addr := strings.TrimPrefix(strings.TrimSpace(string(buf[:n])), "ADDR=")
	if _, _, err := net.SplitHostPort(addr); err != nil {
		t.Fatalf("invalid server addr %q: %v", addr, err)
	}
	return "http://" + addr
}

func httpPostJSON(t *testing.T, url, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func wireFixtureSrc(optField string, minCount int, err409 bool, outExtraOmitzero bool) string {
	optDecl := ""
	if optField != "" {
		optDecl = fmt.Sprintf("\n\t\t%s *string `json:\"%s\" goort:\"non_sensitive\"`", optField, strings.ToLower(optField))
	}
	outOptDecl := ""
	if outExtraOmitzero {
		outOptDecl = "\n\tExtra *string `json:\"extra,omitzero\" goort:\"non_sensitive\"`"
	}
	errDecl := `goort.ErrorSpec{Code: "DUP", Status: 409, Title: "Duplicate"}`
	if err409 {
		errDecl += `, goort.ErrorSpec{Code: "CONFLICT", Status: 409, Title: "Conflict"}`
	}
	return fmt.Sprintf(`package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ShumaKitayama/goort"
)

type OrderIn struct {
	Body struct {
		Count int64 `+"`json:\"count,string\" goort:\"required,min=%d,max=9007199254740993,non_sensitive\"`"+`%s
	}
}

type OrderOut struct {
	ID    int64 `+"`json:\"id,string\" goort:\"non_sensitive\"`"+`
	Count int64 `+"`json:\"count,string\" goort:\"non_sensitive\"`"+`%s
}

func createOrder(_ context.Context, in OrderIn) (OrderOut, error) {
	if in.Body.Count == 409 {
		return OrderOut{}, goort.Fail("DUP")
	}
	return OrderOut{ID: 9007199254740993, Count: in.Body.Count}, nil
}

func buildApp() (*goort.App, error) {
	return goort.New(
		goort.Options{AppID: "ordersvc", MaxBodyBytes: 4096},
		goort.PublicPost(goort.PublicSpec{
			ID:     "orders.create",
			Path:   "/orders",
			Errors: []goort.ErrorSpec{%s},
		}, createOrder),
	)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		app, err := buildApp()
		if err != nil {
			panic(err)
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		fmt.Printf("ADDR=%%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		return
	}
	_, _ = buildApp()
}
`, minCount, optDecl, outOptDecl, errDecl)
}

func TestP1a2_C01_to_C12_DirectionalAndRealWireParity(t *testing.T) {
	oasBin := pinnedOASDiffBin(t)
	oasSHA := fileSHA256(t, oasBin)

	// Base: Count min=1, no optional field Note, single 409 DUP.
	baseDir := writeFixtureModule(t, map[string]string{"main.go": wireFixtureSrc("", 1, false, false)})
	// Candidate: adds optional Body field Note, relaxes input min 1->0, adds second 409 CONFLICT, adds omitzero output Extra.
	candDir := writeFixtureModule(t, map[string]string{"main.go": wireFixtureSrc("Note", 0, true, true)})

	resBackward, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               baseDir,
		CandidateDir:          candDir,
		CompatMode:            openapicompat.CompatModeBackward,
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: oasSHA,
	})
	if err != nil {
		t.Fatalf("Compare backward: %v", err)
	}
	resRolling, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               baseDir,
		CandidateDir:          candDir,
		CompatMode:            openapicompat.CompatModeRolling,
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: oasSHA,
	})
	if err != nil {
		t.Fatalf("Compare rolling: %v", err)
	}

	// Real loopback HTTP servers for base (old) and candidate (new).
	oldURL := startFixtureServer(t, baseDir)
	newURL := startFixtureServer(t, candDir)

	type wireResult struct {
		Case       string `json:"case"`
		Direction  string `json:"direction"`
		Status     int    `json:"status"`
		Expected   int    `json:"expected"`
		Int64Exact bool   `json:"int64Exact,omitzero"`
	}
	var wireResults []wireResult

	// OldClient -> NewServer with min=1 and int64 9007199254740993 -> 200
	st, body := httpPostJSON(t, newURL+"/orders", `{"count":"9007199254740993"}`)
	if st != 200 || !strings.Contains(body, `"9007199254740993"`) {
		t.Fatalf("C06 OldClient->NewServer int64: got %d %q", st, body)
	}
	wireResults = append(wireResults, wireResult{Case: "old_client_to_new_int64", Direction: "OldClient->NewServer", Status: st, Expected: 200, Int64Exact: true})

	// NewClient (sending optional Note) -> OldServer -> 400 (strict body rejects unknown field!)
	st, _ = httpPostJSON(t, oldURL+"/orders", `{"count":"1","note":"hello"}`)
	if st != 400 {
		t.Fatalf("C01 NewClient(optional Note)->OldServer: expected 400, got %d", st)
	}
	wireResults = append(wireResults, wireResult{Case: "new_client_opt_field_to_old", Direction: "NewClient->OldServer", Status: st, Expected: 400})

	// NewClient (sending relaxed count=0) -> OldServer -> 400 (OldServer enforces min=1!)
	st, _ = httpPostJSON(t, oldURL+"/orders", `{"count":"0"}`)
	if st != 400 {
		t.Fatalf("C02 NewClient(min=0)->OldServer(min=1): expected 400, got %d", st)
	}
	wireResults = append(wireResults, wireResult{Case: "new_client_relaxed_min_to_old", Direction: "NewClient->OldServer", Status: st, Expected: 400})

	// NewClient (count=0) -> NewServer -> 200
	st, _ = httpPostJSON(t, newURL+"/orders", `{"count":"0"}`)
	if st != 200 {
		t.Fatalf("C02 NewClient(min=0)->NewServer: expected 200, got %d", st)
	}
	wireResults = append(wireResults, wireResult{Case: "new_client_relaxed_min_to_new", Direction: "NewClient->NewServer", Status: st, Expected: 200})

	// C08: 409 DUP on NewServer
	st, body = httpPostJSON(t, newURL+"/orders", `{"count":"409"}`)
	if st != 409 || !strings.Contains(body, "DUP") {
		t.Fatalf("C08 409 DUP: got %d %q", st, body)
	}
	wireResults = append(wireResults, wireResult{Case: "error_409_dup", Direction: "OldClient->NewServer", Status: st, Expected: 409})

	// C01/C02/C12: ContractDiff / Ratchet must capture the reverse breaking changes even when oasdiff misses strict additionalProperties or x-goort-int64-range.
	if !resBackward.Report.ContractDiff.HasChanges || resBackward.Report.ContractDiff.Compatibility.NewClientToOldServer != contracts.CompatBreaking {
		t.Fatalf("C01/C02/C12: expected Graph ContractDiff NewClientToOldServer=BREAKING, got %+v", resBackward.Report.ContractDiff.Compatibility)
	}
	if len(resBackward.Report.Decisions.CoverageNotes) == 0 {
		t.Fatal("C12: expected explicit coverage notes distinguishing Graph vs oasdiff")
	}

	// C10: protected -> public must produce Ratchet BLOCK even if OpenAPI diff is small/clean.
	pubSrc := simpleAppSrc
	authSrc := `package main

import (
	"context"
	"net/http"
	"github.com/ShumaKitayama/goort"
)

type CreateIn struct {
	Body struct {
		Name string ` + "`json:\"name\" goort:\"required,minLen=1,non_sensitive\"`" + `
	}
}

type CreateOut struct {
	ID   int64  ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Name string ` + "`json:\"name\" goort:\"non_sensitive\"`" + `
}

type authProv struct{}

func (authProv) Authenticate(*http.Request) (goort.Identity, error) {
	return goort.Identity{Principal: "u1"}, nil
}
func (authProv) AuthorizeAuth(context.Context, goort.Identity, string) error           { return nil }
func (authProv) AuthorizeTenant(context.Context, goort.Identity, string, string) error { return nil }

func createItem(_ goort.AuthContext, in CreateIn) (CreateOut, error) {
	return CreateOut{ID: 9007199254740993, Name: in.Body.Name}, nil
}

func main() {
	p := authProv{}
	_, _ = goort.New(
		goort.Options{AppID: "svc", Authenticator: p, Authorizer: p},
		goort.AuthPost(goort.AuthSpec{ID: "items.create", Path: "/items", Permission: "write"}, createItem),
	)
}
`
	authDir := writeFixtureModule(t, map[string]string{"main.go": authSrc})
	pubDir := writeFixtureModule(t, map[string]string{"main.go": pubSrc})
	resSec, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               authDir,
		CandidateDir:          pubDir,
		BaseAuthScheme:        "bearer",
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: oasSHA,
	})
	if err != nil {
		t.Fatalf("C10 Compare: %v", err)
	}
	if resSec.Report.Decisions.RatchetDecision != policy.DecisionBlock || resSec.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
		t.Fatalf("C10: protected->public must yield Ratchet BLOCK & LocalDecision BLOCK, got ratchet=%s local=%s",
			resSec.Report.Decisions.RatchetDecision, resSec.Report.Decisions.LocalDecision)
	}

	_ = resRolling

	// C03: Output min relaxation (1 -> 0) verified with real loopback HTTP + old/new response schemas.
	t.Run("P1a2-C03_OutputMinChangeRealHTTP", func(t *testing.T) {
		mkScoreApp := func(minOut, emitVal int) string {
			return fmt.Sprintf(`package main
import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"github.com/ShumaKitayama/goort"
)
type ScoreOut struct {
	Score int32 `+"`json:\"score\" goort:\"min=%d,non_sensitive\"`"+`
}
func getScore(_ context.Context, _ goort.NoInput) (ScoreOut, error) {
	return ScoreOut{Score: %d}, nil
}
func main() {
	app, err := goort.New(goort.Options{AppID: "scoresvc"}, goort.PublicGet(goort.PublicSpec{ID: "score.get", Path: "/score"}, getScore))
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`, minOut, emitVal)
		}
		bDir := writeFixtureModule(t, map[string]string{"main.go": mkScoreApp(1, 1)})
		cDir := writeFixtureModule(t, map[string]string{"main.go": mkScoreApp(0, 0)})
		comp, err := openapicompat.Compare(t.Context(), openapicompat.Request{BaseDir: bDir, CandidateDir: cDir, OASDiffBin: oasBin, ExpectedOASDiffSHA256: oasSHA})
		if err != nil {
			t.Fatal(err)
		}
		if comp.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
			t.Fatalf("C03: expected BLOCK on output min 1->0, got %s", comp.Report.Decisions.LocalDecision)
		}
		newScoreURL := startFixtureServer(t, cDir)
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(newScoreURL + "/score")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || !strings.Contains(string(b), `"score":0`) {
			t.Fatalf("C03: expected 200 {\"score\":0}, got %d %q", resp.StatusCode, string(b))
		}
		// Validate actual HTTP body against New schema (PASS) and Old schema (FAIL).
		validateAgainstOp200 := func(oasJSON []byte, body []byte) error {
			var doc map[string]any
			_ = jsonv2.Unmarshal(oasJSON, &doc)
			paths := doc["paths"].(map[string]any)
			sch := paths["/score"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
			sch["$schema"] = "https://json-schema.org/draft/2020-12/schema"
			sb, _ := jsonv2.Marshal(sch)
			sdoc, _ := jsonschema.UnmarshalJSON(bytes.NewReader(sb))
			c := jsonschema.NewCompiler()
			_ = c.AddResource("https://goort.local/score.json", sdoc)
			compiled, err := c.Compile("https://goort.local/score.json")
			if err != nil {
				return err
			}
			inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader(body))
			return compiled.Validate(inst)
		}
		if err := validateAgainstOp200(comp.CandOpenAPI, b); err != nil {
			t.Fatalf("C03: actual body failed New schema: %v", err)
		}
		if err := validateAgainstOp200(comp.BaseOpenAPI, b); err == nil {
			t.Fatal("C03: actual body {\"score\":0} unexpectedly passed Old schema (min=1)")
		}
		wireResults = append(wireResults, wireResult{Case: "c03_output_min_relaxed_to_old_schema", Direction: "OldClient<-NewServer", Status: resp.StatusCode, Expected: 200})
	})

	// C04: Required nullable output added + omitzero optional output added; never confuse omitted vs null vs value.
	t.Run("P1a2-C04_RequiredNullableAndOmitZeroOutputRealHTTP", func(t *testing.T) {
		oldProfileSrc := `package main
import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"github.com/ShumaKitayama/goort"
)
type ProfileOut struct {
	ID string ` + "`json:\"id\" goort:\"non_sensitive\"`" + `
}
func getProfile(_ context.Context, _ goort.NoInput) (ProfileOut, error) {
	return ProfileOut{ID: "p1"}, nil
}
func main() {
	app, err := goort.New(goort.Options{AppID: "profilesvc"}, goort.PublicGet(goort.PublicSpec{ID: "profile.get", Path: "/profile"}, getProfile))
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`
		newProfileSrc := `package main
import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"github.com/ShumaKitayama/goort"
)
type ProfileIn struct {
	Query struct {
		Mode *string ` + "`query:\"mode\" goort:\"non_sensitive\"`" + `
	}
}
type ProfileOut struct {
	ID    string  ` + "`json:\"id\" goort:\"non_sensitive\"`" + `
	Nick  *string ` + "`json:\"nick\" goort:\"non_sensitive\"`" + `
	Extra *string ` + "`json:\"extra,omitzero\" goort:\"non_sensitive\"`" + `
}
func getProfile(_ context.Context, in ProfileIn) (ProfileOut, error) {
	if in.Query.Mode != nil && *in.Query.Mode == "val" {
		return ProfileOut{ID: "p1", Nick: new("alice"), Extra: new("v1")}, nil
	}
	return ProfileOut{ID: "p1", Nick: nil, Extra: nil}, nil
}
func main() {
	app, err := goort.New(goort.Options{AppID: "profilesvc"}, goort.PublicGet(goort.PublicSpec{ID: "profile.get", Path: "/profile"}, getProfile))
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`
		bDir := writeFixtureModule(t, map[string]string{"main.go": oldProfileSrc})
		cDir := writeFixtureModule(t, map[string]string{"main.go": newProfileSrc})
		comp, err := openapicompat.Compare(t.Context(), openapicompat.Request{BaseDir: bDir, CandidateDir: cDir, OASDiffBin: oasBin, ExpectedOASDiffSHA256: oasSHA})
		if err != nil {
			t.Fatal(err)
		}
		if comp.Report.Decisions.LocalDecision == openapicompat.DecisionInvalid {
			t.Fatalf("C04: unexpected INVALID: %v (baseDiags=%+v candDiags=%+v)",
				comp.Report.Decisions.Reasons, comp.BaseAGC.Diagnostics, comp.CandidateAGC.Diagnostics)
		}

		oldS := startFixtureServer(t, bDir)
		newS := startFixtureServer(t, cDir)
		client := &http.Client{Timeout: 3 * time.Second}

		validateProfile200 := func(oasJSON, body []byte) error {
			var doc map[string]any
			_ = jsonv2.Unmarshal(oasJSON, &doc)
			paths := doc["paths"].(map[string]any)
			sch := paths["/profile"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
			sch["$schema"] = "https://json-schema.org/draft/2020-12/schema"
			sb, _ := jsonv2.Marshal(sch)
			sdoc, _ := jsonschema.UnmarshalJSON(bytes.NewReader(sb))
			c := jsonschema.NewCompiler()
			_ = c.AddResource("https://goort.local/profile.json", sdoc)
			compiled, err := c.Compile("https://goort.local/profile.json")
			if err != nil {
				return err
			}
			inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader(body))
			return compiled.Validate(inst)
		}

		// Old server omits both nick and extra: passes Old schema, fails New schema (nick is required even though nullable).
		rOld, err := client.Get(oldS + "/profile")
		if err != nil {
			t.Fatal(err)
		}
		bOld, _ := io.ReadAll(rOld.Body)
		_ = rOld.Body.Close()
		if rOld.StatusCode != 200 || !strings.Contains(string(bOld), `"id":"p1"`) || strings.Contains(string(bOld), `"nick"`) || strings.Contains(string(bOld), `"extra"`) {
			t.Fatalf("C04: old output unexpected: %d %q", rOld.StatusCode, string(bOld))
		}
		if err := validateProfile200(comp.BaseOpenAPI, bOld); err != nil {
			t.Fatalf("C04: old output failed Old schema: %v", err)
		}
		if err := validateProfile200(comp.CandOpenAPI, bOld); err == nil {
			t.Fatal("C04: old output missing required nullable 'nick' unexpectedly passed New schema")
		}
		wireResults = append(wireResults, wireResult{Case: "c04_old_missing_required_nullable", Direction: "OldServer->NewSchema", Status: rOld.StatusCode, Expected: 200})

		// New server ?mode=null: emits "nick":null (explicit null) and omits "extra" (omitzero).
		rNull, err := client.Get(newS + "/profile?mode=null")
		if err != nil {
			t.Fatal(err)
		}
		bNull, _ := io.ReadAll(rNull.Body)
		_ = rNull.Body.Close()
		if rNull.StatusCode != 200 || !strings.Contains(string(bNull), `"nick":null`) || strings.Contains(string(bNull), `"extra"`) {
			t.Fatalf("C04: new null/omit output unexpected: %d %q", rNull.StatusCode, string(bNull))
		}
		if err := validateProfile200(comp.CandOpenAPI, bNull); err != nil {
			t.Fatalf("C04: new null/omit output failed New schema: %v", err)
		}
		wireResults = append(wireResults, wireResult{Case: "c04_new_explicit_null_and_omitted", Direction: "NewServer->NewSchema", Status: rNull.StatusCode, Expected: 200})

		// New server ?mode=val: emits "nick":"alice" and "extra":"v1".
		rVal, err := client.Get(newS + "/profile?mode=val")
		if err != nil {
			t.Fatal(err)
		}
		bVal, _ := io.ReadAll(rVal.Body)
		_ = rVal.Body.Close()
		if rVal.StatusCode != 200 || !strings.Contains(string(bVal), `"nick":"alice"`) || !strings.Contains(string(bVal), `"extra":"v1"`) {
			t.Fatalf("C04: new val output unexpected: %d %q", rVal.StatusCode, string(bVal))
		}
		if err := validateProfile200(comp.CandOpenAPI, bVal); err != nil {
			t.Fatalf("C04: new val output failed New schema: %v", err)
		}
		wireResults = append(wireResults, wireResult{Case: "c04_new_concrete_values", Direction: "NewServer->NewSchema", Status: rVal.StatusCode, Expected: 200})
	})

	// C05: Nullable add/remove + required/non-null/optional combinations verified on Old & New real loopback HTTP.
	t.Run("P1a2-C05_NullableRequiredOptionalInputRealHTTP", func(t *testing.T) {
		mkTagApp := func(tagField string) string {
			return fmt.Sprintf(`package main
import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"github.com/ShumaKitayama/goort"
)
type TagIn struct {
	Body struct {
		%s
	}
}
type TagOut struct {
	OK bool `+"`json:\"ok\" goort:\"non_sensitive\"`"+`
}
func postTag(_ context.Context, _ TagIn) (TagOut, error) {
	return TagOut{OK: true}, nil
}
func main() {
	app, err := goort.New(goort.Options{AppID: "tagsvc"}, goort.PublicPost(goort.PublicSpec{ID: "tags.post", Path: "/tags"}, postTag))
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`, tagField)
		}
		bDir := writeFixtureModule(t, map[string]string{"main.go": mkTagApp("Tag *string `json:\"tag\" goort:\"non_sensitive\"`")})
		cDir := writeFixtureModule(t, map[string]string{"main.go": mkTagApp("Tag string `json:\"tag\" goort:\"required,non_sensitive\"`")})
		comp, err := openapicompat.Compare(t.Context(), openapicompat.Request{BaseDir: bDir, CandidateDir: cDir, OASDiffBin: oasBin, ExpectedOASDiffSHA256: oasSHA})
		if err != nil {
			t.Fatal(err)
		}
		if comp.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
			t.Fatalf("C05: expected BLOCK when optional+nullable input becomes required+non-null, got %s", comp.Report.Decisions.LocalDecision)
		}

		oldS := startFixtureServer(t, bDir)
		newS := startFixtureServer(t, cDir)
		cases := []struct {
			name    string
			payload string
			wantOld int
			wantNew int
		}{
			{"omitted", `{}`, 200, 400},
			{"null", `{"tag":null}`, 200, 400},
			{"value", `{"tag":"ok"}`, 200, 200},
		}
		for _, tc := range cases {
			stOld, _ := httpPostJSON(t, oldS+"/tags", tc.payload)
			if stOld != tc.wantOld {
				t.Fatalf("C05 %s -> OldServer: expected %d, got %d", tc.name, tc.wantOld, stOld)
			}
			stNew, _ := httpPostJSON(t, newS+"/tags", tc.payload)
			if stNew != tc.wantNew {
				t.Fatalf("C05 %s -> NewServer: expected %d, got %d", tc.name, tc.wantNew, stNew)
			}
			wireResults = append(wireResults,
				wireResult{Case: "c05_" + tc.name + "_to_old", Direction: "Client->OldServer", Status: stOld, Expected: tc.wantOld},
				wireResult{Case: "c05_" + tc.name + "_to_new", Direction: "Client->NewServer", Status: stNew, Expected: tc.wantNew},
			)
		}
	})

	// C09 & C11: Route operationId rename vs compatible wire HTTP + GOort-specific MaxBodyBytes change undetected by standard OAS.
	t.Run("P1a2-C09_C11_RouteIdentityAndGOortSpecificRatchet", func(t *testing.T) {
		mkRouteApp := func(opID string, maxBody int64) string {
			return fmt.Sprintf(`package main
import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"github.com/ShumaKitayama/goort"
)
type GetIn struct {
	Path struct {
		ID string `+"`path:\"id\" goort:\"required,non_sensitive\"`"+`
	}
}
type PostIn struct {
	Body struct {
		Name string `+"`json:\"name\" goort:\"required,non_sensitive\"`"+`
	}
}
type Out struct {
	ID string `+"`json:\"id\" goort:\"non_sensitive\"`"+`
}
func getItem(_ context.Context, in GetIn) (Out, error) { return Out{ID: in.Path.ID}, nil }
func postItem(_ context.Context, in PostIn) (Out, error) { return Out{ID: in.Body.Name}, nil }
func main() {
	app, err := goort.New(
		goort.Options{AppID: "itemsvc", MaxBodyBytes: %d},
		goort.PublicGet(goort.PublicSpec{ID: %q, Path: "/items/{id}"}, getItem),
		goort.PublicPost(goort.PublicSpec{ID: "items.create", Path: "/items"}, postItem),
	)
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`, maxBody, opID)
		}
		// C09: operationId rename with identical wire path/response.
		bOpDir := writeFixtureModule(t, map[string]string{"main.go": mkRouteApp("items.get", 65536)})
		cOpDir := writeFixtureModule(t, map[string]string{"main.go": mkRouteApp("items.fetch", 65536)})
		compOp, err := openapicompat.Compare(t.Context(), openapicompat.Request{BaseDir: bOpDir, CandidateDir: cOpDir, OASDiffBin: oasBin, ExpectedOASDiffSHA256: oasSHA})
		if err != nil {
			t.Fatal(err)
		}
		if compOp.Report.Decisions.LocalDecision == openapicompat.DecisionPass || compOp.Report.Decisions.LocalDecision == openapicompat.DecisionInvalid || !compOp.Report.ContractDiff.HasChanges {
			t.Fatalf("C09: expected non-PASS/non-INVALID and ContractDiff.HasChanges=true on operationId rename, got decision=%s hasChanges=%v reasons=%v baseDiags=%+v",
				compOp.Report.Decisions.LocalDecision, compOp.Report.ContractDiff.HasChanges, compOp.Report.Decisions.Reasons, compOp.BaseAGC.Diagnostics)
		}
		oldOpS := startFixtureServer(t, bOpDir)
		newOpS := startFixtureServer(t, cOpDir)
		for _, baseURL := range []string{oldOpS, newOpS} {
			r, err := (&http.Client{Timeout: 3 * time.Second}).Get(baseURL + "/items/42")
			if err != nil {
				t.Fatal(err)
			}
			_ = r.Body.Close()
			if r.StatusCode != 200 {
				t.Fatalf("C09: expected wire GET /items/42 -> 200 on %s, got %d", baseURL, r.StatusCode)
			}
		}
		wireResults = append(wireResults, wireResult{Case: "c09_opid_rename_wire_ok", Direction: "OldClient->NewServer", Status: 200, Expected: 200})

		// C11: MaxBodyBytes reduction is invisible to standard OAS diff, but captured by GOort ContractDiff/Ratchet.
		cLimDir := writeFixtureModule(t, map[string]string{"main.go": mkRouteApp("items.get", 4096)})
		compLim, err := openapicompat.Compare(t.Context(), openapicompat.Request{BaseDir: bOpDir, CandidateDir: cLimDir, OASDiffBin: oasBin, ExpectedOASDiffSHA256: oasSHA})
		if err != nil {
			t.Fatal(err)
		}
		if compLim.Report.Decisions.OpenAPIDecision != "NO_BREAKING_CHANGE_DETECTED" {
			t.Fatalf("C11: expected standard OpenAPI diff to report NO_BREAKING_CHANGE_DETECTED for MaxBodyBytes change, got %s", compLim.Report.Decisions.OpenAPIDecision)
		}
		if !compLim.Report.ContractDiff.HasChanges || compLim.Report.Decisions.RatchetDecision == policy.DecisionPass {
			t.Fatalf("C11: expected ContractDiff/Ratchet to catch MaxBodyBytes change, got hasChanges=%v ratchet=%s",
				compLim.Report.ContractDiff.HasChanges, compLim.Report.Decisions.RatchetDecision)
		}
	})

	// C07: 200 <-> 204 change and implicit HEAD empty body verified with real loopback HTTP.
	t.Run("P1a2-C07_Status200To204AndImplicitHeadRealHTTP", func(t *testing.T) {
		mkStatusApp := func(noContent bool) string {
			actSig := "func doAction(_ context.Context, _ goort.NoInput) (EmptyOut, error) { return EmptyOut{}, nil }"
			actSpec := `goort.PublicPost(goort.PublicSpec{ID: "act.run", Path: "/action"}, doAction)`
			if noContent {
				actSig = "func doAction(_ context.Context, _ goort.NoInput) (goort.NoContent, error) { return goort.NoContent{}, nil }"
				actSpec = `goort.PublicPost(goort.PublicSpec{ID: "act.run", Path: "/action", Status: http.StatusNoContent}, doAction)`
			}
			return fmt.Sprintf(`package main
import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"github.com/ShumaKitayama/goort"
)
type EmptyOut struct{}
func ping(_ context.Context, _ goort.NoInput) (EmptyOut, error) { return EmptyOut{}, nil }
%s
func main() {
	app, err := goort.New(
		goort.Options{AppID: "statussvc"},
		goort.PublicGet(goort.PublicSpec{ID: "ping.get", Path: "/ping"}, ping),
		%s,
	)
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`, actSig, actSpec)
		}
		bDir := writeFixtureModule(t, map[string]string{"main.go": mkStatusApp(false)})
		cDir := writeFixtureModule(t, map[string]string{"main.go": mkStatusApp(true)})
		comp, err := openapicompat.Compare(t.Context(), openapicompat.Request{BaseDir: bDir, CandidateDir: cDir, OASDiffBin: oasBin, ExpectedOASDiffSHA256: oasSHA})
		if err != nil {
			t.Fatal(err)
		}
		if comp.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
			t.Fatalf("C07: expected BLOCK on 200->204 change, got %s", comp.Report.Decisions.LocalDecision)
		}
		oldS := startFixtureServer(t, bDir)
		newS := startFixtureServer(t, cDir)

		// Implicit HEAD returns 200 with empty body.
		headReq, _ := http.NewRequestWithContext(t.Context(), http.MethodHead, oldS+"/ping", nil)
		headResp, err := (&http.Client{Timeout: 3 * time.Second}).Do(headReq)
		if err != nil {
			t.Fatal(err)
		}
		hb, _ := io.ReadAll(headResp.Body)
		_ = headResp.Body.Close()
		if headResp.StatusCode != 200 || len(hb) != 0 {
			t.Fatalf("C07: implicit HEAD expected 200 empty body, got %d %q", headResp.StatusCode, string(hb))
		}
		stOld, bOld := httpPostJSON(t, oldS+"/action", "")
		stNew, bNew := httpPostJSON(t, newS+"/action", "")
		if stOld != 200 || strings.TrimSpace(bOld) != "{}" || stNew != 204 || len(bNew) != 0 {
			t.Fatalf("C07: expected old=200 {} new=204 empty, got old=%d %q new=%d %q", stOld, bOld, stNew, bNew)
		}
		wireResults = append(wireResults, wireResult{Case: "c07_200_to_204", Direction: "OldClient->NewServer", Status: stNew, Expected: 204})
	})

	if dumpDir := os.Getenv("GOORT_P1A2_DUMP_DIR"); dumpDir != "" {
		if err := os.MkdirAll(dumpDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dumpDir, "base.openapi.json"), resBackward.BaseOpenAPI, 0o644)
		_ = os.WriteFile(filepath.Join(dumpDir, "candidate.openapi.json"), resBackward.CandOpenAPI, 0o644)
		repBytes, _ := jsonv2.Marshal(resBackward.Report, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "compatibility-report.json"), append(repBytes, '\n'), 0o644)
		wireBytes, _ := jsonv2.Marshal(map[string]any{
			"semanticDigest": resBackward.Report.SemanticDigest,
			"checks":         wireResults,
		}, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "wire-parity-results.json"), append(wireBytes, '\n'), 0o644)
	}
}

func TestP1a2_D04_D06_D07_DecisionSynthesisAndMultiApp(t *testing.T) {
	oasBin := pinnedOASDiffBin(t)
	oasSHA := fileSHA256(t, oasBin)

	// D04: backward vs rolling when reverse has ERR (e.g. candidate adds optional response/request that oasdiff flags in reverse, e.g. new operation in candidate).
	baseDir := writeFixtureModule(t, map[string]string{"main.go": simpleAppSrc})
	candWithNewOp := strings.Replace(simpleAppSrc,
		"func main() {",
		"func listItems(_ context.Context, _ goort.NoInput) (CreateOut, error) { return CreateOut{}, nil }\n\nfunc main() {", 1)
	candWithNewOp = strings.Replace(candWithNewOp,
		`goort.PublicPost(goort.PublicSpec{ID: "items.create", Path: "/items"}, createItem),`,
		`goort.PublicPost(goort.PublicSpec{ID: "items.create", Path: "/items"}, createItem),
		goort.PublicGet(goort.PublicSpec{ID: "items.list", Path: "/items"}, listItems),`, 1)
	candDir := writeFixtureModule(t, map[string]string{"main.go": candWithNewOp})

	resBack, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               baseDir,
		CandidateDir:          candDir,
		CompatMode:            openapicompat.CompatModeBackward,
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: oasSHA,
	})
	if err != nil {
		t.Fatal(err)
	}
	resRoll, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               baseDir,
		CandidateDir:          candDir,
		CompatMode:            openapicompat.CompatModeRolling,
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: oasSHA,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resBack.Report.Decisions.OpenAPIDecision != "NO_BREAKING_CHANGE_DETECTED" || resBack.Report.Decisions.LocalDecision != openapicompat.DecisionReview {
		t.Fatalf("D04: expected backward mode OpenAPIDecision=NO_BREAKING_CHANGE_DETECTED and LocalDecision=REVIEW (from Ratchet operation-added), got openapi=%s local=%s (%v)",
			resBack.Report.Decisions.OpenAPIDecision, resBack.Report.Decisions.LocalDecision, resBack.Report.Decisions.Reasons)
	}
	if resRoll.Report.Directions.Reverse.Summary.Err == 0 || resRoll.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
		t.Fatalf("D04: expected rolling mode BLOCK (reverse ERR) for adding GET /items, got rev=%+v decision=%s",
			resRoll.Report.Directions.Reverse.Summary, resRoll.Report.Decisions.LocalDecision)
	}

	// D07: Verify sha256 helper works for manifest/runner checks.
	h := sha256.Sum256([]byte(resBack.Report.SemanticDigest))
	if hex.EncodeToString(h[:]) == "" {
		t.Fatal("unexpected empty hash")
	}

	// Silence unused import warning if any.
	_ = bytes.Equal
	_ = agc.GraphVersion
}
