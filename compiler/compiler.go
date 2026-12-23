package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/pure"
)

// IsRiteBinary reports whether data starts with a valid mruby RiteVM binary (.mrb) header.
func IsRiteBinary(data []byte) bool {
	return oruby.IsRiteBinary(data)
}

// Options configures the oruby-compiler transpilation process.
type Options struct {
	PackageName      string       // Output Go package name (default: "main")
	Standalone       bool         // Generate a standalone executable with main()
	EmbedDirs        []string     // Optional directory paths to embed using //go:embed (empty = files on disk)
	Debug            bool         // Emit line-stepping debug hooks for IDE / debugger integration
	GoExts           []GoExtSpec  // Opt-in Go extensions from github.com/oruby/oruby/goext to link (and optimize via intrinsics)
	RBSPaths         []string     // Optional .rbs files or directories (e.g. "sig") for type-guided AOT specialization
	RBS              *RBSEnv      // Optional pre-loaded RBSEnv (merged with RBSPaths and inline #: comments)
	CheckRBS         bool         // Fail compilation if RBS arity/return type mismatches are found
	Progress         ProgressFunc // Optional progress reporting for the resolve/analyze/emit/write stages
	GroupSize        int          // CompilePackageDir: modules per Go package (0 = one package, <0 = auto)
	ModulePath       string       // Go module path of the output package (default "app")
	SourceNames      bool         // Name generated Go files after their Ruby source
	OrbGemFiles      []string     // Gem entries selected for AOT in project-only mode
	OrbProjectOnly   bool         // Leave entries under gems/ in bundled Ruby bytecode
	OrbVMFiles       []string     // Additional ORB paths to load through the Ruby VM
	BoundedOrbAOT    bool         // Keep oversized ORB entries in the VM and shard large Go packages
	PureSourceFrames bool         // Record source frames for caller_locations in pure AOT bundles
	LazySourceFrames bool         // With PureSourceFrames: recover the frames from the Go stack when read, recording nothing per call
	MethodFrames     bool         // With LazySourceFrames: frames name the method and its first line only (no line tables)
	DebugFrames      bool         // Debug/test build: no optimization that hides a Ruby frame (block inlining)
	NoOrbSource      bool         // Omit .orb-source/ Ruby source entries from embedded aot_bundle.orb
	OrbSourceKeep    []string     // Substrings of .orb-source/ paths to retain even when NoOrbSource is true
	Evals            []EvalSource // recorded string evals compiled into the bundle (pure)
	NoFormat         bool         // Skip go/format on generated code (faster for throwaway -build)
	Runtime          string       // "" or RuntimeCgo: the cgo root package; RuntimePure: github.com/oruby/oruby/pure
	Mrbc             string       // RuntimePure: the mrbc that compiles Ruby source (found when empty, see mrbcPath)
}

// Compiler coordinates parsing Ruby code or mruby bytecode and producing Go code.
type Compiler struct {
	opts           Options
	Skipped        []error         // extra bundle files skipped by the last CompileBundleWith
	RBSDiagnostics []RBSDiagnostic // RBS arity/return mismatches from the last compilation
	TypedMethods   []string        // methods specialized to unboxed pure-Go functions in the last compilation
	Features       []string        // names the program requires (sorted), for the gem selection (gems.go)
	DynamicRequire bool            // it requires by a name only run time knows, or came without source
}

func (c *Compiler) buildRBSEnv(mrb *oruby.MrbState, inline ...*RBSEnv) (*RBSEnv, error) {
	env := NewRBSEnv()
	if len(c.opts.RBSPaths) > 0 {
		loaded, err := LoadRBSPaths(mrb, c.opts.RBSPaths)
		if err != nil {
			return nil, err
		}
		env.Merge(loaded)
	}
	env.Merge(c.opts.RBS)
	for _, in := range inline {
		env.Merge(in)
	}
	if len(env.Methods) == 0 && len(env.Ivars) == 0 {
		return nil, nil
	}
	return env, nil
}

