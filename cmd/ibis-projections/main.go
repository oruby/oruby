package main

import (
	"fmt"
	"log"
	"os"

	"github.com/oruby/oruby/internal/ibis"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "Usage: ibis-projections projections.json > projections.go")
		os.Exit(2)
	}
	in, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer in.Close()
	code, err := ibis.GenerateProjections(in)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := os.Stdout.Write(code); err != nil {
		log.Fatal(err)
	}
}
