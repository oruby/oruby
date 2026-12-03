package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/internal/ibis"
)

// generateIbisProject exports a Go module that the caller can inspect and build.
func generateIbisProject(mrb *oruby.MrbState, prog, projectDir string, cfg *OrubyConfig, pol *extPolicy, orbPath, output string, verbose bool) (string, error) {
	orb, err := oruby.ReadOrbFile(orbPath)
	if err != nil {
		return "", err
	}
	entry, ok := orb.Entrypoint()
	if !ok || (entry.Kind != oruby.OrbKindMrb && entry.Kind != oruby.OrbKindRuby) {
		return "", fmt.Errorf("Ibis entrypoint %q must be a Ruby file included in the project", cfg.Entrypoint)
	}

	var dir string
	if output == "" {
		dir, err = os.MkdirTemp("", "ibis-")
	} else {
		dir = output
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(projectDir, dir)
		}
		err = os.Mkdir(dir, 0o755)
	}
	if err != nil {
		return "", fmt.Errorf("creating Ibis output directory: %w", err)
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := buildNativeProject(mrb, prog, projectDir, cfg, pol, orbPath, dir, verbose); err != nil {
		return "", err
	}
	if spec := cfg.Compiler.IbisProjections; spec != "" {
		if !filepath.IsAbs(spec) {
			spec = filepath.Join(projectDir, spec)
		}
		in, err := os.Open(spec)
		if err != nil {
			return "", err
		}
		defer in.Close()
		code, err := ibis.GenerateProjections(in)
		if err != nil {
			return "", fmt.Errorf("generating Ibis projections from %s: %w", spec, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main", "ibis_projections.go"), code, 0o644); err != nil {
			return "", err
		}
	}
	// Resolve the pure dependency graph now so an ordinary go build can use
	// the generated module without rewriting go.mod.
	list := exec.Command("go", "list", "-mod=mod", "-deps", "-tags", "oruby_pure", "./main")
	list.Dir = dir
	list.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
	var stderr strings.Builder
	list.Stderr = &stderr
	if err := list.Run(); err != nil {
		return "", fmt.Errorf("resolving Ibis Go dependencies: %w\n%s", err, stderr.String())
	}
	complete = true
	return dir, nil
}
