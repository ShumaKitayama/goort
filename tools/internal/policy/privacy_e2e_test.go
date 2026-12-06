package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

const privHeader = `package privtest

import (
	"context"
	"net/http"

	g "github.com/ShumaKitayama/goort"
)

var _ = http.StatusOK
var _ context.Context

type Out struct {
	OK string ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}
`

// privWorkspaceResult runs Fresh AGC over a temporary module built from src.
func privWorkspaceResult(t *testing.T, src string) agc.AnalysisResult {
	t.Helper()
	ws := t.TempDir()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/privtest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "app.go"), []byte(privHeader+src), 0o644); err != nil {
		t.Fatal(err)
	}
	return agc.Analyze(ws, []string{"./..."}, nil)
}

func privSet(t *testing.T, src string) contracts.SnapshotSet {
	t.Helper()
	res := privWorkspaceResult(t, src)
	if res.LoadErr != nil || res.ExitCode() != 0 {
		t.Fatalf("AGC failed: loadErr=%v exit=%d diags=%+v", res.LoadErr, res.ExitCode(), res.Graph.Diagnostics)
	}
	set, err := contracts.BuildSnapshotSet(res)
	if err != nil {
		t.Fatalf("BuildSnapshotSet: %v", err)
	}
	return set
}

// privEvaluate drives the full Go Source -> Fresh AGC -> Snapshot -> Semantic Diff -> Policy path.
func privEvaluate(t *testing.T, baseSrc, candSrc string) PolicyResult {
	t.Helper()
	base := privSet(t, baseSrc)
	cand := privSet(t, candSrc)
	diff := contracts.DiffSnapshotSets(base, cand)
	return Evaluate(diff, BuiltinDefaultPolicy(), "builtin")
}

func findFinding(res PolicyResult, ruleID, pathSubstr string) *Finding {
	for i := range res.Findings {
		f := &res.Findings[i]
		if f.RuleID == ruleID && strings.Contains(f.ContractPath, pathSubstr) {
			return f
		}
	}
	return nil
}

func app(opID, path, in, route string) string {
	return fmt.Sprintf(`
%s

func Handle(context.Context, In) (Out, error) { return Out{OK: "ok"}, nil }

func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "priv-api"},
		%s,
	)
}
`, in, route)
}

const baseIn = "type In struct {\n\tBody struct {\n\t\tName string `json:\"name\" goort:\"non_sensitive\"`\n\t}\n}"

const baseRoute = `g.PublicPost(g.PublicSpec{ID: "items.create", Path: "/items", Status: http.StatusCreated}, Handle)`

