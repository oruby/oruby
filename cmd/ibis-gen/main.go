// Command ibis-gen generates idiomatic Go models, I18n tables, views, and
// net/http routes from a booted Rails semantic snapshot JSON file.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/oruby/oruby/ibis/codegen"
	"github.com/oruby/oruby/ibis/snapshot"
)

func main() {
	snapPath := flag.String("snapshot", "", "path to Rails snapshot JSON")
	outDir := flag.String("out", ".", "output directory for generated Go files")
	pkg := flag.String("pkg", "main", "Go package name for generated files")
	flag.Parse()

	if *snapPath == "" {
		fmt.Fprintln(os.Stderr, "ibis-gen: -snapshot is required")
		os.Exit(2)
	}

	snap, err := snapshot.ReadFile(*snapPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ibis-gen: read snapshot: %v\n", err)
		os.Exit(1)
	}
	if err := codegen.Generate(snap, *outDir, *pkg); err != nil {
		fmt.Fprintf(os.Stderr, "ibis-gen: generate: %v\n", err)
		os.Exit(1)
	}
}
