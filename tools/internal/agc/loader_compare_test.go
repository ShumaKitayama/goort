package agc

import (
	"encoding/json/v2"
	"path/filepath"
	"testing"
)

func TestLoaderCandidatesParity(t *testing.T) {
	fixtures := []string{
		filepath.Join("..", "..", "testdata", "smallapp"),
		filepath.Join("..", "..", "testdata", "mediumapp"),
	}
	loaders := []struct {
		name   string
		loader Loader
	}{
		{"CandidateA_LimitedPackages", LimitedPackagesLoader{}},
		{"CandidateB_ExportData", ExportDataLoader{}},
	}

	for _, dir := range fixtures {
		ref := AnalyzeWithLoader(FreshPackagesLoader{}, dir, []string{"./..."}, nil)
		if ref.LoadErr != nil {
			t.Fatalf("reference load error on %s: %v", dir, ref.LoadErr)
		}
		refBytes, err := json.Marshal(ref)
		if err != nil {
			t.Fatalf("marshal ref: %v", err)
		}

		for _, cand := range loaders {
			got := AnalyzeWithLoader(cand.loader, dir, []string{"./..."}, nil)
			if got.LoadErr != nil {
				t.Fatalf("%s load error on %s: %v", cand.name, dir, got.LoadErr)
			}
			gotBytes, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("marshal %s: %v", cand.name, err)
			}
			if string(refBytes) != string(gotBytes) {
				t.Fatalf("%s parity mismatch on %s:\nref=%s\ngot=%s", cand.name, dir, string(refBytes), string(gotBytes))
			}
		}

		// Verify PackageSummary + AggregateSummaries parity
		pkgs, err := LimitedPackagesLoader{}.Load(dir, []string{"./..."}, nil)
		if err != nil {
			t.Fatalf("LimitedPackagesLoader.Load(%s): %v", dir, err)
		}
		summaries := make([]*PackageSummary, 0, len(pkgs))
		for _, p := range pkgs {
			s := ExtractPackageSummary(dir, p)
			summaries = append(summaries, &s)
		}
		agg := AggregateSummaries([]string{"./..."}, nil, summaries)
		aggBytes, err := json.Marshal(agg)
		if err != nil {
			t.Fatalf("marshal aggregate: %v", err)
		}
		if string(refBytes) != string(aggBytes) {
			t.Fatalf("PackageSummary aggregate parity mismatch on %s:\nref=%s\nagg=%s", dir, string(refBytes), string(aggBytes))
		}
	}
}

func BenchmarkLoaderComparison_Medium(b *testing.B) {
	dir := filepath.Join("..", "..", "testdata", "mediumapp")
	b.Run("Reference_FreshPackages", func(b *testing.B) {
		for b.Loop() {
			res := AnalyzeWithLoader(FreshPackagesLoader{}, dir, []string{"./..."}, nil)
			if res.LoadErr != nil {
				b.Fatal(res.LoadErr)
			}
		}
	})
	b.Run("CandidateA_LimitedPackages", func(b *testing.B) {
		for b.Loop() {
			res := AnalyzeWithLoader(LimitedPackagesLoader{}, dir, []string{"./..."}, nil)
			if res.LoadErr != nil {
				b.Fatal(res.LoadErr)
			}
		}
	})
	b.Run("CandidateB_ExportData", func(b *testing.B) {
		for b.Loop() {
			res := AnalyzeWithLoader(ExportDataLoader{}, dir, []string{"./..."}, nil)
			if res.LoadErr != nil {
				b.Fatal(res.LoadErr)
			}
		}
	})
}
