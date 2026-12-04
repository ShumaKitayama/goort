package main

import (
	goortanalysis "github.com/goort-dev/goort/tools/internal/analysis"
	"golang.org/x/tools/go/analysis/unitchecker"
)

func main() {
	unitchecker.Main(goortanalysis.Analyzer)
}
