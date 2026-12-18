// Package codegen generates idiomatic, typed Go models, I18n tables, views,
// and net/http route handlers from a booted Rails semantic snapshot.
package codegen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/oruby/oruby/ibis/snapshot"
)

// Generate writes ibis_models_gen.go, ibis_i18n_gen.go, ibis_views_gen.go, and
// ibis_routes_gen.go into outDir for package pkg.
func Generate(snap *snapshot.Snapshot, outDir, pkg string) error {
	_, err := GenerateWithReport(snap, outDir, pkg)
	return err
}

// GenerateWithReport returns the same route decisions written to the build directory.
func GenerateWithReport(snap *snapshot.Snapshot, outDir, pkg string) (*CompilationReport, error) {
	if snap == nil {
		return nil, fmt.Errorf("ibis/codegen: snapshot is nil")
	}
	if pkg == "" {
		pkg = "main"
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}

	report := &CompilationReport{}
	files := []struct {
		name string
		fn   func(*snapshot.Snapshot, string) ([]byte, error)
	}{
		{"ibis_models_gen.go", GenerateModels},
		{"ibis_i18n_gen.go", GenerateI18n},
		{"ibis_views_gen.go", GenerateViews},
		{"ibis_routes_gen.go", func(s *snapshot.Snapshot, p string) ([]byte, error) { return generateRoutes(s, p, report) }},
	}

	for _, f := range files {
		src, err := f.fn(snap, pkg)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
		if err := os.WriteFile(filepath.Join(outDir, f.name), src, 0o644); err != nil {
			return nil, err
		}
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(outDir, "ibis-compilation.json"), data, 0o644); err != nil {
		return nil, err
	}
	return report, nil
}
