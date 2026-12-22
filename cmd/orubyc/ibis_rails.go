package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/oruby/oruby/ibis/codegen"
	"github.com/oruby/oruby/ibis/snapshot"
)

// generateIbisRails boots the original bytecode bundle with the same Go gems
// selected for the final application, then specializes the resulting Rails app.
func generateIbisRails(projectDir, orbPath, dir string, cfg *OrubyConfig) error {
	captureDir, err := os.MkdirTemp(dir, "ibis_capture_")
	if err != nil {
		return err
	}
	defer os.RemoveAll(captureDir)

	imports, err := os.ReadFile(filepath.Join(dir, "main", "zz_oruby_build.go"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(captureDir, "gems.go"), imports, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(captureDir, "main.go"), []byte(ibisRailsCaptureProgram), 0o644); err != nil {
		return err
	}
	compiler := os.Getenv("ORUBY_EVAL_COMPILER")
	if compiler == "" {
		compiler, err = os.Executable()
		if err != nil {
			return err
		}
	}
	snapshotPath := filepath.Join(dir, "rails-snapshot.json")
	cmd := exec.Command("go", "run", "-mod=mod", "-tags", pureBuildTags, "./"+filepath.Base(captureDir), orbPath, projectDir, snapshotPath)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, "ORUBY_EVAL_COMPILER="+compiler)
	fmt.Fprintln(os.Stderr, "Ibis Rails: capturing initialized application from bytecode")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("capturing Rails semantic snapshot: %w\n%s", err, out)
	}
	snap, err := snapshot.ReadFile(snapshotPath)
	if err != nil {
		return fmt.Errorf("reading captured Rails snapshot: %w", err)
	}
	if cfg == nil {
		cfg, _ = LoadOrubyConfig(filepath.Join(projectDir, "oruby.yml"))
	}
	if cfg != nil {
		snap.MiddlewareIgnore = append(snap.MiddlewareIgnore, cfg.Compiler.IbisMiddlewareIgnore...)
		snap.FallbackPrefixes = append(snap.FallbackPrefixes, cfg.Compiler.IbisFallbackPrefixes...)
		snap.CacheRoutes = append(snap.CacheRoutes, cfg.Compiler.IbisCacheRoutes...)
	}
	report, err := codegen.GenerateWithReport(snap, filepath.Join(dir, "main"), "main")
	if err != nil {
		return fmt.Errorf("generating Rails specialization: %w", err)
	}
	fmt.Fprintf(os.Stderr, "Ibis Rails: captured %d models (%d skipped), %d routes, %d controllers, %d views\n", len(snap.Models), len(snap.SkippedModels), len(snap.Routes), len(snap.Controllers), len(snap.Views))
	fmt.Fprintf(os.Stderr, "Ibis Rails: lowered %d of %d route variants; diagnostics in %s\n", report.Native, len(report.Routes), filepath.Join(dir, "main", "ibis-compilation.json"))
	if err := copyCustomIbisDir(projectDir, filepath.Join(dir, "main"), cfg); err != nil {
		return err
	}
	return nil
}

func copyCustomIbisDir(projectDir, mainDir string, cfg *OrubyConfig) error {
	customDir := ""
	if cfg != nil && cfg.Compiler.IbisCustomDir != "" {
		customDir = cfg.Compiler.IbisCustomDir
		if !filepath.IsAbs(customDir) {
			customDir = filepath.Join(projectDir, customDir)
		}
	} else {
		cand := filepath.Join(projectDir, "ibis")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			customDir = cand
		}
	}
	if customDir == "" {
		return nil
	}
	entries, err := os.ReadDir(customDir)
	if err != nil {
		return fmt.Errorf("reading custom ibis dir %s: %w", customDir, err)
	}
	copied := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(customDir, entry.Name()))
		if err != nil {
			return fmt.Errorf("reading custom ibis file %s: %w", entry.Name(), err)
		}
		dst := filepath.Join(mainDir, "ibis_custom_"+entry.Name())
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return fmt.Errorf("writing custom ibis file %s: %w", dst, err)
		}
		copied++
	}
	if copied > 0 {
		fmt.Fprintf(os.Stderr, "Ibis Rails: included %d custom Go file(s) from %s\n", copied, customDir)
	}
	return nil
}