// New creates a new Compiler with the given options.
func New(opts Options) *Compiler {
	if opts.PackageName == "" {
		opts.PackageName = "main"
	}
	return &Compiler{opts: opts}
}

// CompileIrep takes an existing MrbIrep and emits the transpiled Go code.
func (c *Compiler) CompileIrep(mrb *oruby.MrbState, irep oruby.MrbIrep) (string, error) {
	return c.compileIrepWithRBS(mrb, irep, nil)
}

func (c *Compiler) compileIrepWithRBS(mrb *oruby.MrbState, irep oruby.MrbIrep, inline *RBSEnv) (string, error) {
	rbsEnv, err := c.buildRBSEnv(mrb, inline)
	if err != nil {
		return "", err
	}

	codegen := NewCodeGen(CodeGenOptions{
		PackageName:      c.opts.PackageName,
		Runtime:          c.opts.Runtime,
		Standalone:       c.opts.Standalone,
		EmbedDirs:        c.opts.EmbedDirs,
		Debug:            c.opts.Debug,
		GoExts:           c.opts.GoExts,
		RBS:              rbsEnv,
		CheckRBS:         c.opts.CheckRBS,
		Progress:         c.opts.Progress,
		GroupSize:        c.opts.GroupSize,
		ModulePath:       c.opts.ModulePath,
		NoFormat:         c.opts.NoFormat,
		PureSourceFrames: c.opts.PureSourceFrames,
		LazySourceFrames: c.opts.LazySourceFrames,
		MethodFrames:     c.opts.MethodFrames,
		DebugFrames:      c.opts.DebugFrames,
		noOrbSource:      c.opts.NoOrbSource,
		orbSourceKeep:    c.opts.OrbSourceKeep,
	})

	out, err := codegen.GenerateIrep(mrb, irep)
	c.RBSDiagnostics = codegen.Diagnostics()
	c.TypedMethods = codegen.TypedMethods()
	return out, err
}

// CompileBytecode decodes precompiled mruby RiteVM bytecode (.mrb) and emits transpiled Go code.
func (c *Compiler) CompileBytecode(mrb *oruby.MrbState, bytecode []byte) (string, error) {
	irep, err := mrb.ReadIrep(bytecode)
	if err != nil {
		return "", fmt.Errorf("reading mruby bytecode: %w", err)
	}
	return c.CompileIrep(mrb, irep)
}

// CompileFile compiles either a precompiled .mrb bytecode file or a .rb Ruby source file into Go code.
func (c *Compiler) CompileFile(mrb *oruby.MrbState, filePath string) (string, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", filePath, err)
	}
	if IsRiteBinary(data) {
		return c.CompileBytecode(mrb, data)
	}
	if c.pureRuntime() {
		return c.compilePureSource(mrb, filePath, string(data))
	}
	cxt := mrb.MrbCcontextNew()
	defer cxt.Free()
	cxt.SetNoExec(true)
	cxt.Filename(filePath)

	parser, err := mrb.ParseString(string(data), cxt)
	if err != nil {
		return "", fmt.Errorf("parsing ruby source %s: %w", filePath, err)
	}
	defer parser.Free()

	proc, err := mrb.GenerateCode(parser)
	if err != nil {
		return "", fmt.Errorf("generating bytecode for %s: %w", filePath, err)
	}
	return c.compileIrepWithRBS(mrb, proc.IRep(), ExtractInlineRBS(string(data), filePath))
}

// CompileRuby parses and compiles Ruby source code into Go code.
func (c *Compiler) CompileRuby(mrb *oruby.MrbState, code string) (string, error) {
	if c.pureRuntime() {
		f, err := os.CreateTemp("", "oruby-src-*.rb")
		if err != nil {
			return "", err
		}
		defer os.Remove(f.Name())
		_, err = f.WriteString(code)
		f.Close()
		if err != nil {
			return "", err
		}
		return c.compilePureSource(mrb, f.Name(), code)
	}
	cxt := mrb.MrbCcontextNew()
	defer cxt.Free()
	cxt.SetNoExec(true)

	parser, err := mrb.ParseString(code, cxt)
	if err != nil {
		return "", fmt.Errorf("parsing ruby source: %w", err)
	}
	defer parser.Free()

	proc, err := mrb.GenerateCode(parser)
	if err != nil {
		return "", fmt.Errorf("generating bytecode: %w", err)
	}

	return c.compileIrepWithRBS(mrb, proc.IRep(), ExtractInlineRBS(code, "<ruby>"))
}

