package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/oruby/oruby/ibis/codegen"
	"github.com/oruby/oruby/ibis/snapshot"
)

// generateIbisRails boots the original bytecode bundle with the same Go gems
// selected for the final application, then specializes the resulting Rails app.
func generateIbisRails(projectDir, orbPath, dir string) error {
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
	cmd := exec.Command("go", "run", "-mod=mod", "-tags", "oruby_pure", "./"+filepath.Base(captureDir), orbPath, projectDir, snapshotPath)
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
	report, err := codegen.GenerateWithReport(snap, filepath.Join(dir, "main"), "main")
	if err != nil {
		return fmt.Errorf("generating Rails specialization: %w", err)
	}
	fmt.Fprintf(os.Stderr, "Ibis Rails: captured %d models (%d skipped), %d routes, %d controllers, %d views\n", len(snap.Models), len(snap.SkippedModels), len(snap.Routes), len(snap.Controllers), len(snap.Views))
	fmt.Fprintf(os.Stderr, "Ibis Rails: lowered %d of %d route variants; diagnostics in %s\n", report.Native, len(report.Routes), filepath.Join(dir, "main", "ibis-compilation.json"))
	return nil
}

// This build-only program mounts the full ORB with its original bytecode,
// rather than starting the final server's entrypoint or capturing live requests.
const ibisRailsCaptureProgram = `package main

import (
    "fmt"
    "os"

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
    return nil
}

func main() {
    if err := capture(); err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }
}
`
