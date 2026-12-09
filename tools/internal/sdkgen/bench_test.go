package sdkgen_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/sdkgen"
)

func writeBenchSDKFixture(b *testing.B, numRoutes int) string {
	b.Helper()
	var sb strings.Builder
	sb.WriteString(`package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type BenchOut struct {
	OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

func okHandler(_ context.Context, _ goort.NoInput) (BenchOut, error) {
	return BenchOut{OK: true}, nil
}

func main() {
	_, _ = goort.New(
		goort.Options{AppID: "benchapp"},
`)
	for i := range numRoutes {
		fmt.Fprintf(&sb, "\t\tgoort.PublicGet(goort.PublicSpec{ID: \"bench.op_%d\", Path: \"/bench/%d\"}, okHandler),\n", i, i)
	}
	sb.WriteString("\t)\n}\n")

	wd, err := os.Getwd()
	if err != nil {
		b.Fatal(err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	dir := b.TempDir()
	goMod := fmt.Sprintf("module example.com/benchsdk\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(sb.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	return dir
}

func runSDKGenBench(b *testing.B, numRoutes int) {
	toolchainDir := os.Getenv("GOORT_SDKGEN_DIR")
	if toolchainDir == "" {
		const defaultInstalled = "/tmp/goort-p1a4-tools"
		if _, err := os.Stat(filepath.Join(defaultInstalled, "node_modules", "@hey-api", "openapi-ts", "package.json")); err == nil {
			toolchainDir = defaultInstalled
		} else {
			wd, err := os.Getwd()
			if err != nil {
				b.Fatal(err)
			}
			toolchainDir = filepath.Clean(filepath.Join(wd, "..", "..", "sdkgen"))
		}
	}
	dir := writeBenchSDKFixture(b, numRoutes)
	outBase := b.TempDir()

	i := 0
	for b.Loop() {
		outDir := filepath.Join(outBase, fmt.Sprintf("out-%d", i))
		i++
		res, err := sdkgen.Generate(b.Context(), sdkgen.Request{
			Dir:          dir,
			OutDir:       outDir,
			ToolchainDir: toolchainDir,
		})
		if err != nil || res.Report.Status != "PASS" {
			b.Fatalf("sdkgen.Generate failed: err=%v status=%s", err, res.Report.Status)
		}
	}
}

func BenchmarkSDKGen_Small(b *testing.B)  { runSDKGenBench(b, 3) }
func BenchmarkSDKGen_Medium(b *testing.B) { runSDKGenBench(b, 15) }
func BenchmarkSDKGen_Large(b *testing.B)  { runSDKGenBench(b, 50) }
