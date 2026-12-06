package main

import (
	goortanalysis "github.com/ShumaKitayama/goort/tools/internal/analysis"
	"golang.org/x/tools/go/analysis/unitchecker"
)

func main() {
	unitchecker.Main(goortanalysis.Analyzer)
}
