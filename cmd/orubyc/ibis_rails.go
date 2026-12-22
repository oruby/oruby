package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/oruby/oruby/ibis/census"
	"github.com/oruby/oruby/ibis/codegen"
	"github.com/oruby/oruby/ibis/snapshot"
)

// writeIbisCapture writes the capture program into a new directory under
// dir, with the gem imports of the generated application.
func writeIbisCapture(dir string) (string, error) {
	captureDir, err := os.MkdirTemp(dir, "ibis_capture_")
	if err != nil {
		return "", err
	}
	imports, err := os.ReadFile(filepath.Join(dir, "main", "zz_oruby_build.go"))
	if err == nil {
		err = os.WriteFile(filepath.Join(captureDir, "gems.go"), imports, 0o644)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(captureDir, "main.go"), []byte(ibisRailsCaptureProgram), 0o644)
	}
	if err != nil {
		os.RemoveAll(captureDir)
		return "", err
	}
	return captureDir, nil
}

// runIbisCapture runs the capture program; env is added to its environment.
func runIbisCapture(captureDir, dir, orbPath, projectDir, snapshotPath string, env ...string) ([]byte, error) {
	compiler := os.Getenv("ORUBY_EVAL_COMPILER")
	if compiler == "" {
		var err error
		if compiler, err = os.Executable(); err != nil {
			return nil, err
		}
	}
	cmd := exec.Command("go", "run", "-mod=mod", "-tags", pureBuildTags, "./"+filepath.Base(captureDir), orbPath, projectDir, snapshotPath)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, "ORUBY_EVAL_COMPILER="+compiler), env...)
	return cmd.CombinedOutput()
}

