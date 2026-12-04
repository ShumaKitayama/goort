package agc

// AnalyzePackageLocal runs package-local AGC rule checks on a single LoadedPackage
// without writing cache entries or performing global graph aggregation.
// It shares the exact same extraction and rule logic as full AGC.
func AnalyzePackageLocal(rootDir string, pkg *LoadedPackage) []Diagnostic {
	if pkg == nil {
		return nil
	}
	sum := ExtractPackageSummary(rootDir, pkg)
	var diags []Diagnostic
	diags = append(diags, sum.Diagnostics...)
	for _, b := range sum.Builders {
		diags = append(diags, b.Diagnostics...)
	}
	sortDiagnostics(diags)
	return diags
}