// addEvals compiles the recorded evals (Options.Evals) as extra modules;
// one that does not compile is skipped (it is evaluated at run time).
func (c *Compiler) addEvals(r *DependencyResolver, modules []*ModuleUnit, skipped []error) ([]*ModuleUnit, []error) {
	if !c.pureRuntime() {
		return modules, skipped
	}
	seen := map[uint64]bool{}
	seenERB := map[string]bool{}
	for _, ev := range c.opts.Evals {
		if ev.ERB {
			if canonical, _, ok := pure.AotNormalizeERB(ev.Src, ev.File); ok {
				key := pure.AotERBKey(canonical, ev.File, ev.Line)
				if seenERB[key] {
					continue
				}
				seenERB[key] = true
			}
		} else {
			k := EvalKeyScoped(ev.Src, ev.File, ev.Line, ev.Scope)
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		mod, err := r.resolveEval(ev, len(modules))
		if err != nil {
			skipped = append(skipped, err)
			continue
		}
		modules = append(modules, mod)
	}
	return modules, skipped
}

// CompileBundle resolves all required files starting from entryFile, precompiles them, and bundles them into Go source.
func (c *Compiler) CompileBundle(mrb *oruby.MrbState, entryFile string, loadPaths []string) (string, error) {
	return c.CompileBundleWith(mrb, entryFile, nil, loadPaths)
}

// CompileBundleWith compiles entryFile with its dependencies and additional
// files (e.g. spec files loaded dynamically with Kernel#load) into one bundle.
// Extra files which fail to parse are skipped; see Skipped.
func (c *Compiler) CompileBundleWith(mrb *oruby.MrbState, entryFile string, extra []string, loadPaths []string) (string, error) {
	resolver := NewDependencyResolver(mrb, loadPaths)
	resolver.pureRuntime, resolver.mrbc = c.pureRuntime(), c.opts.Mrbc
	resolver.Progress = c.opts.Progress
	resolver.orbProjectOnly, resolver.orbVMFiles = c.opts.OrbProjectOnly, c.opts.OrbVMFiles
	resolver.orbGemFiles = c.opts.OrbGemFiles
	modules, skipped, err := resolver.ResolveWith(entryFile, extra)
	if err == nil {
		modules, skipped = c.addEvals(resolver, modules, skipped)
	}
	c.Skipped = skipped
	c.Features, c.DynamicRequire = resolver.featureList(), resolver.Dynamic
	if err != nil {
		return "", fmt.Errorf("resolving dependencies for %s: %w", entryFile, err)
	}
	var inlines []*RBSEnv
	for _, m := range modules {
		if m.InlineRBS != nil {
			inlines = append(inlines, m.InlineRBS)
		}
	}
	rbsEnv, err := c.buildRBSEnv(mrb, inlines...)
	if err != nil {
		return "", err
	}

	codegen := NewCodeGen(CodeGenOptions{
		PackageName:      c.opts.PackageName,
		Runtime:          c.opts.Runtime,
		Standalone:       c.opts.Standalone,
		EmbedDirs:        c.opts.EmbedDirs,
		Debug:            c.opts.Debug,
		GoExts:           c.opts.GoExts,
		RBS:              rbsEnv,
		CheckRBS:         c.opts.CheckRBS,
		Progress:         c.opts.Progress,
		GroupSize:        c.opts.GroupSize,
		ModulePath:       c.opts.ModulePath,
		NoFormat:         c.opts.NoFormat,
		PureSourceFrames: c.opts.PureSourceFrames,
		LazySourceFrames: c.opts.LazySourceFrames,
		MethodFrames:     c.opts.MethodFrames,
		DebugFrames:      c.opts.DebugFrames,
		noOrbSource:      c.opts.NoOrbSource,
		orbSourceKeep:    c.opts.OrbSourceKeep,
	})

	out, err := codegen.GenerateBundle(modules)
	c.RBSDiagnostics = codegen.Diagnostics()
	c.TypedMethods = codegen.TypedMethods()
	return out, err
}

// CompilePackageDir resolves entryFile (whether .orb, .mrb, or .rb) and its
// dependencies, and writes a multi-file Go package (aot_runtime.go +
// aot_mod_NNN.go) into outDir. It returns the sorted list of written file paths.
func (c *Compiler) CompilePackageDir(mrb *oruby.MrbState, entryFile string, extra []string, loadPaths []string, outDir string) ([]string, error) {
	resolver := NewDependencyResolver(mrb, loadPaths)
	resolver.pureRuntime, resolver.mrbc = c.pureRuntime(), c.opts.Mrbc
	resolver.Progress = c.opts.Progress
	resolver.orbProjectOnly, resolver.orbVMFiles = c.opts.OrbProjectOnly, c.opts.OrbVMFiles
	resolver.orbGemFiles = c.opts.OrbGemFiles
	resolver.boundedOrbAOT = c.opts.BoundedOrbAOT
	modules, skipped, err := resolver.ResolveWith(entryFile, extra)
	if err == nil {
		modules, skipped = c.addEvals(resolver, modules, skipped)
	}
	c.Skipped = skipped
	c.Features, c.DynamicRequire = resolver.featureList(), resolver.Dynamic
	if err != nil {
		return nil, fmt.Errorf("resolving dependencies for %s: %w", entryFile, err)
	}
	var inlines []*RBSEnv
	for _, m := range modules {
		if m.InlineRBS != nil {
			inlines = append(inlines, m.InlineRBS)
		}
	}
	rbsEnv, err := c.buildRBSEnv(mrb, inlines...)
	if err != nil {
		return nil, err
	}

	var maxGroupBytes int
	if c.opts.BoundedOrbAOT {
		maxGroupBytes = orbAOTGroupBytes
	}
	codegen := NewCodeGen(CodeGenOptions{
		PackageName:      c.opts.PackageName,
		Runtime:          c.opts.Runtime,
		Standalone:       c.opts.Standalone,
		EmbedDirs:        c.opts.EmbedDirs,
		Debug:            c.opts.Debug,
		GoExts:           c.opts.GoExts,
		RBS:              rbsEnv,
		CheckRBS:         c.opts.CheckRBS,
		Progress:         c.opts.Progress,
		GroupSize:        c.opts.GroupSize,
		ModulePath:       c.opts.ModulePath,
		SourceNames:      c.opts.SourceNames,
		maxGroupBytes:    maxGroupBytes,
		PureSourceFrames: c.opts.PureSourceFrames,
		LazySourceFrames: c.opts.LazySourceFrames,
		MethodFrames:     c.opts.MethodFrames,
		DebugFrames:      c.opts.DebugFrames,
		noOrbSource:      c.opts.NoOrbSource,
		orbSourceKeep:    c.opts.OrbSourceKeep,
		NoFormat:         c.opts.NoFormat,
	})

	files, err := codegen.GeneratePackageFiles(modules)
	c.RBSDiagnostics = codegen.Diagnostics()
	c.TypedMethods = codegen.TypedMethods()
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, fmt.Errorf("creating output directory %s: %w", outDir, err)
	}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	written := make([]string, 0, len(names))
	for i, name := range names {
		c.opts.Progress.report("write", i+1, len(names), name)
		full := filepath.Join(outDir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return nil, fmt.Errorf("creating %s: %w", filepath.Dir(full), err)
		}
		content := []byte(files[name])
		// Skip rewriting unchanged module files to preserve timestamps for Go build cache
		if existing, rerr := os.ReadFile(full); rerr == nil && string(existing) == files[name] {
			written = append(written, full)
			continue
		}
		if err := os.WriteFile(full, content, 0644); err != nil {
			return nil, fmt.Errorf("writing %s: %w", full, err)
		}
		written = append(written, full)
	}
	return written, nil
}