// This build-only program mounts the full ORB with its original bytecode,
// rather than starting the final server's entrypoint or capturing live requests.
const ibisRailsCaptureProgram = `package main

import (
    "encoding/json"
    "fmt"
    "os"

    "github.com/oruby/oruby/ibis/codegen"
    "github.com/oruby/oruby/ibis/snapshot"
    "github.com/oruby/oruby/pure"
)

func capture() error {
    bundle, err := os.ReadFile(os.Args[1])
    if err != nil { return err }
    if err := os.Chdir(os.Args[2]); err != nil { return err }
    mrb := pure.MrbOpen()
    defer mrb.Close()
    compiler := pure.NewSubprocessEvalCompiler(os.Getenv("ORUBY_EVAL_COMPILER"))
    defer compiler.Close()
    mrb.SetEvalCompiler(compiler)
    if _, err := mrb.MountOrbBytes("ibis-capture", bundle); err != nil { return err }
    mrb.DefineGlobalConst("ARGV", mrb.Value([]string{}))
    if _, err := mrb.Require("/@orb/0/config/environment.rb"); err != nil {
        mrb.ReportException("Rails boot", err)
        return fmt.Errorf("initializing Rails: %w", err)
    }
    mrb.DefineGlobalConst("ARGV", mrb.Value([]string{os.Args[3]}))
    if _, err := mrb.EvalString(snapshot.ExtractScript, "ibis/snapshot/extract_rails.rb", 1, mrb.TopSelf(), nil); err != nil {
        mrb.ReportException("Rails snapshot", err)
        return fmt.Errorf("extracting Rails semantics: %w", err)
    }
    snap, err := snapshot.ReadFile(os.Args[3])
    if err != nil { return err }
    queries, helpers, translations := codegen.BuildSpecs(snap)
    snap.QueryCaptureAttempted = true
    snap.HelperCaptureAttempted = true
    // Both compilers use the same initialized Rails application.
    captureJSON := func(name, script string, specs any) ([]byte,error) {
        input, output := os.Args[3]+"."+name+"-specs", os.Args[3]+"."+name+"-capture"
        defer os.Remove(input)
        defer os.Remove(output)
        data,err := json.Marshal(specs)
        if err != nil { return nil,err }
        if err := os.WriteFile(input,data,0o600); err != nil { return nil,err }
        mrb.DefineGlobalConst("ARGV",mrb.Value([]string{input,output}))
        if _,err := mrb.EvalString(script,"ibis/snapshot/"+name+"_capture.rb",1,mrb.TopSelf(),nil);err != nil { return nil,err }
        return os.ReadFile(output)
    }
    if len(queries)!=0 {
        data,err:=captureJSON("query",snapshot.CompileQueryScript,queries)
        if err!=nil { snap.QueryCaptureError=err.Error() } else if err:=json.Unmarshal(data,&snap.Queries); err!=nil { return err }
    }
    if len(helpers)!=0 {
        data,err:=captureJSON("helper",snapshot.CompileHelperScript,helpers)
        if err!=nil { snap.HelperCaptureError=err.Error() } else if err:=json.Unmarshal(data,&snap.Helpers);err!=nil { return err }
    }

    if len(translations)!=0 {
        data,err:=captureJSON("translation",snapshot.CompileTranslationScript,translations)
        if err!=nil { snap.TranslationCaptureError=err.Error() } else if err:=json.Unmarshal(data,&snap.ResolvedTranslations); err!=nil { return err }
    }

    return snapshot.WriteFile(os.Args[3],snap)
}

func main() {
    if err := capture(); err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }
}
`
