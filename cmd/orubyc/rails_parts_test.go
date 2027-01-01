package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The generated file parses, and a gem with changed methods has no entry.
func TestWriteRailsPartsFile(t *testing.T) {
	dir := t.TempDir()
	if err := writeRailsPartsFile(dir, "oruby", []*resolvedGemDir{
		{Name: "activemodel", Version: "9.0", Dir: t.TempDir()}, {Name: "activerecord", Version: "9.0", Dir: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "zz_oruby_rails.go")
	if _, err := parser.ParseFile(token.NewFileSet(), name, nil, 0); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(name)
	if strings.Contains(string(src), `"arel"`) || !strings.Contains(string(src), "SetRailsParts") {
		t.Fatalf("%s", src)
	}
	if !strings.Contains(railsPartsReported, "0 of 4 Rails shortcuts fit activerecord 9.0") || !strings.Contains(railsPartsReported, "off, Ruby runs it (changed: ") {
		t.Fatalf("report: %s", railsPartsReported)
	}
}
