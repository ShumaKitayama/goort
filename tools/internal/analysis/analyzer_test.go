package analysis_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func TestGoortVetMatchesAGC(t *testing.T) {
	binDir := t.TempDir()
	vetBin := filepath.Join(binDir, "goort-vet")
	buildCmd := exec.Command("go", "build", "-o", vetBin, "../../cmd/goort-vet")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build goort-vet failed: %v\n%s", err, string(out))
	}

	ws := t.TempDir()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/vettest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}

	// Clean package
	if err := os.MkdirAll(filepath.Join(ws, "clean"), 0o755); err != nil {
		t.Fatal(err)
	}
	cleanSrc := `package clean

import (
	"context"
	"net/http"

	g "github.com/ShumaKitayama/goort"
)

type Out struct {
	OK bool ` + "`json:\"ok\"`" + `
}

func CleanHandler(context.Context, g.NoInput) (Out, error) { return Out{OK: true}, nil }

func Route() g.Route {
	return g.PublicGet(g.PublicSpec{ID: "clean.ok", Path: "/ok", Status: http.StatusOK}, CleanHandler)
}
`
	if err := os.WriteFile(filepath.Join(ws, "clean", "clean.go"), []byte(cleanSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// Violating package with import alias + type alias + Sensitive in Output + Sensitive in Query + unsafe + context.Background
	if err := os.MkdirAll(filepath.Join(ws, "bad"), 0o755); err != nil {
		t.Fatal(err)
	}
	badSrc := `package bad

import (
	"context"
	"net/http"
	_ "unsafe"

	g "github.com/ShumaKitayama/goort"
)

type SecretAlias = g.Sensitive[string]

type BadIn struct {
	Query struct {
		Token SecretAlias ` + "`query:\"token\"`" + `
	}
}

type BadOut struct {
	Secret g.Sensitive[string] ` + "`json:\"secret\"`" + `
}

func HandlerOut(_ g.AuthContext, _ g.NoInput) (BadOut, error) { return BadOut{}, nil }
func HandlerIn(_ g.AuthContext, _ BadIn) (struct{ OK bool ` + "`json:\"ok\"`" + ` }, error) {
	return struct{ OK bool ` + "`json:\"ok\"`" + ` }{OK: true}, nil
}
func HandlerPerm(_ g.AuthContext, _ g.NoInput) (struct{ OK bool ` + "`json:\"ok\"`" + ` }, error) {
	return struct{ OK bool ` + "`json:\"ok\"`" + ` }{OK: true}, nil
}
func HandlerCtx(_ g.AuthContext, _ g.NoInput) (struct{ OK bool ` + "`json:\"ok\"`" + ` }, error) {
	_ = context.Background()
	return struct{ OK bool ` + "`json:\"ok\"`" + ` }{OK: true}, nil
}

func BadRoute1() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "bad.out", Path: "/bad1", Permission: "bad:read", Status: http.StatusOK}, HandlerOut)
}
func BadRoute2() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "bad.in", Path: "/bad2", Permission: "bad:read", Status: http.StatusOK}, HandlerIn)
}
var dynPerm = "bad:read"

func BadRoute3() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "bad.perm", Path: "/bad3", Permission: dynPerm, Status: http.StatusOK}, HandlerPerm)
}
func BadRoute4() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "bad.ctx", Path: "/bad4", Permission: "bad:read", Status: http.StatusOK}, HandlerCtx)
}
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "bad-app"}, BadRoute1(), BadRoute2(), BadRoute3(), BadRoute4())
}
`
	if err := os.WriteFile(filepath.Join(ws, "bad", "bad.go"), []byte(badSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Run go vet -vettool on clean package -> must exit 0
	cmdClean := exec.Command("go", "vet", "-vettool="+vetBin, "./clean")
	cmdClean.Dir = ws
	if out, err := cmdClean.CombinedOutput(); err != nil {
		t.Fatalf("expected clean package to pass goort-vet, got %v\n%s", err, string(out))
	}

	// 2. Run go vet -vettool on bad package -> must exit non-zero and report matching rules
	cmdBad := exec.Command("go", "vet", "-vettool="+vetBin, "./bad")
	cmdBad.Dir = ws
	outBad, errBad := cmdBad.CombinedOutput()
	if errBad == nil {
		t.Fatalf("expected goort-vet to report violations on ./bad")
	}
	vetOutput := string(outBad)
	expectedRules := []string{"GOORT-PRIV-001", "GOORT-PRIV-002", "GOORT-PRIV-003", "GOORT-AUTH-001", "GOORT-REL-001"}
	for _, rule := range expectedRules {
		if !strings.Contains(vetOutput, rule) {
			t.Fatalf("goort-vet output missing %s:\n%s", rule, vetOutput)
		}
	}

	// 3. Compare with AGC Check
	res, _ := agc.AnalyzeIncrementalContext(t.Context(), ws, []string{"./bad"}, nil, agc.IncrementalOptions{NoCache: true})
	if res.LoadErr != nil {
		t.Fatalf("AGC load error: %v", res.LoadErr)
	}
	for _, rule := range expectedRules {
		found := false
		for _, d := range res.Graph.Diagnostics {
			if d.RuleID == rule {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("AGC missing rule %s that goort-vet reported", rule)
		}
	}
}