// recordIbisBootEvals boots the application from the generated tree in dir
// and writes the string evals of its boot to path (JSON lines); it returns
// how many it recorded. They are static after boot, so the build compiles
// them (--ibis-evals) and the running app does not evaluate them.
func recordIbisBootEvals(projectDir, orbPath, dir, path string, templates, attributeMethods bool) (int, error) {
	captureDir, err := writeIbisCapture(dir)
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(captureDir)
	fmt.Fprintln(os.Stderr, "Ibis Rails: recording the string evals of the boot")
	env := []string{"IBIS_CAPTURE_EVALS=" + path, "IBIS_CAPTURE_EVALS_ONLY=1"}
	if templates {
		env = append(env, "IBIS_CAPTURE_TEMPLATES=1")
	}
	if attributeMethods {
		env = append(env, "IBIS_CAPTURE_ATTRIBUTE_METHODS=1")
	}
	out, err := runIbisCapture(captureDir, dir, orbPath, projectDir, "", env...)
	if err != nil {
		return 0, fmt.Errorf("recording boot evals: %w\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strings.Count(string(data), "\n"), nil
}

// generateIbisRails boots the original bytecode bundle with the same Go gems
// selected for the final application, then specializes the resulting Rails app.
func generateIbisRails(projectDir, orbPath, dir string, cfg *OrubyConfig) error {
	captureDir, err := writeIbisCapture(dir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(captureDir)
	snapshotPath := filepath.Join(dir, "rails-snapshot.json")
	fmt.Fprintln(os.Stderr, "Ibis Rails: capturing initialized application from bytecode")
	out, err := runIbisCapture(captureDir, dir, orbPath, projectDir, snapshotPath)
	if err != nil {
		return fmt.Errorf("capturing Rails semantic snapshot: %w\n%s", err, out)
	}
	if _, err := os.Stat(snapshotPath + ".census"); err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		if len(lines) > 30 {
			lines = lines[len(lines)-30:]
		}
		fmt.Fprintf(os.Stderr, "Ibis census: no input written; capture output:\n%s\n", strings.Join(lines, "\n"))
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
	writeIbisCensus(snapshotPath+".census", dir)
	if err := copyCustomIbisDir(projectDir, filepath.Join(dir, "main"), cfg); err != nil {
		return err
	}
	return nil
}

// writeIbisCensus analyzes the census input the capture wrote and leaves
// ibis-census.json and ibis-census.txt in the project directory. A missing or
// broken census is reported, never fatal.
func writeIbisCensus(inputPath, dir string) {
	in, err := census.ReadInput(inputPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ibis census: skipped (%v)\n", err)
		return
	}
	rep := census.Run(in)
	var text strings.Builder
	rep.WriteText(&text)
	if err := os.WriteFile(filepath.Join(dir, "ibis-census.txt"), []byte(text.String()), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "Ibis census: %v\n", err)
	}
	if err := rep.WriteJSON(filepath.Join(dir, "ibis-census.json")); err != nil {
		fmt.Fprintf(os.Stderr, "Ibis census: %v\n", err)
	}
	if err := os.Rename(inputPath, filepath.Join(dir, "ibis-census-input.json")); err != nil {
		fmt.Fprintf(os.Stderr, "Ibis census: %v\n", err)
	}
	fmt.Fprintf(os.Stderr, "Ibis census: %d call sites in %d methods and %d templates; report in %s\n",
		rep.Inputs.Sites, rep.Inputs.Methods, rep.Inputs.Templates, filepath.Join(dir, "ibis-census.txt"))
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
    stopEvals, err := recordBootEvals(os.Getenv("IBIS_CAPTURE_EVALS"))
    if err != nil { return err }
    if _, err := mrb.Require("/@orb/0/config/environment.rb"); err != nil {
        mrb.ReportException("Rails boot", err)
        return fmt.Errorf("initializing Rails: %w", err)
    }
    if os.Getenv("IBIS_CAPTURE_EVALS_ONLY") != "" {
        if os.Getenv("IBIS_CAPTURE_TEMPLATES") != "" {
            if _, err := mrb.EvalString(snapshot.TemplateLocalsScript, "ibis/snapshot/template_locals.rb", 1, mrb.TopSelf(), nil); err != nil {
                mrb.ReportException("Ibis template locals", err)
            }
            if _, err := mrb.EvalString(compileTemplatesScript, "ibis/snapshot/boot_templates.rb", 1, mrb.TopSelf(), nil); err != nil {
                mrb.ReportException("Ibis templates", err)
            }
        }
        // the attribute methods Rails generates on a model's first use
        if os.Getenv("IBIS_CAPTURE_ATTRIBUTE_METHODS") != "" {
            if _, err := mrb.EvalString(defineAttributeMethodsScript, "ibis/snapshot/boot_evals.rb", 1, mrb.TopSelf(), nil); err != nil {
                mrb.ReportException("Ibis attribute methods", err)
            }
        }
        return stopEvals()
    }
    if err := stopEvals(); err != nil { return err }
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

    // The static census reads the same booted application; it never fails
    // the build (ibis/census).
    mrb.DefineGlobalConst("ARGV", mrb.Value([]string{os.Args[3] + ".census"}))
    if _, err := mrb.EvalString(snapshot.CensusScript, "ibis/snapshot/census.rb", 1, mrb.TopSelf(), nil); err != nil {
        mrb.ReportException("Ibis census", err)
    }

    return snapshot.WriteFile(os.Args[3],snap)
}

const compileTemplatesScript = ` + "`" + `
# Templates, compiled as Action View does on first render: each with no
# locals, a partial also with each set of locals the app's render calls pass
# it (template_locals.rb).
if defined?(ActionView::LookupContext) && defined?(ApplicationController)
  paths = ApplicationController.view_paths
  scratch = Module.new
  found_sets = begin
    defined?(IbisLocalsExtractor) ? IbisLocalsExtractor.extract(Dir.pwd) : {}
  rescue StandardError, ScriptError => e
    warn "Ibis template locals: #{e.class}: #{e.message}"
    {}
  end
  paths.each do |resolver|
    base = resolver.respond_to?(:path) ? resolver.path.to_s : nil
    next unless base
    Dir.glob(File.join(base, "**", "*.erb")).sort.each do |file|
      rel = file[(base.chomp("/").size + 1)..]
      dir, leaf = File.split(rel)
      stem = leaf.split(".").first
      partial = stem.start_with?("_")
      name = partial ? stem[1..] : stem
      prefix = dir == "." ? "" : dir
      sets = [[]]
      sets |= found_sets.fetch(prefix.empty? ? name : "#{prefix}/#{name}", []) if partial
      sets.each do |keys|
        begin
          tmpl = ActionView::LookupContext.new(paths).find_all(name, [prefix], partial, keys, {}).find { |t| t.identifier.to_s == file }
          tmpl&.send(:compile, scratch)
        rescue StandardError, ScriptError
        end
      end
    end
  end
end
` + "`" + `

const defineAttributeMethodsScript = ` + "`" + `
if defined?(ActiveRecord::Base)
  ActiveRecord::Base.descendants.sort_by { |m| m.name.to_s }.each do |m|
    next if m.abstract_class?
    begin
      m.define_attribute_methods
    rescue StandardError
    end
  end
end
` + "`" + `

// recordBootEvals writes the string evals Rails makes while it boots
// (delegate, class_attribute, association builders: static after boot) to
// path as JSON lines, for orubyc --ibis-evals. Templates are recorded with
// "erb": true, by their source with the method name normalized.
func recordBootEvals(path string) (func() error, error) {
    if path == "" { return func() error { return nil }, nil }
    out, err := os.Create(path)
    if err != nil { return nil, err }
    enc := json.NewEncoder(out)
    seen := map[string]bool{}
    var encErr error
    record := func(src, file string, line int, scope string) {
        canonical, _, erb := pure.AotNormalizeERB(src, file)
        if erb {
            scope = ""
        } else {
            // the file and line the runtime looks the eval up with
            if file == "" { file = "(eval)" }
            if line < 1 { line = 1 }
            canonical = src
        }
        k := file + "\x00" + fmt.Sprint(line) + "\x00" + scope + "\x00" + canonical
        if seen[k] || encErr != nil { return }
        seen[k] = true
        encErr = enc.Encode(struct {
            Src   string ` + "`json:\"src\"`" + `
            File  string ` + "`json:\"file\"`" + `
            Line  int    ` + "`json:\"line\"`" + `
            Scope string ` + "`json:\"scope,omitempty\"`" + `
            ERB   bool   ` + "`json:\"erb,omitempty\"`" + `
        }{src, file, line, scope, erb})
    }
    pure.EvalRecorder = func(src, file string, line int) { record(src, file, line, "") }
    // class_eval strings from frames with locals, that do not use them
    pure.EvalRecorderLocals = record
    return func() error {
        pure.EvalRecorder, pure.EvalRecorderLocals = nil, nil
        fmt.Fprintf(os.Stderr, "Ibis Rails: recorded %d boot evals in %s\n", len(seen), path)
        if encErr != nil { out.Close(); return encErr }
        return out.Close()
    }, nil
}

func main() {
    if err := capture(); err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }
}
`
