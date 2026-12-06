package agc_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func absPath(t testing.TB, rel string) string {
	t.Helper()
	p, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGroupC_SmallFixtureExtraction(t *testing.T) {
	root := absPath(t, "../..")
	res := agc.Analyze(root, []string{"./testdata/smallapp"}, nil)
	if res.LoadErr != nil {
		t.Fatalf("unexpected load error: %v", res.LoadErr)
	}
	if res.ExitCode() != 0 {
		t.Fatalf("expected exit code 0, got %d; diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
	}
	if len(res.Contract.Entrypoints) != 1 || res.Contract.Entrypoints[0].EntrypointID != "small-api" {
		t.Fatalf("unexpected entrypoints: %+v", res.Contract.Entrypoints)
	}
	if len(res.Contract.Operations) != 3 {
		t.Fatalf("expected 3 operations, got %d", len(res.Contract.Operations))
	}
	if res.Evidence.RuntimeRegistryParity.Status != "NOT_RUN" {
		t.Fatalf("static analysis must report runtimeRegistryParity=NOT_RUN, got %q", res.Evidence.RuntimeRegistryParity.Status)
	}
	if len(res.Contract.Operations[1].Privacy.SensitiveInputFields) != 1 || res.Contract.Operations[1].Privacy.SensitiveInputFields[0] != "body.contactEmail" {
		t.Fatalf("expected body.contactEmail sensitive field on orders.create, got %+v", res.Contract.Operations[1].Privacy.SensitiveInputFields)
	}
}

func TestGroupC_MediumFixtureMultiAppAndNamespace(t *testing.T) {
	root := absPath(t, "../..")
	res := agc.Analyze(root, []string{"./testdata/mediumapp/..."}, nil)
	if res.LoadErr != nil {
		t.Fatalf("unexpected load error: %v", res.LoadErr)
	}
	if res.ExitCode() != 0 {
		t.Fatalf("expected exit code 0, got %d; diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
	}
	if len(res.Structure.Packages) != 12 {
		t.Fatalf("expected 12 packages, got %d", len(res.Structure.Packages))
	}
	if len(res.Contract.Entrypoints) != 2 {
		t.Fatalf("expected 2 entrypoints (admin-api, public-api), got %d", len(res.Contract.Entrypoints))
	}
	if len(res.Contract.Operations) != 24 {
		t.Fatalf("expected 24 reachable operations, got %d", len(res.Contract.Operations))
	}
	if len(res.Structure.OrphanRoutes) != 1 || res.Structure.OrphanRoutes[0].OperationID != "orphan.debug" {
		t.Fatalf("expected 1 orphan route (orphan.debug), got %+v", res.Structure.OrphanRoutes)
	}

	// Verify (entrypointId, operationId) namespace separation for shared "users.get"
	var sawAdminUsers, sawPublicUsers bool
	for _, op := range res.Contract.Operations {
		if op.OperationID == "users.get" {
			if op.EntrypointID == "admin-api" {
				sawAdminUsers = true
			}
			if op.EntrypointID == "public-api" {
				sawPublicUsers = true
			}
		}
	}
	if !sawAdminUsers || !sawPublicUsers {
		t.Fatalf("expected users.get in both admin-api and public-api namespaces")
	}
}

func TestGroupD_ThreeProjectionsDeterminismAndCommentIsolation(t *testing.T) {
	tmp := t.TempDir()
	toolsRoot := absPath(t, "../..")
	goortRoot := absPath(t, "../../..")

	goMod := "module example.com/projtest\ngo 1.27.4\nrequire github.com/ShumaKitayama/goort v0.0.0\nreplace github.com/ShumaKitayama/goort => " + goortRoot + "\n"
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = toolsRoot

	srcA := `package projtest
import (
	"context"
	"github.com/ShumaKitayama/goort"
)
type Out struct { Status string ` + "`json:\"status\"`" + ` }
func Handler(context.Context, goort.NoInput) (Out, error) { return Out{Status: "ok"}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "proj-api"},
		goort.PublicGet(goort.PublicSpec{ID: "health.get", Path: "/health"}, Handler),
	)
}
`
	srcB := `package projtest
import (
	"context"
	"github.com/ShumaKitayama/goort"
)
// Added comments and blank lines shift line numbers without changing the contract.


type Out struct { Status string ` + "`json:\"status\"`" + ` }

func Handler(context.Context, goort.NoInput) (Out, error) { return Out{Status: "ok"}, nil }

func New() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "proj-api"},
		goort.PublicGet(goort.PublicSpec{ID: "health.get", Path: "/health"}, Handler),
	)
}
`
	mainPath := filepath.Join(tmp, "app.go")
	if err := os.WriteFile(mainPath, []byte(srcA), 0o644); err != nil {
		t.Fatal(err)
	}
	resA := agc.Analyze(tmp, []string{"."}, nil)
	if resA.ExitCode() != 0 {
		t.Fatalf("resA failed: %d %+v", resA.ExitCode(), resA.Graph.Diagnostics)
	}
	cBytesA, _ := schema.CanonicalJSON(resA.Contract)
	digA, _ := resA.Contract.Digest()

	if err := os.WriteFile(mainPath, []byte(srcB), 0o644); err != nil {
		t.Fatal(err)
	}
	resB := agc.Analyze(tmp, []string{"."}, nil)
	if resB.ExitCode() != 0 {
		t.Fatalf("resB failed: %d %+v", resB.ExitCode(), resB.Graph.Diagnostics)
	}
	cBytesB, _ := schema.CanonicalJSON(resB.Contract)
	digB, _ := resB.Contract.Digest()

	if !bytes.Equal(cBytesA, cBytesB) || digA != digB {
		t.Fatalf("ContractProjection changed after comment/line shift!\nA=%s\nB=%s", cBytesA, cBytesB)
	}
	if resA.Structure.Operations[0].SourceLocation.Line == resB.Structure.Operations[0].SourceLocation.Line {
		t.Fatalf("expected StructureProjection line number to change, stayed %d", resA.Structure.Operations[0].SourceLocation.Line)
	}
}

func TestGroupE_StaticRulesAndExitCodes(t *testing.T) {
	goortRoot := absPath(t, "../../..")

	runCase := func(t *testing.T, src string) agc.AnalysisResult {
		t.Helper()
		tmp := t.TempDir()
		goMod := "module example.com/rulecase\ngo 1.27.4\nrequire github.com/ShumaKitayama/goort v0.0.0\nreplace github.com/ShumaKitayama/goort => " + goortRoot + "\n"
		if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte(goMod), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, "app.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return agc.Analyze(tmp, []string{"."}, nil)
	}

	hasRule := func(res agc.AnalysisResult, rule string) bool {
		return slices.ContainsFunc(res.Graph.Diagnostics, func(d agc.Diagnostic) bool {
			return d.RuleID == rule
		})
	}

	t.Run("GOORT-AGC-001_dynamic_route_branch", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "github.com/ShumaKitayama/goort")
type Out struct { S string `+"`json:\"s\"`"+` }
func H(context.Context, goort.NoInput) (Out, error) { return Out{}, nil }
func Routes(flag bool) []goort.Route {
	if flag { return []goort.Route{goort.PublicGet(goort.PublicSpec{ID: "a.b", Path: "/a"}, H)} }
	return nil
}
func New() (*goort.App, error) { return goort.New(goort.Options{}, Routes(true)...) }
`)
		if res.ExitCode() != 1 || !hasRule(res, "GOORT-AGC-001") {
			t.Fatalf("expected Exit 1 + GOORT-AGC-001, got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("GOORT-AGC-002_duplicate_op_id", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "github.com/ShumaKitayama/goort")
type Out struct { S string `+"`json:\"s\"`"+` }
func H(context.Context, goort.NoInput) (Out, error) { return Out{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{},
		goort.PublicGet(goort.PublicSpec{ID: "dup.op", Path: "/a"}, H),
		goort.PublicGet(goort.PublicSpec{ID: "dup.op", Path: "/b"}, H),
	)
}
`)
		if res.ExitCode() != 1 || !hasRule(res, "GOORT-AGC-002") {
			t.Fatalf("expected Exit 1 + GOORT-AGC-002, got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("GOORT-AGC-003_unsupported_int", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "github.com/ShumaKitayama/goort")
type BadOut struct { N int `+"`json:\"n\"`"+` }
func H(context.Context, goort.NoInput) (BadOut, error) { return BadOut{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{}, goort.PublicGet(goort.PublicSpec{ID: "bad.int", Path: "/a"}, H))
}
`)
		if res.ExitCode() != 1 || !hasRule(res, "GOORT-AGC-003") {
			t.Fatalf("expected Exit 1 + GOORT-AGC-003, got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("GOORT-PRIV-001_sensitive_in_output", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "github.com/ShumaKitayama/goort")
type AliasSec = goort.Sensitive[string]
type BadOut struct { Email AliasSec `+"`json:\"email\"`"+` }
func H(context.Context, goort.NoInput) (BadOut, error) { return BadOut{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{}, goort.PublicGet(goort.PublicSpec{ID: "bad.priv", Path: "/a"}, H))
}
`)
		if res.ExitCode() != 1 || !hasRule(res, "GOORT-PRIV-001") {
			t.Fatalf("expected Exit 1 + GOORT-PRIV-001, got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("GOORT-PRIV-002_sensitive_in_query", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "github.com/ShumaKitayama/goort")
type BadIn struct { Query struct { Email goort.Sensitive[string] `+"`query:\"email\"`"+` } }
type Out struct { S string `+"`json:\"s\"`"+` }
func H(context.Context, BadIn) (Out, error) { return Out{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{}, goort.PublicGet(goort.PublicSpec{ID: "bad.query", Path: "/a"}, H))
}
`)
		if res.ExitCode() != 1 || !hasRule(res, "GOORT-PRIV-002") {
			t.Fatalf("expected Exit 1 + GOORT-PRIV-002, got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("GOORT-PRIV-003_unsafe_with_sensitive_and_private_field_allowed", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "unsafe"; "github.com/ShumaKitayama/goort")
type Holder struct { secret goort.Sensitive[string] }
type In struct { Body struct { Email goort.Sensitive[string] `+"`json:\"email\" goort:\"required,email\"`"+` } }
type Out struct { S string `+"`json:\"s\"`"+` }
func H(context.Context, In) (Out, error) { _ = unsafe.Sizeof(0); _ = Holder{}; return Out{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{}, goort.PublicPost(goort.PublicSpec{ID: "ok.post", Path: "/a"}, H))
}
`)
		if !hasRule(res, "GOORT-PRIV-003") {
			t.Fatalf("expected GOORT-PRIV-003 warning, got %+v", res.Graph.Diagnostics)
		}
		if res.ExitCode() != 0 {
			t.Fatalf("GOORT-PRIV-003 is WARN (exit 0), got %d", res.ExitCode())
		}
	})

	t.Run("GOORT-AUTH-001_dynamic_permission", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("net/http"; "context"; "os"; "github.com/ShumaKitayama/goort")
type Stub struct{}
func (Stub) Authenticate(*http.Request) (goort.Identity, error) { return goort.Identity{Principal: "u"}, nil }
func (Stub) AuthorizeAuth(context.Context, goort.Identity, string) error { return nil }
func (Stub) AuthorizeTenant(context.Context, goort.Identity, string, string) error { return nil }
type In struct { Path struct { TenantID string `+"`path:\"tenantId\" goort:\"required,uuid\"`"+` } }
type Out struct { S string `+"`json:\"s\"`"+` }
func H(goort.TenantContext, In) (Out, error) { return Out{}, nil }
func New() (*goort.App, error) {
	s := Stub{}
	return goort.New(goort.Options{Authenticator: s, Authorizer: s},
		goort.TenantGet(goort.TenantSpec{ID: "t.get", Path: "/t/{tenantId}", Permission: os.Getenv("PERM")}, H),
	)
}
`)
		if res.ExitCode() != 1 || !hasRule(res, "GOORT-AUTH-001") {
			t.Fatalf("expected Exit 1 + GOORT-AUTH-001, got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("GOORT-REL-001_context_background_in_handler", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "github.com/ShumaKitayama/goort")
type Out struct { S string `+"`json:\"s\"`"+` }
func H(context.Context, goort.NoInput) (Out, error) { _ = context.Background(); return Out{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{}, goort.PublicGet(goort.PublicSpec{ID: "rel.get", Path: "/a"}, H))
}
`)
		if !hasRule(res, "GOORT-REL-001") || res.ExitCode() != 0 {
			t.Fatalf("expected GOORT-REL-001 WARN (exit 0), got exit=%d diags=%+v", res.ExitCode(), res.Graph.Diagnostics)
		}
	})

	t.Run("Dynamic_TrustedOrigins_Permitted_Unknown_Exit0", func(t *testing.T) {
		res := runCase(t, `package rulecase
import ("context"; "os"; "strings"; "github.com/ShumaKitayama/goort")
type Out struct { S string `+"`json:\"s\"`"+` }
func H(context.Context, goort.NoInput) (Out, error) { return Out{}, nil }
func New() (*goort.App, error) {
	return goort.New(goort.Options{TrustedOrigins: strings.Split(os.Getenv("ORIGINS"), ",")},
		goort.PublicGet(goort.PublicSpec{ID: "dyn.csrf", Path: "/a"}, H),
	)
}
`)
		if res.ExitCode() != 0 {
			t.Fatalf("expected Exit 0 for env TrustedOrigins, got %d", res.ExitCode())
		}
		if res.Contract.Entrypoints[0].CSRFContract.TrustedOrigins != nil {
			t.Fatalf("expected nil (JSON null) TrustedOrigins, got %v", res.Contract.Entrypoints[0].CSRFContract.TrustedOrigins)
		}
	})

	t.Run("SyntaxError_ExitCode2", func(t *testing.T) {
		res := runCase(t, `package rulecase
func Broken( {
`)
		if res.ExitCode() != 2 {
			t.Fatalf("expected Exit 2 on syntax error, got %d", res.ExitCode())
		}
		if !strings.Contains(res.LoadErr.Error(), "packages") && res.LoadErr == nil {
			t.Fatal("expected non-nil LoadErr")
		}
	})
}

func BenchmarkAGC_SmallFresh(b *testing.B) {
	root := absPath(b, "../..")
	b.ReportAllocs()
	for b.Loop() {
		res := agc.Analyze(root, []string{"./testdata/smallapp"}, nil)
		if res.ExitCode() != 0 {
			b.Fatalf("unexpected exit %d", res.ExitCode())
		}
	}
}

func BenchmarkAGC_MediumFresh(b *testing.B) {
	root := absPath(b, "../..")
	b.ReportAllocs()
	for b.Loop() {
		res := agc.Analyze(root, []string{"./testdata/mediumapp/..."}, nil)
		if res.ExitCode() != 0 {
			b.Fatalf("unexpected exit %d", res.ExitCode())
		}
	}
}