func TestPrivacyE2E_GoSourceToPolicy(t *testing.T) {
	baseSrc := app("items.create", "/items", baseIn, baseRoute)

	t.Run("new Operation with unclassified field requires REVIEW", func(t *testing.T) {
		cand := baseSrc + `
type In2 struct {
	Body struct {
		Note string ` + "`json:\"note\"`" + `
	}
}
func Handle2(context.Context, In2) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) { return nil, nil }
`
		_ = cand
		candSrc := app("", "", baseIn+`
type In2 struct {
	Body struct {
		Note string `+"`json:\"note\"`"+`
	}
}
func Handle2(context.Context, In2) (Out, error) { return Out{OK: "ok"}, nil }`,
			baseRoute+",\n\t\tg.PublicPost(g.PublicSpec{ID: \"items.note\", Path: \"/items/note\", Status: http.StatusCreated}, Handle2)")
		res := privEvaluate(t, baseSrc, candSrc)
		if f := findFinding(res, "GOORT-RATCHET-PRIV-003", "input.body.note"); f == nil {
			t.Fatalf("expected PRIV-003 for new operation unclassified field, findings=%+v", res.Findings)
		}
		if res.Decision != DecisionReview && res.Decision != DecisionBlock {
			t.Fatalf("expected at least REVIEW, got %s", res.Decision)
		}
	})

	t.Run("new Operation with Sensitive input is evaluated", func(t *testing.T) {
		candSrc := app("", "", baseIn+`
type In2 struct {
	Body struct {
		Secret g.Sensitive[string] `+"`json:\"secret\"`"+`
	}
}
func Handle2(context.Context, In2) (Out, error) { return Out{OK: "ok"}, nil }`,
			baseRoute+",\n\t\tg.PublicPost(g.PublicSpec{ID: \"items.secret\", Path: \"/items/secret\", Status: http.StatusCreated}, Handle2)")
		res := privEvaluate(t, baseSrc, candSrc)
		if findFinding(res, "GOORT-RATCHET-PRIV-002", "input.body.secret") == nil {
			t.Fatalf("expected PRIV-002 for new Sensitive input, findings=%+v", res.Findings)
		}
	})

	t.Run("new Operation with Sensitive output is INVALID at analysis", func(t *testing.T) {
		candSrc := app("", "", baseIn+`
type Out2 struct {
	Secret g.Sensitive[string] `+"`json:\"secret\"`"+`
}
func Handle2(context.Context, In) (Out2, error) { return Out2{}, nil }`,
			baseRoute+",\n\t\tg.PublicPost(g.PublicSpec{ID: \"items.leak\", Path: \"/items/leak\", Status: http.StatusCreated}, Handle2)")
		res := privWorkspaceResult(t, candSrc)
		ok := res.LoadErr == nil && res.ExitCode() == 0
		if ok {
			if _, err := contracts.BuildSnapshotSet(res); err == nil {
				t.Fatal("expected Sensitive output to be rejected (INVALID)")
			}
		}
	})

	t.Run("nested DTO unclassified field", func(t *testing.T) {
		candSrc := app("", "", baseIn+`
type Inner struct {
	Deep string `+"`json:\"deep\"`"+`
}
type In2 struct {
	Body struct {
		Wrap Inner `+"`json:\"wrap\"`"+`
	}
}
func Handle2(context.Context, In2) (Out, error) { return Out{OK: "ok"}, nil }`,
			baseRoute+",\n\t\tg.PublicPost(g.PublicSpec{ID: \"items.nested\", Path: \"/items/nested\", Status: http.StatusCreated}, Handle2)")
		res := privEvaluate(t, baseSrc, candSrc)
		if findFinding(res, "GOORT-RATCHET-PRIV-003", "wrap.children.deep") == nil {
			t.Fatalf("expected PRIV-003 on nested field, findings=%+v", res.Findings)
		}
	})

	t.Run("slice element unclassified", func(t *testing.T) {
		candSrc := app("", "", baseIn+`
type In2 struct {
	Body struct {
		Tags []string `+"`json:\"tags\"`"+`
	}
}
func Handle2(context.Context, In2) (Out, error) { return Out{OK: "ok"}, nil }`,
			baseRoute+",\n\t\tg.PublicPost(g.PublicSpec{ID: \"items.tags\", Path: \"/items/tags\", Status: http.StatusCreated}, Handle2)")
		res := privEvaluate(t, baseSrc, candSrc)
		if findFinding(res, "GOORT-RATCHET-PRIV-003", "tags.element") == nil {
			t.Fatalf("expected PRIV-003 on slice element, findings=%+v", res.Findings)
		}
	})

	t.Run("existing Operation gains nested unclassified struct", func(t *testing.T) {
		candSrc := app("", "", `
type Inner struct {
	Deep string `+"`json:\"deep\"`"+`
}
type In struct {
	Body struct {
		Name string `+"`json:\"name\" goort:\"non_sensitive\"`"+`
		Wrap Inner  `+"`json:\"wrap\"`"+`
	}
}`, baseRoute)
		res := privEvaluate(t, baseSrc, candSrc)
		if findFinding(res, "GOORT-RATCHET-PRIV-003", "wrap.children.deep") == nil {
			t.Fatalf("expected PRIV-003 on nested field added to existing op, findings=%+v", res.Findings)
		}
	})

	t.Run("Sensitive to plain type is BLOCK", func(t *testing.T) {
		sensIn := "type In struct {\n\tBody struct {\n\t\tName g.Sensitive[string] `json:\"name\"`\n\t}\n}"
		plainIn := "type In struct {\n\tBody struct {\n\t\tName string `json:\"name\" goort:\"non_sensitive\"`\n\t}\n}"
		res := privEvaluate(t, app("", "", sensIn, baseRoute), app("", "", plainIn, baseRoute))
		if res.Decision != DecisionBlock {
			t.Fatalf("expected BLOCK for Sensitive -> plain, got %s findings=%+v", res.Decision, res.Findings)
		}
		unkIn := "type In struct {\n\tBody struct {\n\t\tName string `json:\"name\"`\n\t}\n}"
		res2 := privEvaluate(t, app("", "", sensIn, baseRoute), app("", "", unkIn, baseRoute))
		if res2.Decision != DecisionBlock {
			t.Fatalf("expected BLOCK for Sensitive -> unknown, got %s", res2.Decision)
		}
	})

	t.Run("known classification to UNKNOWN is REVIEW", func(t *testing.T) {
		unkIn := "type In struct {\n\tBody struct {\n\t\tName string `json:\"name\"`\n\t}\n}"
		res := privEvaluate(t, baseSrc, app("", "", unkIn, baseRoute))
		if findFinding(res, "GOORT-RATCHET-PRIV-003", "name.privacy") == nil || res.Decision == DecisionPass {
			t.Fatalf("expected PRIV-003 REVIEW for non_sensitive -> unknown, decision=%s findings=%+v", res.Decision, res.Findings)
		}
	})

	t.Run("unknown to explicit non_sensitive requires REVIEW", func(t *testing.T) {
		unkIn := "type In struct {\n\tBody struct {\n\t\tName string `json:\"name\"`\n\t}\n}"
		res := privEvaluate(t, app("", "", unkIn, baseRoute), baseSrc)
		if findFinding(res, "GOORT-RATCHET-PRIV-004", "name.privacy") == nil || res.Decision == DecisionPass {
			t.Fatalf("expected PRIV-004 REVIEW for unknown -> non_sensitive, decision=%s", res.Decision)
		}
	})

	t.Run("new App operations with unclassified fields", func(t *testing.T) {
		candSrc := baseSrc + `
type In3 struct {
	Body struct {
		Other string ` + "`json:\"other\"`" + `
	}
}
func Handle3(context.Context, In3) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp2() (*g.App, error) {
	return g.New(g.Options{AppID: "priv-api-2"},
		g.PublicPost(g.PublicSpec{ID: "other.create", Path: "/other", Status: http.StatusCreated}, Handle3),
	)
}
`
		res := privEvaluate(t, baseSrc, candSrc)
		if findFinding(res, "GOORT-RATCHET-PRIV-003", "input.body.other") == nil {
			t.Fatalf("expected PRIV-003 for operation inside a new App, findings=%+v", res.Findings)
		}
	})

	t.Run("mixed sensitive downgrade and safe change stays BLOCK", func(t *testing.T) {
		sensIn := "type In struct {\n\tBody struct {\n\t\tName g.Sensitive[string] `json:\"name\"`\n\t}\n}"
		mixedIn := "type In struct {\n\tBody struct {\n\t\tName string `json:\"name\" goort:\"non_sensitive\"`\n\t\tNick string `json:\"nick\" goort:\"non_sensitive\"`\n\t}\n}"
		res := privEvaluate(t, app("", "", sensIn, baseRoute), app("", "", mixedIn, baseRoute))
		if res.Decision != DecisionBlock {
			t.Fatalf("expected BLOCK to be preserved, got %s", res.Decision)
		}
	})

	t.Run("safety floor for privacy rules cannot be weakened", func(t *testing.T) {
		cfg := BuiltinDefaultPolicy()
		cfg.RuleOverrides = map[string]Decision{"GOORT-RATCHET-PRIV-003": DecisionInfo}
		if err := ValidatePolicyConfig(cfg); err == nil {
			t.Fatal("expected policy to reject weakening PRIV-003 safety floor")
		}
		cfg.RuleOverrides = map[string]Decision{"GOORT-RATCHET-PRIV-004": DecisionInfo}
		if err := ValidatePolicyConfig(cfg); err == nil {
			t.Fatal("expected policy to reject weakening PRIV-004 safety floor")
		}
	})
}
