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
	if cfg.Compiler.IbisRails && (cfg.Compiler.IbisBootEvals == nil || *cfg.Compiler.IbisBootEvals) {
		// compile the methods Rails generates from strings while it boots
		// (delegate, class_attribute, association builders): boot once,
		// record them, and generate again with them
		evals, err := ibisBootEvals(projectDir, orbPath, dir, cfg)
		if err != nil {
			return "", err
		}
		if evals != "" {
			ibisCfg := *cfg
			ibisCfg.Compiler.IbisEvals = evals
			if err := buildNativeProject(mrb, prog, projectDir, &ibisCfg, pol, orbPath, dir, verbose); err != nil {
				return "", err
			}
			// the capture defined every model's attribute methods in name
			// order; the app does the same at boot so that their class_eval
			// strings are the recorded ones
			hook := filepath.Join(dir, "main", "ibis_attribute_methods_gen.go")
			if cfg.Compiler.IbisAttributeMethods {
				if err := os.WriteFile(hook, []byte(ibisAttributeMethodsHook), 0o644); err != nil {
					return "", err
				}
			} else if err := os.Remove(hook); err != nil && !os.IsNotExist(err) {
				return "", err
			}
		}
	}
	if cfg.Compiler.IbisRails {
		if err := generateIbisRails(projectDir, orbPath, dir, cfg); err != nil {
			return "", err
		}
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
	ibisDir := cfg.Compiler.IbisDir
	if ibisDir == "" {
		ibisDir = "ibis"
	}
	if !filepath.IsAbs(ibisDir) {
		ibisDir = filepath.Join(projectDir, ibisDir)
	}
	if info, err := os.Stat(ibisDir); err == nil && info.IsDir() {
		entries, err := os.ReadDir(ibisDir)
		if err != nil {
			return "", fmt.Errorf("reading Ibis hooks directory %s: %w", ibisDir, err)
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), "_test.go") {
				continue
			}
			dst := filepath.Join(dir, "main", ent.Name())
			if _, err := os.Stat(dst); err == nil {
				return "", fmt.Errorf("Ibis hook %s collides with generated file", ent.Name())
			}
			data, err := os.ReadFile(filepath.Join(ibisDir, ent.Name()))
			if err != nil {
				return "", err
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return "", err
			}
		}
	}
	if path := cfg.Compiler.IbisSnapshot; path != "" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(projectDir, path)
		}
		selectors := append([]string(nil), cfg.Compiler.IbisSnapshotMethods...)
		if prof := cfg.Compiler.IbisSnapshotProfile; prof != "" {
			if !filepath.IsAbs(prof) {
				prof = filepath.Join(projectDir, prof)
			}
			profSelectors, err := parseCallProfileSelectors(prof, cfg.Compiler.IbisSnapshotTop)
			if err != nil {
				return "", fmt.Errorf("reading Ibis snapshot profile %s: %w", prof, err)
			}
			selectors = append(selectors, profSelectors...)
		}
		tfPath := cfg.Compiler.IbisTypeFeedback
		if tfPath != "" && !filepath.IsAbs(tfPath) {
			tfPath = filepath.Join(projectDir, tfPath)
		}
		if err := generateIbisSnapshot(mrb, path, tfPath, filepath.Join(dir, "main"), selectors); err != nil {
			return "", fmt.Errorf("generating Ibis methods from %s: %w", path, err)
		}
	}
	// Resolve the pure dependency graph now so an ordinary go build can use
	// the generated module without rewriting go.mod.
	list := exec.Command("go", "list", "-mod=mod", "-deps", "-tags", pureBuildTags, "./main")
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

// ibisBootEvals records the boot evals into dir and returns the evals file
// to compile (with the configured ibis_evals, if any), "" when there are none.
func ibisBootEvals(projectDir, orbPath, dir string, cfg *OrubyConfig) (string, error) {
	path := filepath.Join(dir, "ibis-boot-evals.jsonl")
	n, err := recordIbisBootEvals(projectDir, orbPath, dir, path, cfg.Compiler.IbisTemplates, cfg.Compiler.IbisAttributeMethods)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(os.Stderr, "Ibis Rails: compiling %d string evals of the boot\n", n)
	if conf := cfg.Compiler.IbisEvals; conf != "" {
		if !filepath.IsAbs(conf) {
			conf = filepath.Join(projectDir, conf)
		}
		extra, err := os.ReadFile(conf)
		if err != nil {
			return "", err
		}
		boot, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if len(extra) > 0 && extra[len(extra)-1] != '\n' {
			extra = append(extra, '\n')
		}
		if err := os.WriteFile(path, append(extra, boot...), 0o644); err != nil {
			return "", err
		}
	} else if n == 0 {
		return "", nil
	}
	return path, nil
}

const ibisAttributeMethodsHook = `// Code generated by orubyc (Ibis boot evals). DO NOT EDIT.

package main

import "github.com/oruby/oruby/pure"

func init() {
	pure.RegisterIbisBootHook("define attribute methods", pure.IbisDefineAttributeMethods)
}
`
