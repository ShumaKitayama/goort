package openapicompat_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/openapicompat"
)

func benchOASDiffBin(b *testing.B) string {
	b.Helper()
	if p := os.Getenv("GOORT_OASDIFF_BIN"); p != "" {
		return p
	}
	const def = "/tmp/goort-p1a2-tools/oasdiff"
	if _, err := os.Stat(def); err == nil {
		return def
	}
	b.Fatalf("pinned oasdiff binary not found; set GOORT_OASDIFF_BIN or install to %s", def)
	return ""
}

func writeBenchFixture(b *testing.B, numRoutes int) string {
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
	goMod := fmt.Sprintf("module example.com/benchapp\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(sb.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	return dir
}

func benchFileSHA256(b *testing.B, p string) string {
	b.Helper()
	f, err := os.Open(p)
	if err != nil {
		b.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		b.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func runCompatBench(b *testing.B, numRoutes int) {
	oasBin := benchOASDiffBin(b)
	oasSHA := benchFileSHA256(b, oasBin)
	baseDir := writeBenchFixture(b, numRoutes)
	candDir := writeBenchFixture(b, numRoutes)
	for b.Loop() {
		res, err := openapicompat.Compare(b.Context(), openapicompat.Request{
			BaseDir:               baseDir,
			CandidateDir:          candDir,
			OASDiffBin:            oasBin,
			ExpectedOASDiffSHA256: oasSHA,
		})
		if err != nil || res.Report.Decisions.LocalDecision != openapicompat.DecisionPass {
			b.Fatalf("Compare failed: err=%v decision=%s", err, res.Report.Decisions.LocalDecision)
		}
	}
}

func BenchmarkOpenAPICompat_Small(b *testing.B)  { runCompatBench(b, 3) }
func BenchmarkOpenAPICompat_Medium(b *testing.B) { runCompatBench(b, 15) }
func BenchmarkOpenAPICompat_Large(b *testing.B)  { runCompatBench(b, 50) }
