package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"github.com/goort-dev/goort/internal/analyzer"
	"github.com/goort-dev/goort/internal/openapi"
	"github.com/goort-dev/goort/spike/fixture"
	"github.com/goort-dev/goort/spike/option_a_stdlib"
	"github.com/goort-dev/goort/spike/option_b_huma"
)

func main() {
	emitOpenAPI := flag.String("emit-openapi", "", "path to write OpenAPI 3.1 JSON and exit")
	option := flag.String("option", "a", "server option to run: a or b")
	addr := flag.String("addr", "127.0.0.1:0", "listen address")
	flag.Parse()

	if *emitOpenAPI != "" {
		root, err := filepath.Abs("../..")
		if err != nil {
			log.Fatal(err)
		}
		g, err := analyzer.AnalyzePackage(root, "./spike/fixture")
		if err != nil {
			log.Fatal(err)
		}
		b, err := openapi.GenerateOpenAPI31(g)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(*emitOpenAPI, b, 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("wrote %s (%d bytes)\n", *emitOpenAPI, len(b))
		return
	}

	var handler http.Handler
	var err error
	cnt := &fixture.Counters{}
	switch *option {
	case "a":
		handler, err = option_a_stdlib.NewServer(option_a_stdlib.Config{Counters: cnt})
	case "b":
		handler, err = option_b_huma.NewServer(option_b_huma.Config{Counters: cnt})
	default:
		log.Fatalf("unknown option %q", *option)
	}
	if err != nil {
		log.Fatal(err)
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("LISTENING http://%s\n", ln.Addr().String())
	log.Fatal(http.Serve(ln, handler))
}
