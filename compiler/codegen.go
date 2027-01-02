package compiler

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"go/format"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/pure"
)

// CodeGenOptions specifies options for Go code generation.
type CodeGenOptions struct {
	PackageName      string       // Name of the generated Go package (e.g. "main" or "compiled")
	Runtime          string       // RuntimeCgo (default) or RuntimePure: the package generated code runs on
	Standalone       bool         // Whether to include a main() entrypoint
	EmbedDirs        []string     // Optional directory paths/patterns to embed via //go:embed (empty = disk files)
	Debug            bool         // Emit line-stepping debug hooks for IDE / debugger integration
	GoExts           []GoExtSpec  // Opt-in Go extensions from goext/ to link and optimize
	RBS              *RBSEnv      // Optional RBS signatures for type-guided AOT specialization & checking
	CheckRBS         bool         // Fail codegen if any RBS arity/return type mismatch is detected
	Progress         ProgressFunc // Optional progress reporting for the analyze/emit stages
	GroupSize        int          // GeneratePackageFiles: modules per Go package (0 = one package, <0 = auto)
	ModulePath       string       // Go module path of the output (default "app"); group packages import as ModulePath/gNNN
	SourceNames      bool         // Name generated Go files after their Ruby source
	NoFormat         bool         // Skip go/format on generated code
	maxGroupBytes    int
	PureSourceFrames bool
	LazySourceFrames bool // see Options.LazySourceFrames
	MethodFrames     bool // see Options.MethodFrames
	DebugFrames      bool // see Options.DebugFrames
	noOrbSource      bool
	orbSourceKeep    []string
}

type unitKind int

const (
	kindTop    unitKind = iota // top level code of a file
	kindMethod                 // def body
	kindBlock                  // block (non-strict proc)
	kindLambda                 // lambda (strict proc)
	kindClass                  // class/module body
)

// unitInfo holds the results of the whole program analysis for an irep.
type unitInfo struct {
	kind      unitKind
	parent    *IRepUnit
	fn        string    // Go function name
	prefix    string    // module prefix
	file      string    // source file (absolute when known)
	childIdx  int       // index in parent.Children
	needEnv   bool      // creates closures: register file must be GC visible
	needCtx   bool      // method needs per-call context (super)
	retHome   bool      // target of non-local return from blocks
	home      *IRepUnit // blocks: enclosing method/lambda/class/top
	homeDepth int       // blocks: number of lexical levels up to home
	method    string    // method name (methods), or home method name
	className string    // enclosing Ruby class/module name ("" for top-level/Object)
	singleton bool      // true for `def self.foo` singleton methods
	erbEval   bool
	vmMethod  bool // true when this method runs as VM bytecode (AotDefineVMMethod)
	vmFile    bool // in a file the VM runs (AotRunVMMethods): its defs are not static
}

// CodeGen translates an IRepUnit AST into Go source code.
type CodeGen struct {
	opts           CodeGenOptions
	isBundle       bool
	info           map[*IRepUnit]*unitInfo
	units          []*IRepUnit // info's units in analysis order, parents before children
	defCount       map[string]int
	topDefs        map[string]*IRepUnit
	scopedDefCount map[rbsMethodKey]int
	scopedDefs     map[rbsMethodKey]*IRepUnit
	compiledArity  map[string]int
	// fixed-arity methods with an &blk parameter (pure runtime)
	fixedBlockParam map[string]bool
	// methods with closures that still have a fixed-arity entry (pure runtime)
	fixedClosure map[string]bool
	// methods with optional parameters bound by an argument count and
	// positional parameters: their required and optional counts (pure runtime)
	optArity map[string][2]int
	// names given to attr_reader or attr_accessor anywhere in the program
	attrNames      map[string]bool
	compact        bool // the unit being written is too big (emitPureUnit)
	typedPlans     map[string]*TypedPlan
	flatOf         map[*IRepUnit]*IRepUnit // method -> its block-inlined copy (inline.go), typed analysis only
	flatOrig       map[*IRepUnit]*IRepUnit // block-inlined copy -> the method
	inlineGuards   map[*IRepUnit][]string  // block-inlined copy -> core methods its iterators rely on
	trackedSlots   map[*IRepUnit]int
	rbsDiagnostics []RBSDiagnostic
	symMap         map[string]string
	symList        []string
	strMap         map[string]string
	strList        []string
	extEnabled     map[string]bool
	usedIntrinsics map[string]bool
	modIntrinsics  map[string]bool
	icCount        int
	fnPkg          map[string]string // root function name -> group package, in a grouped package build
	groups         []groupPackage
}

// NewCodeGen creates a new code generator.
func NewCodeGen(opts CodeGenOptions) *CodeGen {
	if opts.PackageName == "" {
		opts.PackageName = "main"
	}
	g := &CodeGen{opts: opts}
	g.reset()
	return g
}

// Runtimes generated code can run on.
const (
	// RuntimeCgo is the root package: mruby in C through cgo.
	RuntimeCgo = "cgo"
	// RuntimePure is github.com/oruby/oruby/pure, the Go port of mruby; the
	// output builds with CGO_ENABLED=0. Generated code is the same: pure
	// exports every name it uses, so it is imported under the name oruby.
	RuntimePure = "pure"
)

// pure reports whether the output targets the pure Go runtime.
func (g *CodeGen) pure() bool { return g.opts.Runtime == RuntimePure }

// runtimeImport is the import line of the runtime package.
// lazyFrames reports whether compiled frames are recovered from the Go
// stack (pure source frames, lazy).
func (g *CodeGen) lazyFrames() bool {
	return g.pure() && g.opts.PureSourceFrames && g.opts.LazySourceFrames
}

// finishFile is the last step for a generated Go file of compiled units,
// after formatting.
func (g *CodeGen) finishFile(src string) string {
	if g.lazyFrames() {
		return lazySourceTables(src)
	}
	return src
}

func (g *CodeGen) runtimeImport() string {
	if g.pure() {
		return "\toruby \"github.com/oruby/oruby/pure\"\n"
	}
	return "\t\"github.com/oruby/oruby\"\n"
}

// A pure standalone program may require the Go JSON gem at run time.
// Skip linking it for programs that do not load any features.
func (g *CodeGen) needsPureJSON(modules []*ModuleUnit) bool {
	if !g.opts.Standalone || !g.pure() {
		return false
	}
	for _, mod := range modules {
		if mod.VM || hasRequire(mod.Root) {
			return true
		}
	}
	return false
}

func hasRequire(unit *IRepUnit) bool {
	if unit == nil {
		return false
	}
	for _, sym := range unit.Syms {
		if sym == "require" {
			return true
		}
	}
	for _, child := range unit.Children {
		if hasRequire(child) {
			return true
		}
	}
	return false
}

// checkRuntime rejects what the pure runtime does not have yet: require of
// other files (bundles), the debugger hooks, Go extensions and embedding.
func (g *CodeGen) checkRuntime(isBundle bool) error {
	switch g.opts.Runtime {
	case "", RuntimeCgo:
		return nil
	case RuntimePure:
	default:
		return fmt.Errorf("unknown runtime %q (want %q or %q)", g.opts.Runtime, RuntimeCgo, RuntimePure)
	}
	switch {
	case g.opts.Debug:
		return fmt.Errorf("runtime pure: no debug hooks")
	case len(g.opts.EmbedDirs) > 0:
		return fmt.Errorf("runtime pure: no embedded directories")
	}
	return nil
}

func (g *CodeGen) reset() {
	g.info = make(map[*IRepUnit]*unitInfo)
	g.units = nil
	g.defCount = make(map[string]int)
	g.topDefs = make(map[string]*IRepUnit)
	g.scopedDefCount = make(map[rbsMethodKey]int)
	g.scopedDefs = make(map[rbsMethodKey]*IRepUnit)
	g.compiledArity = make(map[string]int)
	g.fixedBlockParam = make(map[string]bool)
	g.fixedClosure = make(map[string]bool)
	g.optArity = make(map[string][2]int)
	g.attrNames = make(map[string]bool)
	g.typedPlans = make(map[string]*TypedPlan)
	g.trackedSlots = make(map[*IRepUnit]int)
	g.rbsDiagnostics = nil
	g.symMap = make(map[string]string)
	g.symList = nil
	g.strMap = make(map[string]string)
	g.strList = nil
	g.icCount = 0
	g.fnPkg = make(map[string]string)
	g.groups = nil
	g.initIntrinsics()
}

// Diagnostics returns any RBS type/arity mismatches discovered during the last codegen.
func (g *CodeGen) Diagnostics() []RBSDiagnostic {
	out := make([]RBSDiagnostic, len(g.rbsDiagnostics))
	copy(out, g.rbsDiagnostics)
	return out
}

// TypedMethods returns the sorted names of methods compiled with pure-Go typed specialization.
func (g *CodeGen) TypedMethods() []string {
	out := make([]string, 0, len(g.typedPlans))
	for _, plan := range g.typedPlans {
		out = append(out, formatMethodDisplay(g.info[plan.Unit]))
	}
	sort.Strings(out)
	return out
}

func (g *CodeGen) internSym(name string) string {
	if v, ok := g.symMap[name]; ok {
		return v
	}
	v := fmt.Sprintf("sym_%d", len(g.symList))
	g.symMap[name] = v
	g.symList = append(g.symList, name)
	return v
}

func (g *CodeGen) internStr(val string) string {
	if v, ok := g.strMap[val]; ok {
		return v
	}
	v := fmt.Sprintf("str_%d", len(g.strList))
	g.strMap[val] = v
	g.strList = append(g.strList, val)
	return v
}

// GenerateIrep preserves the bytecode when a standalone file needs a
// lexical VM scope shared by several methods, as with refinements.
func (g *CodeGen) GenerateIrep(mrb *oruby.MrbState, irep oruby.MrbIrep) (string, error) {
	unit, err := NewDecoderForRuntime(mrb, g.opts.Runtime).Decode(irep)
	if err != nil {
		return "", fmt.Errorf("decoding irep: %w", err)
	}
	if _, whole, _ := subtreeNeedsVM(unit); !whole {
		return g.Generate(unit)
	}
	mod := &ModuleUnit{RelPath: "main.rb", FuncName: "IRep_0", Root: unit}
	resolver := &DependencyResolver{mrb: mrb}
	if err := resolver.markVM(mod, irep, nil); err != nil {
		return "", err
	}
	return g.GenerateBundle([]*ModuleUnit{mod})
}

// Generate produces formatted Go source code from the root IRepUnit.
func (g *CodeGen) Generate(root *IRepUnit) (string, error) {
	return g.GenerateBundle([]*ModuleUnit{{
		RelPath:  "main.rb",
		FuncName: "IRep_0",
		Root:     root,
	}})
}

// GenerateBundle produces formatted Go source code bundling multiple required modules.
func (g *CodeGen) GenerateBundle(modules []*ModuleUnit) (string, error) {
	if len(modules) == 0 {
		return "", fmt.Errorf("no modules provided to generate")
	}

	isBundle := len(modules) > 1 || modules[0].SourceOrb != nil
	if err := g.checkRuntime(isBundle); err != nil {
		return "", err
	}
	g.isBundle = isBundle
	g.reset()

	// Pre-intern operator symbols used by helpers
	for _, op := range []string{"+", "-", "*", "/", "%", "==", "!=", "<", "<=", ">", ">=", "[]", "[]=", "each"} {
		g.internSym(op)
	}

	// 1. Whole program analysis
	for i, mod := range modules {
		prefix := ""
		if isBundle {
			prefix = fmt.Sprintf("Mod_%d_", i)
		}
		file := mod.FilePath
		if file == "" {
			file = mod.RelPath
		}
		g.opts.Progress.report("analyze", i+1, len(modules), file)
		if mod.VM {
			if g.vmFileMethodsOK(mod) {
				// bytecode run by the VM, with its method bodies compiled
				g.analyze(mod.Root, nil, kindTop, 0, prefix, file, "")
				mod.vmMethods = g.vmFileMethods(mod.Root, nil, nil)
				g.markVMFile(mod.Root)
				continue
			}
			// bytecode run by the VM: no compiled functions, only the entry
			g.info[mod.Root] = &unitInfo{kind: kindTop, fn: fmt.Sprintf("%sIRep_%d", prefix, mod.Root.Index)}
			g.units = append(g.units, mod.Root)
			continue
		}
		g.analyze(mod.Root, nil, kindTop, 0, prefix, file, "")
		g.info[mod.Root].erbEval = mod.Eval != nil && mod.Eval.ERB
	}
	g.analyzeDefs(compiledModules(modules))
	g.analyzeTypedUnits()
	if g.opts.CheckRBS && len(g.rbsDiagnostics) > 0 {
		var msgs []string
		for _, d := range g.rbsDiagnostics {
			msgs = append(msgs, d.String())
		}
		return "", fmt.Errorf("RBS type check failed:\n  %s", strings.Join(msgs, "\n  "))
	}

	// 2. Emit units (collects symbols and strings)
	var unitsBuf bytes.Buffer
	for i, mod := range modules {
		g.opts.Progress.report("emit", i+1, len(modules), mod.RelPath)
		if mod.VM {
			if err := g.emitVMFileMethods(&unitsBuf, mod); err != nil {
				return "", err
			}
			g.emitVMStub(&unitsBuf, mod)
			continue
		}
		var allUnits []*IRepUnit
		g.collectCompiledUnits(mod.Root, &allUnits)
		for _, unit := range allUnits {
			if err := g.emitUnit(&unitsBuf, unit); err != nil {
				return "", err
			}
		}
	}

	var buf bytes.Buffer

	// 3. Package header and imports
	buf.WriteString(fmt.Sprintf("// Code generated by oruby-compiler. DO NOT EDIT.\n\npackage %s\n\n", g.opts.PackageName))
	buf.WriteString("import (\n")
	if len(g.opts.EmbedDirs) > 0 {
		buf.WriteString("\t\"embed\"\n")
	}
	if g.opts.Standalone {
		buf.WriteString("\t\"os\"\n")
		if g.pure() {
			buf.WriteString("\t\"strconv\"\n")
		}
	}
	if isBundle {
		buf.WriteString("\t\"path/filepath\"\n")
		buf.WriteString("\t\"strings\"\n")
	}
	buf.WriteString("\t\"math\"\n")
	buf.WriteString("\t\"unsafe\"\n")
	buf.WriteString(g.runtimeImport())
	aliasedPaths := make(map[string]bool)
	for _, pkg := range sortedIntrinsicPkgs(g.usedIntrinsics) {
		fmt.Fprintf(&buf, "\t%s %q\n", pkg.alias, pkg.importPath)
		aliasedPaths[pkg.importPath] = true
	}
	if g.needsPureJSON(modules) {
		buf.WriteString("\t_ \"github.com/oruby/oruby/gem/json\"\n")
	}
	if g.opts.Standalone && !g.pure() {
		buf.WriteString("\t_ \"github.com/oruby/oruby/gem/stdlib\"\n")
		buf.WriteString("\torubysignal \"github.com/oruby/oruby/gem/signal\"\n")
		for _, ext := range g.opts.GoExts {
			if !aliasedPaths[ext.ImportPath] {
				fmt.Fprintf(&buf, "\t_ %q\n", ext.ImportPath)
			}
		}
	}
	buf.WriteString(")\n\n")

	if len(g.opts.EmbedDirs) > 0 {
		g.emitEmbed(&buf)
	}

	if isBundle {
		g.internSym("require")
		g.internSym("require_relative")
		g.internSym("load")
		g.internSym("__aot_orig_require")
		g.internSym("__aot_orig_require_relative")
		g.internSym("__aot_orig_load")
		g.internSym("alias_method")
	}
	g.emitHelpers(&buf)
	if isBundle {
		orbBytes, err := buildEmbeddedVirtualOrbWithOptions(modules, g.opts.noOrbSource, g.opts.orbSourceKeep)
		if err != nil {
			return "", err
		}
		buf.WriteString("var compiledOrbImage = []byte{")
		for i, byt := range orbBytes {
			if i%16 == 0 {
				buf.WriteString("\n\t")
			}
			fmt.Fprintf(&buf, "0x%02x, ", byt)
		}
		buf.WriteString("\n}\n")
		g.emitRequireHooks(&buf, modules)
	}
	g.emitSymbolTable(&buf)

	buf.Write(unitsBuf.Bytes())

	// 4. Run entrypoint
	rootFn := g.info[modules[0].Root].fn
	buf.WriteString("// Run executes the compiled Ruby script.\n")
	buf.WriteString("func Run(mrb *oruby.MrbState) (oruby.Value, error) {\n")
	buf.WriteString("\tmrb.AotInit()\n")
	buf.WriteString("\tinitSymbols(mrb)\n")
	if isBundle {
		buf.WriteString("\tinitCompiledRequire(mrb)\n")
		if g.pure() {
			buf.WriteString("\tinitCompiledEvals(mrb)\n")
		}
		entryKey := modules[0].FilePath
		if entryKey == "" {
			entryKey = modules[0].RelPath
		}
		buf.WriteString(fmt.Sprintf("\tcompiledBegin(mrb, %q)\n", entryKey))
	}
	buf.WriteString("\t_sc := mrb.AotScopePush(mrb.ObjectClass().Value(), true)\n")
	buf.WriteString(fmt.Sprintf("\tres, err := %s(mrb, mrb.TopSelf(), nil, mrb.NilValue(), mrb.AotTopCtx(), nil)\n", rootFn))
	buf.WriteString("\tmrb.AotScopePop(_sc)\n")
	if isBundle {
		entryKey := modules[0].FilePath
		if entryKey == "" {
			entryKey = modules[0].RelPath
		}
		buf.WriteString(fmt.Sprintf("\tcompiledFinish(mrb, %q, err == nil)\n", entryKey))
	}
	buf.WriteString("\tif err != nil {\n\t\tmrb.AotLocalJumpCheck()\n\t\treturn res, mrb.AotBoundaryErr()\n\t}\n")
	buf.WriteString("\treturn res, nil\n")
	buf.WriteString("}\n\n")

	// 5. Optional main() for standalone binaries
	if g.opts.Standalone {
		entry := modules[0].FilePath
		if entry == "" {
			entry = modules[0].RelPath
		}
		writeStandaloneMain(&buf, entry, g.pure())
	}

	rawSrc := rewriteTableRefs(buf.String())
	if g.opts.NoFormat {
		return g.finishFile(rawSrc), nil
	}
	g.opts.Progress.report("format", 0, 0, fmt.Sprintf("%d bytes of Go source", len(rawSrc)))
	formatted, err := format.Source([]byte(rawSrc))
	if err != nil {
		return rawSrc, fmt.Errorf("formatting generated Go code: %w\nSource:\n%s", err, rawSrc)
	}

	return g.finishFile(string(formatted)), nil
}

// GeneratePackageFiles produces a multi-file Go package (aot_runtime.go + one
// aot_mod_NNN.go file per ModuleUnit) for fast parallel compilation of large
// projects such as Rails apps or .orb bundles.
func (g *CodeGen) GeneratePackageFiles(modules []*ModuleUnit) (map[string]string, error) {
	if len(modules) == 0 {
		return nil, fmt.Errorf("no modules provided to generate")
	}

	isBundle := len(modules) > 1 || modules[0].SourceOrb != nil
	if err := g.checkRuntime(isBundle); err != nil {
		return nil, err
	}
	g.isBundle = isBundle
	g.reset()

	for _, op := range []string{"+", "-", "*", "/", "%", "==", "!=", "<", "<=", ">", ">=", "[]", "[]=", "each"} {
		g.internSym(op)
	}

	// 1. Whole program analysis
	for i, mod := range modules {
		prefix := ""
		if isBundle {
			prefix = fmt.Sprintf("Mod_%d_", i)
		}
		file := mod.FilePath
		if file == "" {
			file = mod.RelPath
		}
		g.opts.Progress.report("analyze", i+1, len(modules), file)
		if mod.VM {
			if g.vmFileMethodsOK(mod) {
				// bytecode run by the VM, with its method bodies compiled
				g.analyze(mod.Root, nil, kindTop, 0, prefix, file, "")
				mod.vmMethods = g.vmFileMethods(mod.Root, nil, nil)
				g.markVMFile(mod.Root)
				continue
			}
			// bytecode run by the VM: no compiled functions, only the entry
			g.info[mod.Root] = &unitInfo{kind: kindTop, fn: fmt.Sprintf("%sIRep_%d", prefix, mod.Root.Index)}
			g.units = append(g.units, mod.Root)
			continue
		}
		g.analyze(mod.Root, nil, kindTop, 0, prefix, file, "")
		g.info[mod.Root].erbEval = mod.Eval != nil && mod.Eval.ERB
	}
	g.analyzeDefs(compiledModules(modules))
	g.analyzeTypedUnits()
	if g.opts.CheckRBS && len(g.rbsDiagnostics) > 0 {
		var msgs []string
		for _, d := range g.rbsDiagnostics {
			msgs = append(msgs, d.String())
		}
		return nil, fmt.Errorf("RBS type check failed:\n  %s", strings.Join(msgs, "\n  "))
	}

	files := make(map[string]string, len(modules)+1)

	// 2. Emit each module into its own .go file
	groupSize := g.opts.GroupSize
	if groupSize < 0 && len(modules) > 40 {
		groupSize = 40
	}
	if groupSize < 0 && g.opts.SourceNames {
		for _, mod := range modules {
			if sourceGemDir(mod.RelPath) != "" {
				groupSize = 40
				break
			}
		}
	}
	grouped := groupSize > 0 && isBundle
	var raws []rawModule
	for i, mod := range modules {
		g.opts.Progress.report("emit", i+1, len(modules), mod.RelPath)
		g.modIntrinsics = make(map[string]bool)
		var bodyBuf bytes.Buffer
		if mod.VM {
			if err := g.emitVMFileMethods(&bodyBuf, mod); err != nil {
				return nil, err
			}
			g.emitVMStub(&bodyBuf, mod)
		} else {
			var allUnits []*IRepUnit
			g.collectCompiledUnits(mod.Root, &allUnits)
			for _, unit := range allUnits {
				if err := g.emitUnit(&bodyBuf, unit); err != nil {
					return nil, err
				}
			}
		}

		var modBuf bytes.Buffer
		modBuf.WriteString(fmt.Sprintf("// Code generated by oruby-compiler. DO NOT EDIT.\n// oruby-module: %s\n// oruby-hash: %08x\n\npackage %s\n\nimport (\n%s",
			filepath.ToSlash(mod.RelPath), mod.Hash32, g.opts.PackageName, g.runtimeImport()))
		for _, pkg := range sortedIntrinsicPkgs(g.modIntrinsics) {
			fmt.Fprintf(&modBuf, "\t%s %q\n", pkg.alias, pkg.importPath)
		}
		modBuf.WriteString(")\n\n")
		modBuf.Write(bodyBuf.Bytes())

		if grouped {
			raw := rawModule{index: i, text: modBuf.String()}
			if g.opts.SourceNames {
				raw.gem = sourceGemDir(mod.RelPath)
			}
			raws = append(raws, raw)
			continue
		}
		fileName := g.moduleFileName(i, mod.RelPath)
		modText := modBuf.String()
		if !grouped {
			modText = rewriteTableRefs(modText)
		}
		if g.opts.NoFormat {
			files[fileName] = g.finishFile(modText)
			continue
		}
		formattedMod, err := format.Source([]byte(modText))
		if err != nil {
			return nil, fmt.Errorf("formatting module %d (%s): %w\nSource:\n%s", i, mod.RelPath, err, modText)
		}
		files[fileName] = g.finishFile(string(formattedMod))
	}
	g.modIntrinsics = nil
	if grouped {
		modulePath := g.opts.ModulePath
		if modulePath == "" {
			modulePath = "app"
		}
		g.groups = planGroups(raws, groupSize, g.opts.maxGroupBytes, modulePath)
		if err := g.emitGroupPackages(files, modules, raws, g.groups); err != nil {
			return nil, err
		}
	}

	// 3. Emit aot_runtime.go
	var buf bytes.Buffer
	buf.WriteString(fmt.Sprintf("// Code generated by oruby-compiler. DO NOT EDIT.\n\npackage %s\n\n", g.opts.PackageName))
	buf.WriteString("import (\n")
	if len(g.opts.EmbedDirs) > 0 {
		buf.WriteString("\t\"embed\"\n")
	} else if isBundle {
		buf.WriteString("\t_ \"embed\"\n")
	}
	if g.opts.Standalone {
		buf.WriteString("\t\"os\"\n")
		if g.pure() {
			buf.WriteString("\t\"strconv\"\n")
		}
	}
	if isBundle {
		buf.WriteString("\t\"path/filepath\"\n")
		buf.WriteString("\t\"strings\"\n")
	}
	buf.WriteString("\t\"math\"\n")
	buf.WriteString("\t\"unsafe\"\n")
	buf.WriteString(g.runtimeImport())
	for _, grp := range g.groups {
		fmt.Fprintf(&buf, "\t%s %q\n", grp.name, grp.importPath)
	}
	if g.needsPureJSON(modules) {
		buf.WriteString("\t_ \"github.com/oruby/oruby/gem/json\"\n")
	}
	if g.opts.Standalone && !g.pure() {
		buf.WriteString("\t_ \"github.com/oruby/oruby/gem/stdlib\"\n")
		buf.WriteString("\torubysignal \"github.com/oruby/oruby/gem/signal\"\n")
		for _, ext := range g.opts.GoExts {
			fmt.Fprintf(&buf, "\t_ %q\n", ext.ImportPath)
		}
	}
	buf.WriteString(")\n\n")

	if len(g.opts.EmbedDirs) > 0 {
		g.emitEmbed(&buf)
	}

	if isBundle {
		g.internSym("require")
		g.internSym("require_relative")
		g.internSym("load")
		g.internSym("__aot_orig_require")
		g.internSym("__aot_orig_require_relative")
		g.internSym("__aot_orig_load")
		g.internSym("alias_method")
	}
	g.emitHelpers(&buf)
	if isBundle {
		orbBytes, err := buildEmbeddedVirtualOrbWithOptions(modules, g.opts.noOrbSource, g.opts.orbSourceKeep)
		if err != nil {
			return nil, err
		}
		files["aot_bundle.orb"] = string(orbBytes)
		buf.WriteString("//go:embed aot_bundle.orb\nvar compiledOrbImage []byte\n")
		g.emitRequireHooks(&buf, modules)
	}
	g.emitSymbolTable(&buf)

	rootFn := g.qualFn(g.info[modules[0].Root].fn)
	buf.WriteString("// Run executes the compiled Ruby script.\n")
	buf.WriteString("func Run(mrb *oruby.MrbState) (oruby.Value, error) {\n")
	buf.WriteString("\tmrb.AotInit()\n")
	buf.WriteString("\tinitSymbols(mrb)\n")
	for _, grp := range g.groups {
		fmt.Fprintf(&buf, "\t%s.Init(mrb)\n", grp.name)
	}
	if isBundle {
		buf.WriteString("\tinitCompiledRequire(mrb)\n")
		if g.pure() {
			buf.WriteString("\tinitCompiledEvals(mrb)\n")
		}
		entryKey := modules[0].FilePath
		if entryKey == "" {
			entryKey = modules[0].RelPath
		}
		buf.WriteString(fmt.Sprintf("\tcompiledBegin(mrb, %q)\n", entryKey))
	}
	buf.WriteString("\t_sc := mrb.AotScopePush(mrb.ObjectClass().Value(), true)\n")
	buf.WriteString(fmt.Sprintf("\tres, err := %s(mrb, mrb.TopSelf(), nil, mrb.NilValue(), mrb.AotTopCtx(), nil)\n", rootFn))
	buf.WriteString("\tmrb.AotScopePop(_sc)\n")
	if isBundle {
		entryKey := modules[0].FilePath
		if entryKey == "" {
			entryKey = modules[0].RelPath
		}
		buf.WriteString(fmt.Sprintf("\tcompiledFinish(mrb, %q, err == nil)\n", entryKey))
	}
	buf.WriteString("\tif err != nil {\n\t\tmrb.AotLocalJumpCheck()\n\t\treturn res, mrb.AotBoundaryErr()\n\t}\n")
	buf.WriteString("\treturn res, nil\n}\n\n")

	if g.opts.Standalone {
		entry := modules[0].FilePath
		if entry == "" {
			entry = modules[0].RelPath
		}
		writeStandaloneMain(&buf, entry, g.pure())
	}

	if len(g.groups) > 0 {
		buf.WriteString("func init() {\n")
		for _, grp := range g.groups {
			fmt.Fprintf(&buf, "\t%s.RequireHook = doCompiledRequire\n", grp.name)
		}
		buf.WriteString("}\n\n")
	}

	runtimeName := "aot_runtime.go"
	if g.opts.SourceNames && g.opts.Standalone {
		runtimeName = "main.go"
	}
	runtimeSrc := buf.String()
	if len(g.groups) > 0 {
		runtimeSrc = g.pruneMainTable(runtimeSrc)
	} else {
		runtimeSrc = rewriteTableRefs(runtimeSrc)
	}
	if g.opts.NoFormat {
		files[runtimeName] = runtimeSrc
		return files, nil
	}
	g.opts.Progress.report("format", 0, 0, runtimeName)
	formattedRuntime, err := format.Source([]byte(runtimeSrc))
	if err != nil {
		return nil, fmt.Errorf("formatting %s: %w\nSource:\n%s", runtimeName, err, runtimeSrc)
	}
	files[runtimeName] = string(formattedRuntime)
	return files, nil
}

func writeStandaloneMain(buf *bytes.Buffer, entry string, pureMode bool) {
	if pureMode {
		buf.WriteString("func runWorker(w *oruby.Worker) int {\n")
		buf.WriteString("\tmrb := w.Open()\n")
		buf.WriteString("\tmrb.SignalDefaults()\n")
		buf.WriteString("\tmrb.DefineGlobalConst(\"ARGV\", mrb.Value(os.Args[1:]))\n")
		buf.WriteString(fmt.Sprintf("\tmrb.SetGV(\"$0\", %q)\n", entry))
		buf.WriteString(fmt.Sprintf("\tmrb.SetGV(\"$PROGRAM_NAME\", %q)\n", entry))
		buf.WriteString("\t_, err := Run(mrb)\n")
		buf.WriteString("\tcode := 0\n")
		buf.WriteString("\tif err != nil {\n")
		buf.WriteString("\t\tcode, _ = mrb.ReportException(os.Args[0], err)\n")
		buf.WriteString("\t} else {\n")
		buf.WriteString("\t\tcode = mrb.FinishProgram(os.Args[0])\n")
		buf.WriteString("\t}\n")
		buf.WriteString("\tif w == nil {\n")
		buf.WriteString("\t\tmrb.Close()\n")
		buf.WriteString("\t}\n")
		buf.WriteString("\treturn code\n")
		buf.WriteString("}\n\n")
		buf.WriteString("func main() {\n")
		buf.WriteString("\tworkers, _ := strconv.Atoi(os.Getenv(\"ORUBY_WORKERS\"))\n")
		buf.WriteString("\toruby.ExitProcess(oruby.RunWorkers(workers, runWorker))\n")
		buf.WriteString("}\n\n")
		return
	}
	buf.WriteString("func main() {\n")
	buf.WriteString("\tmrb := oruby.MrbOpen()\n")
	buf.WriteString("\torubysignal.InstallDefaults(mrb)\n\n")
	buf.WriteString("\tmrb.DefineGlobalConst(\"ARGV\", mrb.Value(os.Args[1:]))\n")
	buf.WriteString(fmt.Sprintf("\tmrb.SetGV(\"$0\", %q)\n", entry))
	buf.WriteString(fmt.Sprintf("\tmrb.SetGV(\"$PROGRAM_NAME\", %q)\n", entry))
	buf.WriteString("\t_, err := Run(mrb)\n")
	buf.WriteString("\tcode := 0\n")
	buf.WriteString("\tif err != nil {\n")
	buf.WriteString("\t\tcode, _ = mrb.ReportException(os.Args[0], err)\n")
	buf.WriteString("\t} else {\n")
	buf.WriteString("\t\tcode = mrb.FinishProgram(os.Args[0])\n")
	buf.WriteString("\t}\n")
	buf.WriteString("\tmrb.Close()\n")
	buf.WriteString("\tos.Exit(code)\n")
	buf.WriteString("}\n\n")
}

func collectUnits(u *IRepUnit, list *[]*IRepUnit) {
	*list = append(*list, u)
	for _, child := range u.Children {
		collectUnits(child, list)
	}
}

func (g *CodeGen) collectCompiledUnits(u *IRepUnit, list *[]*IRepUnit) {
	if inf := g.info[u]; inf != nil && inf.vmMethod {
		return
	}
	*list = append(*list, u)
	for _, child := range u.Children {
		g.collectCompiledUnits(child, list)
	}
}

// analyze assigns kinds, names, and enclosing class/module scopes to the irep tree.
func (g *CodeGen) analyze(u *IRepUnit, parent *IRepUnit, kind unitKind, childIdx int, prefix, file, className string) {
	if u.File != "" && (filepath.IsAbs(u.File) || file == "") && !oruby.IsOrbVirtualPath(file) {
		file = u.File
	}
	inf := &unitInfo{
		kind:      kind,
		parent:    parent,
		fn:        fmt.Sprintf("%sIRep_%d", prefix, u.Index),
		prefix:    prefix,
		file:      file,
		childIdx:  childIdx,
		className: normalizeRBSClass(className),
	}
	g.info[u] = inf
	g.units = append(g.units, u)

	kinds := make([]unitKind, len(u.Children))
	names := make([]string, len(u.Children))
	singletons := make([]bool, len(u.Children))
	childClass := make([]string, len(u.Children))
	regClass := make(map[uint32]string)
	for i := range kinds {
		kinds[i] = kindBlock
		childClass[i] = inf.className
	}
	for idx, ins := range u.Instructions {
		switch ins.Op {
		case OpCLASS, OpMODULE:
			if int(ins.B) < len(u.Syms) {
				cname := u.Syms[ins.B]
				if inf.className != "" {
					cname = inf.className + "::" + cname
				}
				regClass[ins.A] = cname
			}
		case OpTDEF, OpSDEF:
			if int(ins.C) < len(kinds) {
				kinds[ins.C] = kindMethod
				if ins.Op == OpSDEF {
					singletons[ins.C] = true
				}
				if int(ins.B) < len(u.Syms) {
					names[ins.C] = u.Syms[ins.B]
				}
			}
		case OpMETHOD:
			if int(ins.B) < len(kinds) {
				kinds[ins.B] = kindMethod
				if idx+1 < len(u.Instructions) && u.Instructions[idx+1].Op == OpDEF && int(u.Instructions[idx+1].B) < len(u.Syms) {
					names[ins.B] = u.Syms[u.Instructions[idx+1].B]
				}
			}
		case OpLAMBDA:
			if int(ins.B) < len(kinds) {
				kinds[ins.B] = kindLambda
			}
		case OpBLOCK:
			if int(ins.B) < len(kinds) && (isLambdaCall(u, idx) || isMethodBodyBlock(u, idx)) {
				kinds[ins.B] = kindLambda
			}
		case OpEXEC:
			if int(ins.B) < len(kinds) {
				kinds[ins.B] = kindClass
				if cname, ok := regClass[ins.A]; ok {
					childClass[ins.B] = cname
				}
			}
		}
		if ins.Op == OpBLOCK || ins.Op == OpLAMBDA {
			inf.needEnv = true
		}
	}
	for i, c := range u.Children {
		g.analyze(c, u, kinds[i], i, prefix, file, childClass[i])
		if kinds[i] == kindMethod {
			g.info[c].method = names[i]
			g.info[c].singleton = singletons[i]
			if len(c.VMBytecode) > 0 {
				g.info[c].vmMethod = true
			}
		}
	}

	if kind == kindMethod {
		inf.needCtx = subtreeHas(g, u, func(u *IRepUnit, ins Instruction) bool {
			if ins.Op == OpSUPER || ins.Op == OpARGARY {
				return true
			}
			return (ins.Op == OpSSEND0 || ins.Op == OpSSEND) && int(ins.B) < len(u.Syms) && u.Syms[ins.B] == "__defined_super?"
		})
	}
}

// isLambdaCall reports whether OpBLOCK at idx is immediately passed to Kernel#lambda.
func isLambdaCall(u *IRepUnit, idx int) bool {
	ins := u.Instructions[idx]
	if idx+1 >= len(u.Instructions) {
		return false
	}
	nx := u.Instructions[idx+1]
	return nx.Op == OpSSENDB && nx.C == 0 && nx.A+1 == ins.A && int(nx.B) < len(u.Syms) && u.Syms[nx.B] == "lambda"
}

// isMethodBodyBlock reports whether OpBLOCK at idx is the block of a
// define_method / define_singleton_method call. That block becomes a method
// body, whose `return` ends the method: it is compiled as a lambda is, or the
// return would unwind to the frame the block was written in (a class body, or
// the top level of the script, which it would end).
func isMethodBodyBlock(u *IRepUnit, idx int) bool {
	if idx+1 >= len(u.Instructions) {
		return false
	}
	ins, nx := u.Instructions[idx], u.Instructions[idx+1]
	if (nx.Op != OpSSENDB && nx.Op != OpSENDB) || int(nx.B) >= len(u.Syms) || int(nx.A)+1+int(nx.C) != int(ins.A) {
		return false
	}
	switch u.Syms[nx.B] {
	case "define_method", "define_singleton_method":
		return true
	case "send", "__send__", "public_send":
		// send(:define_method, name) { }: the method's name as a literal in
		// the first argument, which is loaded last into its register
		for j := idx - 1; j >= 0; j-- {
			switch in := u.Instructions[j]; {
			case in.Op == OpJMP || in.Op == OpDEBUG || in.A > nx.A+1:
			case in.A == nx.A+1 && in.Op == OpLOADSYM && int(in.B) < len(u.Syms):
				return u.Syms[in.B] == "define_method" || u.Syms[in.B] == "define_singleton_method"
			case in.A == nx.A+1 && in.Op == OpSTRING && int(in.B) < len(u.Pool):
				s, _ := u.Pool[in.B].(string)
				return s == "define_method" || s == "define_singleton_method"
			default:
				return false
			}
		}
	}
	return false
}

// subtreeHas checks unit and its blocks/lambdas (not nested methods or classes)
func subtreeHas(g *CodeGen, u *IRepUnit, pred func(*IRepUnit, Instruction) bool) bool {
	for _, ins := range u.Instructions {
		if pred(u, ins) {
			return true
		}
	}
	for _, c := range u.Children {
		if inf := g.info[c]; inf != nil && (inf.kind == kindBlock || inf.kind == kindLambda) {
			if subtreeHas(g, c, pred) {
				return true
			}
		}
	}
	return false
}

// noteAttrNames records the literal names unit gives to attr_reader and
// attr_accessor.
func (g *CodeGen) noteAttrNames(u *IRepUnit) {
	for i, ins := range u.Instructions {
		if ins.Op != OpSSEND || int(ins.B) >= len(u.Syms) || u.Syms[ins.B] != "attr_reader" && u.Syms[ins.B] != "attr_accessor" {
			continue
		}
		for j := i - 1; j >= 0 && u.Instructions[j].Op == OpLOADSYM && u.Instructions[j].A > ins.A; j-- {
			if s := int(u.Instructions[j].B); s < len(u.Syms) {
				g.attrNames[u.Syms[s]] = true
			}
		}
	}
}

func (g *CodeGen) analyzeDefs(modules []*ModuleUnit) {
	// in order: a block nested in a block or lambda takes its method's name
	// from the outer one, and the output must not change between runs
	for _, u := range g.units {
		inf := g.info[u]
		if g.pure() {
			g.noteAttrNames(u)
		}
		// block homes
		if inf.kind == kindBlock {
			depth := 1
			p := inf.parent
			for p != nil && g.info[p].kind == kindBlock {
				depth++
				p = g.info[p].parent
			}
			inf.home = p
			inf.homeDepth = depth
			if p != nil {
				inf.method = g.info[p].method
				for _, ins := range u.Instructions {
					if ins.Op == OpRETURN_BLK {
						g.info[p].retHome = true
					}
				}
			}
		} else if inf.kind == kindLambda {
			inf.home = u
			inf.method = ""
			if inf.parent != nil {
				inf.method = g.info[inf.parent].method
			}
		}
		// method definitions
		if inf.vmFile {
			// the VM runs these: a def may be conditional or redone by eval,
			// so it only makes its name ambiguous
			vmFileDefs(g, u, inf)
			continue
		}
		for _, ins := range u.Instructions {
			switch ins.Op {
			case OpTDEF, OpSDEF:
				if int(ins.B) >= len(u.Syms) || int(ins.C) >= len(u.Children) {
					continue
				}
				name := u.Syms[ins.B]
				child := u.Children[ins.C]
				g.defCount[name]++
				if ins.Op == OpTDEF && inf.kind == kindTop {
					g.topDefs[name] = child
				}
				if inf.kind == kindTop || inf.kind == kindClass {
					k := rbsMethodKey{className: inf.className, method: name, singleton: ins.Op == OpSDEF}
					g.scopedDefCount[k]++
					g.scopedDefs[k] = child
				}
			case OpDEF:
				if int(ins.B) < len(u.Syms) {
					name := u.Syms[ins.B]
					g.defCount[name]++
					k := rbsMethodKey{className: inf.className, method: name, singleton: false}
					g.scopedDefCount[k] += 2
				}
			case OpALIAS:
				if int(ins.A) < len(u.Syms) {
					name := u.Syms[ins.A]
					g.defCount[name] += 2
					g.scopedDefCount[rbsMethodKey{className: inf.className, method: name, singleton: false}] += 2
					g.scopedDefCount[rbsMethodKey{className: inf.className, method: name, singleton: true}] += 2
				}
			case OpUNDEF:
				if int(ins.A) < len(u.Syms) {
					name := u.Syms[ins.A]
					g.defCount[name] += 2
					g.scopedDefCount[rbsMethodKey{className: inf.className, method: name, singleton: false}] += 2
					g.scopedDefCount[rbsMethodKey{className: inf.className, method: name, singleton: true}] += 2
				}
			}
		}
	}
	// fixed arity methods get positional fast entry points
	for _, u := range g.units {
		inf := g.info[u]
		if inf.kind != kindMethod || inf.vmMethod {
			continue
		}
		if arity := unitFixedArity(u); arity >= 0 {
			g.compiledArity[inf.fn] = arity
		} else if arity := unitFixedArityBlockParam(u); arity >= 0 && g.pure() {
			// an &blk parameter binds the block the entry gets anyway
			g.compiledArity[inf.fn] = arity
			g.fixedBlockParam[inf.fn] = true
		} else if g.pure() && len(u.Instructions) > 0 && u.Instructions[0].Op == OpENTER {
			a := u.Instructions[0].A
			req, opt := aspecReq(a), aspecOpt(a)
			if a&^(uint32(0x1f)<<18|uint32(0x1f)<<13|1) != 0 || req+opt > 6 {
				continue // rest, post, keyword parameters or &nil
			}
			if opt > 0 {
				g.optArity[inf.fn] = [2]int{req, opt}
				continue
			}
			// the method creates closures: its registers are in an AotEnv
			g.compiledArity[inf.fn] = req
			g.fixedClosure[inf.fn] = true
			g.fixedBlockParam[inf.fn] = a&1 != 0
		}
	}
}

// directTarget returns compiled function for receiver-less call of a top
// level method when the call can be statically bound.
func (g *CodeGen) directTarget(name string, numArgs int) (string, bool) {
	if g.defCount[name] != 1 {
		return "", false
	}
	u := g.topDefs[name]
	if u == nil {
		return "", false
	}
	inf := g.info[u]
	if inf == nil || inf.needCtx {
		return "", false
	}
	arity, ok := g.compiledArity[inf.fn]
	if !ok || arity != numArgs || g.fixedClosure[inf.fn] {
		return "", false
	}
	return inf.fn, true
}

func (g *CodeGen) fastFuncsArg(fn string) string {
	if o, ok := g.optArity[fn]; ok {
		var fns []string
		for n := o[0]; n <= o[0]+o[1] && n <= 2; n++ {
			fns = append(fns, fmt.Sprintf("Fn%d: %s_f%d", n, fn, n))
		}
		if len(fns) == 0 {
			return ""
		}
		return fmt.Sprintf(", oruby.AotFastFuncs{%s}", strings.Join(fns, ", "))
	}
	arity, ok := g.compiledArity[fn]
	if !ok {
		return ""
	}
	switch arity {
	case 0:
		return fmt.Sprintf(", oruby.AotFastFuncs{Fn0: %s_f0}", fn)
	case 1:
		return fmt.Sprintf(", oruby.AotFastFuncs{Fn1: %s_f1}", fn)
	case 2:
		return fmt.Sprintf(", oruby.AotFastFuncs{Fn2: %s_f2}", fn)
	}
	return ""
}

func (g *CodeGen) emitSymbolTable(b *bytes.Buffer) {
	if len(g.groups) > 0 {
		b.WriteString(symTableMarker + "\n")
		return
	}
	b.WriteString("var aotPkgID = oruby.AotNextPkgID()\n\n")
	b.WriteString("func initSymbols(mrb *oruby.MrbState) {\n")
	var symsLiteral, strsLiteral string
	if len(g.symList) > 0 {
		var names []string
		for _, s := range g.symList {
			names = append(names, fmt.Sprintf("%q", s))
		}
		symsLiteral = "[]string{" + strings.Join(names, ", ") + "}"
	} else {
		symsLiteral = "nil"
	}
	if len(g.strList) > 0 {
		var strs []string
		for _, s := range g.strList {
			strs = append(strs, fmt.Sprintf("%q", s))
		}
		strsLiteral = "[]string{" + strings.Join(strs, ", ") + "}"
	} else {
		strsLiteral = "nil"
	}
	fmt.Fprintf(b, "\tmrb.AotInitPkg(aotPkgID, %s, %s, %d)\n", symsLiteral, strsLiteral, g.icCount)
	b.WriteString("}\n\n")
}

func (g *CodeGen) emitEmbed(buf *bytes.Buffer) {
	buf.WriteString("//go:embed ")
	for i, dir := range g.opts.EmbedDirs {
		if i > 0 {
			buf.WriteString(" ")
		}
		buf.WriteString(dir)
	}
	buf.WriteString("\nvar embeddedFS embed.FS\n\n")
	buf.WriteString("func init() {\n")
	buf.WriteString("\toruby.Gem(\"embed\", func(mrb *oruby.MrbState) interface{} {\n")
	buf.WriteString("\t\torubyMod := mrb.DefineModule(\"ORuby\")\n")
	buf.WriteString("\t\tembedMod := mrb.DefineModuleUnder(orubyMod, \"Embed\")\n")
	buf.WriteString("\t\tembedMod.DefineClassMethod(\"read\", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {\n")
	buf.WriteString("\t\t\tpath := mrb.GetArgsFirst().String()\n")
	buf.WriteString("\t\t\tdata, err := embeddedFS.ReadFile(path)\n")
	buf.WriteString("\t\t\tif err != nil {\n")
	buf.WriteString("\t\t\t\treturn mrb.Raise(mrb.ERuntimeError(), err.Error())\n")
	buf.WriteString("\t\t\t}\n")
	buf.WriteString("\t\t\treturn mrb.StrNew(string(data))\n")
	buf.WriteString("\t\t}, mrb.ArgsReq(1))\n")
	buf.WriteString("\t\treturn nil\n")
	buf.WriteString("\t})\n")
	buf.WriteString("}\n\n")
}

func (g *CodeGen) emitHelpers(b *bytes.Buffer) {
	symAdd := g.internSym("+")
	symSub := g.internSym("-")
	symMul := g.internSym("*")
	symDiv := g.internSym("/")
	symMod := g.internSym("%")
	symEq := g.internSym("==")
	symNeq := g.internSym("!=")
	symLt := g.internSym("<")
	symLe := g.internSym("<=")
	symGt := g.internSym(">")
	symGe := g.internSym(">=")
	symIdx := g.internSym("[]")
	symSetIdx := g.internSym("[]=")

	b.WriteString(`
var (
	_ = unsafe.Pointer(nil)
	_ = math.Floor
)

// recursion budget of typed specialized functions; when exhausted the
// generic code runs (mrb.AotIntDisable) until the outermost call returns
const aotIntMaxDepth = 10000

const aotMinInt = -1 << 63

// aotLArr is an Array a typed function created itself and never lets out
// (compiler/types.go, local arrays): a Go slice, not an mruby object. The
// element type is known at compile time, so only one of i, f and b is used.
type aotLArr struct {
	i []int64
	f []float64
	b []bool
	s []*aotLStr
}

// aotBoxStrs boxes the Strings of a local Array into mruby Strings, one object
// for each distinct local String (so an element in two places stays one object).
func aotBoxStrs(mrb *oruby.MrbState, list []*aotLStr) []oruby.Value {
	seen := make(map[*aotLStr]oruby.Value, len(list))
	out := make([]oruby.Value, len(list))
	for i, e := range list {
		v, ok := seen[e]
		if !ok {
			v = mrb.AotStrFromLocal(e.b, e.asc)
			seen[e] = v
		}
		out[i] = v
	}
	return out
}

// aotLHash is a Hash a typed function created itself and never lets out: keys
// (Integers or Symbol ids) in insertion order with their values in vi or vf,
// and the Hash.new default when it has one.
type aotLHash struct {
	skeys  []string // String keys in insertion order (when the keys are Strings)
	sidx   map[string]int
	keys   []int64
	vi     []int64
	vf     []float64
	idx    map[int64]int
	hasDef bool
	defI   int64
	defF   float64
}

func (h *aotLHash) n() int { return len(h.keys) + len(h.skeys) }

func (h *aotLHash) slotS(k string) (int, bool) {
	if i, ok := h.sidx[k]; ok {
		return i, true
	}
	if h.sidx == nil {
		h.sidx = map[string]int{}
	}
	h.sidx[k] = len(h.skeys)
	h.skeys = append(h.skeys, k)
	return len(h.skeys) - 1, false
}

func (h *aotLHash) setIS(k string, v int64) {
	i, had := h.slotS(k)
	if had {
		h.vi[i] = v
	} else {
		h.vi = append(h.vi, v)
	}
}

func (h *aotLHash) setFS(k string, v float64) {
	i, had := h.slotS(k)
	if had {
		h.vf[i] = v
	} else {
		h.vf = append(h.vf, v)
	}
}

func (h *aotLHash) slot(k int64) (int, bool) {
	if i, ok := h.idx[k]; ok {
		return i, true
	}
	if h.idx == nil {
		h.idx = map[int64]int{}
	}
	h.idx[k] = len(h.keys)
	h.keys = append(h.keys, k)
	return len(h.keys) - 1, false
}

func (h *aotLHash) setI(k, v int64) {
	i, had := h.slot(k)
	if had {
		h.vi[i] = v
	} else {
		h.vi = append(h.vi, v)
	}
}

func (h *aotLHash) setF(k int64, v float64) {
	i, had := h.slot(k)
	if had {
		h.vf[i] = v
	} else {
		h.vf = append(h.vf, v)
	}
}

// aotLStrPlus is a + b for two local (or parameter) Strings: a new local String
// whose encoding follows Ruby's: a's, except that US-ASCII digits followed by
// anything non-ASCII become UTF-8.
func aotLStrPlus(a, b *aotLStr) *aotLStr {
	asc := a.asc
	if asc {
		for _, c := range b.b {
			if c >= 0x80 {
				asc = false
				break
			}
		}
	}
	out := make([]byte, 0, len(a.b)+len(b.b))
	out = append(append(out, a.b...), b.b...)
	return &aotLStr{b: out, asc: asc}
}

// aotLStr is a String a typed function created itself and never lets out: its
// bytes, UTF-8 unless asc (the digits Integer#to_s answered, tagged US-ASCII).
type aotLStr struct {
	b   []byte
	asc bool
}

// the largest Array.new(n, v) a typed function allocates itself
const aotMaxLocalArr = 1 << 24

func aotIntAdd64(x, y int64) (int64, bool) {
	z := x + y
	return z, (x^z)&(y^z) >= 0
}

func aotIntSub64(x, y int64) (int64, bool) {
	z := x - y
	return z, (x^y)&(x^z) >= 0
}

func aotIntMul64(x, y int64) (int64, bool) {
	z := x * y
	if x == 0 || y == 0 {
		return z, true
	}
	return z, z/y == x && !(x == -1 && y == aotMinInt) && !(y == -1 && x == aotMinInt)
}

func aotIntDiv64(x, y int64) (int64, bool) {
	if y == 0 || (x == aotMinInt && y == -1) {
		return 0, false
	}
	q := x / y
	r := x % y
	if r != 0 && (x^y) < 0 {
		q--
	}
	return q, true
}

func aotIntMod64(x, y int64) (int64, bool) {
	if y == 0 {
		return 0, false
	}
	if x == aotMinInt && y == -1 {
		return 0, true
	}
	r := x % y
	if r != 0 && (r^y) < 0 {
		r += y
	}
	return r, true
}

func aotFloatMod64(x, y float64) (float64, bool) {
	if y == 0 {
		return 0, false
	}
	r := math.Mod(x, y)
	if r != 0 && (r < 0) != (y < 0) {
		r += y
	}
	return r, true
}

func aotFloatNaN() float64          { return math.NaN() }
func aotFloatInf(sign int) float64  { return math.Inf(sign) }
func aotFloatFloor(x float64) (int64, bool) {
	f := math.Floor(x)
	if f != f || f < -9223372036854775808.0 || f >= 9223372036854775808.0 {
		return 0, false
	}
	return int64(f), true
}
func aotFloatCeil(x float64) (int64, bool) {
	f := math.Ceil(x)
	if f != f || f < -9223372036854775808.0 || f >= 9223372036854775808.0 {
		return 0, false
	}
	return int64(f), true
}
func aotFloatRound(x float64) (int64, bool) {
	f := math.Round(x)
	if f != f || f < -9223372036854775808.0 || f >= 9223372036854775808.0 {
		return 0, false
	}
	return int64(f), true
}
func aotFloatPow(x, y float64) (float64, bool) {
	if x < 0 && math.Trunc(y) != y {
		return 0, false // Ruby returns Complex
	}
	return math.Pow(x, y), true
}
func aotIntPow64(base, exp int64) (int64, bool) {
	if exp < 0 {
		return 0, false // Ruby returns Rational
	}
	var res int64 = 1
	b := base
	e := exp
	for e > 0 {
		if e&1 != 0 {
			var ok bool
			res, ok = aotIntMul64(res, b)
			if !ok {
				return 0, false
			}
		}
		e >>= 1
		if e > 0 {
			var ok bool
			b, ok = aotIntMul64(b, b)
			if !ok {
				return 0, false
			}
		}
	}
	return res, true
}
func aotIntShl64(x, y int64) (int64, bool) {
	if y < 0 || y >= 63 {
		return 0, false
	}
	if x == 0 {
		return 0, true
	}
	z := x << uint(y)
	if (z >> uint(y)) != x {
		return 0, false // overflow to BigInt
	}
	return z, true
}
func aotIntShr64(x, y int64) (int64, bool) {
	if y < 0 {
		return 0, false
	}
	if y >= 63 {
		if x < 0 {
			return -1, true
		}
		return 0, true
	}
	return x >> uint(y), true
}
func aotMathSqrt(x float64) (float64, bool) {
	if x < 0 {
		return 0, false
	}
	return math.Sqrt(x), true
}
func aotMathSin(x float64) float64          { return math.Sin(x) }
func aotMathCos(x float64) float64          { return math.Cos(x) }
func aotMathTan(x float64) float64          { return math.Tan(x) }
func aotMathExp(x float64) float64          { return math.Exp(x) }
func aotMathHypot(x, y float64) float64     { return math.Hypot(x, y) }
func aotMathLog(x float64) (float64, bool)  { if x < 0 { return 0, false }; return math.Log(x), true }
func aotMathLog2(x float64) (float64, bool) { if x < 0 { return 0, false }; return math.Log2(x), true }
func aotMathLog10(x float64) (float64, bool) { if x < 0 { return 0, false }; return math.Log10(x), true }

func aotInt(v oruby.Value) int64 { return oruby.AotInt(v) }

func aotSetInt(mrb *oruby.MrbState, i int64) oruby.Value {
	return mrb.AotIntValue(i)
}

func aotAddII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if mrb.AotIntOpsRedefined() || a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger {
		return a, false
	}
	x, y := aotInt(a), aotInt(b)
	z := x + y
	if (x^z)&(y^z) < 0 {
		return a, false
	}
	return mrb.AotIntValue(z), true
}

func aotSubII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if mrb.AotIntOpsRedefined() || a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger {
		return a, false
	}
	x, y := aotInt(a), aotInt(b)
	z := x - y
	if (x^y)&(x^z) < 0 {
		return a, false
	}
	return mrb.AotIntValue(z), true
}

func aotMulII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if mrb.AotIntOpsRedefined() || a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger {
		return a, false
	}
	x, y := aotInt(a), aotInt(b)
	if x == 0 || y == 0 {
		return aotSetInt(mrb, 0), true
	}
	z := x * y
	if z/y != x || (x == -1 && y == aotMinInt) || (y == -1 && x == aotMinInt) {
		return a, false
	}
	return mrb.AotIntValue(z), true
}

func aotDivII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if mrb.AotIntOpsRedefined() || a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger {
		return a, false
	}
	x, y := aotInt(a), aotInt(b)
	if y == 0 || (x == aotMinInt && y == -1) {
		return a, false
	}
	q := x / y
	if x%y != 0 && (x < 0) != (y < 0) {
		q--
	}
	return mrb.AotIntValue(q), true
}

func aotModII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if mrb.AotIntOpsRedefined() || a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger {
		return a, false
	}
	x, y := aotInt(a), aotInt(b)
	if y == 0 || (x == aotMinInt && y == -1) {
		return a, false
	}
	m := x % y
	if m != 0 && (m < 0) != (y < 0) {
		m += y
	}
	return mrb.AotIntValue(m), true
}

// Integer bit operations: both operands Integer, the core methods (the
// extra bop_redefined slots, one mask test), and the result no bignum; otherwise the method is called.
func aotAndII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger || mrb.AotIntBitOpsRedefined() {
		return a, false
	}
	return mrb.AotIntValue(aotInt(a) & aotInt(b)), true
}
func aotOrII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger || mrb.AotIntBitOpsRedefined() {
		return a, false
	}
	return mrb.AotIntValue(aotInt(a) | aotInt(b)), true
}
func aotXorII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger || mrb.AotIntBitOpsRedefined() {
		return a, false
	}
	return aotSetInt(mrb, aotInt(a)^aotInt(b)), true
}
func aotShlII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger || mrb.AotIntBitOpsRedefined() {
		return a, false
	}
	x, y := aotInt(a), aotInt(b)
	if y < 0 || y > 62 {
		return a, false
	}
	if z := x << uint(y); z>>uint(y) == x {
		return aotSetInt(mrb, z), true
	}
	return a, false
}
func aotShrII(mrb *oruby.MrbState, a, b oruby.Value) (oruby.Value, bool) {
	if a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger || mrb.AotIntBitOpsRedefined() {
		return a, false
	}
	y := aotInt(b)
	if y < 0 || y > 63 {
		return a, false
	}
	return aotSetInt(mrb, aotInt(a)>>uint(y)), true
}
func aotCmpII(mrb *oruby.MrbState, a, b oruby.Value) (int64, int64, bool) {
	if mrb.AotIntOpsRedefined() || a.Type() != oruby.MrbTTInteger || b.Type() != oruby.MrbTTInteger {
		return 0, 0, false
	}
	return aotInt(a), aotInt(b), true
}

func aotNum(v oruby.Value) (float64, bool) {
	switch v.Type() {
	case oruby.MrbTTFloat:
		return v.Float64(), true
	case oruby.MrbTTInteger:
		return float64(aotInt(v)), true
	}
	return 0, false
}

func aotFloats(mrb *oruby.MrbState, a, b oruby.Value) (float64, float64, bool) {
	if mrb.AotFloatOpsRedefined() || (a.Type() != oruby.MrbTTFloat && b.Type() != oruby.MrbTTFloat) {
		return 0, 0, false
	}
	x, ok1 := aotNum(a)
	y, ok2 := aotNum(b)
	return x, y, ok1 && ok2
}

func aotSend1(mrb *oruby.MrbState, a oruby.Value, sym oruby.MrbSym, b oruby.Value) oruby.Value {
	res, _ := mrb.AotCall1(a, a, sym, b, true)
	return res
}
`)
	arith := []struct{ name, op, sym string }{
		{"fastAdd", "+", symAdd}, {"fastSub", "-", symSub}, {"fastMul", "*", symMul},
	}
	for _, h := range arith {
		b.WriteString(fmt.Sprintf(`
func %s(mrb *oruby.MrbState, a, b oruby.Value) oruby.Value {
%s	if x, y, ok := aotFloats(mrb, a, b); ok {
		return mrb.FloatValue(x %s y)
	}
	_t := mrb.AotPkg(aotPkgID)
	return aotSend1(mrb, a, %s, b)
}
`, h.name, g.floOp(strings.TrimPrefix(h.name, "fast")), h.op, h.sym))
	}
	b.WriteString(fmt.Sprintf(`
func fastDiv(mrb *oruby.MrbState, a, b oruby.Value) oruby.Value {
%s	if x, y, ok := aotFloats(mrb, a, b); ok {
		return mrb.FloatValue(x / y)
	}
	_t := mrb.AotPkg(aotPkgID)
	return aotSend1(mrb, a, %s, b)
}

func fastMod(mrb *oruby.MrbState, a, b oruby.Value) oruby.Value {
	_t := mrb.AotPkg(aotPkgID)
	return aotSend1(mrb, a, %s, b)
}

func fastNeq(mrb *oruby.MrbState, a, b oruby.Value) oruby.Value {
	if eq, ok := mrb.AotStrEq(a, b); ok && mrb.AotCoreClassOK(oruby.AotCoreStrNeq) {
		return mrb.BoolValue(!eq)
	}
	if eq, ok := mrb.AotIdentEq(a, b); ok {
		return mrb.BoolValue(!eq)
	}
	_t := mrb.AotPkg(aotPkgID)
	return aotSend1(mrb, a, %s, b)
}
`, g.floOp("Div"), symDiv, symMod, symNeq))
	cmps := []struct{ name, op, sym string }{
		{"fastEq", "==", symEq}, {"fastLt", "<", symLt}, {"fastLe", "<=", symLe}, {"fastGt", ">", symGt}, {"fastGe", ">=", symGe},
	}
	for _, h := range cmps {
		extra := ""
		if h.name == "fastEq" {
			extra = "\tif eq, ok := mrb.AotStrEq(a, b); ok {\n\t\treturn mrb.BoolValue(eq)\n\t}\n" +
				"\tif eq, ok := mrb.AotIdentEq(a, b); ok {\n\t\treturn mrb.BoolValue(eq)\n\t}\n"
		}
		b.WriteString(fmt.Sprintf(`
func %s(mrb *oruby.MrbState, a, b oruby.Value) oruby.Value {
	if x, y, ok := aotFloats(mrb, a, b); ok {
		return mrb.BoolValue(x %s y)
	}
%s	_t := mrb.AotPkg(aotPkgID)
	return aotSend1(mrb, a, %s, b)
}
`, h.name, h.op, extra, h.sym))
	}
	b.WriteString(fmt.Sprintf(`
func fastGetIdx(mrb *oruby.MrbState, self, recv, key oruby.Value) (oruby.Value, error) {
%s	switch recv.Type() {
	case oruby.MrbTTArray:
		if key.Type() == oruby.MrbTTInteger && mrb.AotIdxOK(oruby.AotIdxAryAref, recv) {
			return mrb.AotAryRef(recv, int(aotInt(key))), nil
		}
	case oruby.MrbTTHash:
		if mrb.AotIdxOK(oruby.AotIdxHashAref, recv) {
			v := mrb.AotHashGet(recv, key)
			if mrb.HasExc() {
				return mrb.NilValue(), mrb.AotErr()
			}
			return v, nil
		}
	}
	_t := mrb.AotPkg(aotPkgID)
	return mrb.AotCall1(self, recv, %s, key, false)
}

func fastSetIdx(mrb *oruby.MrbState, self, recv, key, val oruby.Value) error {
	if key.Type() == oruby.MrbTTInteger && mrb.AotIdxOK(oruby.AotIdxAryAset, recv) {
		mrb.AotOp(oruby.AotOpArySet, recv, val, key, 0)
		if mrb.HasExc() {
			return mrb.AotErr()
		}
		return nil
	}
	if mrb.AotIdxOK(oruby.AotIdxHashAset, recv) {
		mrb.AotHashSet(recv, key, val)
		if mrb.HasExc() {
			return mrb.AotErr()
		}
		return nil
	}
	_t := mrb.AotPkg(aotPkgID)
	_, err := mrb.AotCall(self, recv, %s, []oruby.Value{key, val}, mrb.NilValue(), false, false)
	return err
}

// fastAset is the call recv[key] = val sent as a method: the builtin Array
// and Hash stores directly, anything else by an ordinary call. The result is
// the one of the method (the stored value for the builtins).
func fastAset(mrb *oruby.MrbState, self, recv, key, val oruby.Value) (oruby.Value, error) {
	if key.Type() == oruby.MrbTTInteger && mrb.AotIdxOK(oruby.AotIdxAryAset, recv) {
		mrb.AotOp(oruby.AotOpArySet, recv, val, key, 0)
		if mrb.HasExc() {
			return mrb.NilValue(), mrb.AotErr()
		}
		return val, nil
	}
	if mrb.AotIdxOK(oruby.AotIdxHashAset, recv) {
		mrb.AotHashSet(recv, key, val)
		if mrb.HasExc() {
			return mrb.NilValue(), mrb.AotErr()
		}
		return val, nil
	}
	_t := mrb.AotPkg(aotPkgID)
	return mrb.AotCall(self, recv, %s, []oruby.Value{key, val}, mrb.NilValue(), false, false)
}

func aotOpNot(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if recv.Type() == oruby.MrbTTTrue && mrb.AotCoreClassOK(oruby.AotCoreTrueNot) {
		return mrb.FalseValue(), nil
	}
	if recv.Type() == oruby.MrbTTFalse && ((!recv.IsNil() && mrb.AotCoreClassOK(oruby.AotCoreFalseNot)) || (recv.IsNil() && mrb.AotCoreClassOK(oruby.AotCoreNilNot))) {
		return mrb.TrueValue(), nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

// aotStrCat is the body of an interpolation step (OP_STRCAT): dst << src with a
// Fixnum written as its digits, as the VM does without a method call.
func aotStrCat(mrb *oruby.MrbState, dst, src oruby.Value) bool {
	if src.Type() == oruby.MrbTTInteger {
		src = mrb.AotIntToS(aotInt(src))
	}
	return mrb.AotStrConcatInPlace(dst, src)
}

func aotOpIntToS(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if recv.Type() == oruby.MrbTTInteger && mrb.AotCoreOK(oruby.AotCoreIntToS, recv) {
		return mrb.AotIntToS(aotInt(recv)), nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpBytesize(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrBytesize, recv) {
		if b, ok := mrb.AotStringBytes(recv); ok {
			return oruby.AotFixnum(int64(len(b))), nil
		}
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpEmpty(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrEmpty, recv) {
		b, _ := mrb.AotStringBytes(recv)
		return mrb.BoolValue(len(b) == 0), nil
	}
	if mrb.AotCoreOK(oruby.AotCoreAryEmpty, recv) {
		return mrb.BoolValue(mrb.AotAryLen(recv) == 0), nil
	}
	if mrb.AotCoreOK(oruby.AotCoreHashEmpty, recv) {
		return mrb.BoolValue(mrb.AotHashSize(recv) == 0), nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpLength(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym, isSize bool) (oruby.Value, error) {
	strSlot, arySlot, hashSlot := oruby.AotCoreStrLen, oruby.AotCoreAryLen, oruby.AotCoreHashLength
	if isSize {
		strSlot, arySlot, hashSlot = oruby.AotCoreStrSize, oruby.AotCoreArySize, oruby.AotCoreHashSize
	}
	if mrb.AotCoreOK(strSlot, recv) {
		if n, ok := mrb.AotStrLen(recv); ok {
			return mrb.AotIntValue(n), nil
		}
	} else if mrb.AotCoreOK(arySlot, recv) {
		return oruby.AotFixnum(int64(mrb.AotAryLen(recv))), nil
	} else if mrb.AotCoreOK(hashSlot, recv) {
		return oruby.AotFixnum(int64(mrb.AotHashSize(recv))), nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

// aotOpConcatLit is recv << "literal" with the literal prototype not yet copied.
func aotOpConcatLit(mrb *oruby.MrbState, self, recv, proto oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrConcat, recv) && mrb.AotStrConcatInPlace(recv, proto) {
		return recv, nil
	}
	return aotOpConcat(mrb, self, recv, mrb.AotStrDup(proto), sym)
}

func aotOpConcat(mrb *oruby.MrbState, self, recv, arg oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrConcat, recv) && mrb.AotStrConcatInPlace(recv, arg) {
		return recv, nil
	}
	if s, ok := aotShlII(mrb, recv, arg); ok {
		return s, nil
	}
	return mrb.AotCall1(self, recv, sym, arg, false)
}

func aotOpStrASCII(mrb *oruby.MrbState, self, recv oruby.Value, slot oruby.AotCoreID, op int, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(slot, recv) {
		if v, ok := mrb.AotStrASCIIOp(recv, op); ok {
			return v, nil
		}
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpGsub(mrb *oruby.MrbState, self, recv, pat, rep oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrGsub, recv) {
		if v, ok := mrb.AotStrGsubPlain(recv, pat, rep); ok {
			return v, nil
		}
	}
	return mrb.AotCall2(self, recv, sym, pat, rep, false)
}

func aotOpSplit(mrb *oruby.MrbState, self, recv, sep oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrSplit, recv) {
		if v, ok := mrb.AotStrSplitPlain(recv, sep); ok {
			return v, nil
		}
	}
	return mrb.AotCall1(self, recv, sym, sep, false)
}

func aotOpFirst(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreAryFirst, recv) {
		if mrb.AotAryLen(recv) > 0 {
			return mrb.AotAryRef(recv, 0), nil
		}
		return mrb.NilValue(), nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpLast(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreAryLast, recv) {
		if n := mrb.AotAryLen(recv); n > 0 {
			return mrb.AotAryRef(recv, n-1), nil
		}
		return mrb.NilValue(), nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpGetbyte(mrb *oruby.MrbState, self, recv, idx oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if idx.Type() == oruby.MrbTTInteger && mrb.AotCoreOK(oruby.AotCoreStrGetbyte, recv) {
		if bv, isInt, ok := mrb.AotStrGetbyte(recv, aotInt(idx)); ok {
			if isInt {
				return mrb.AotIntValue(bv), nil
			}
			return mrb.NilValue(), nil
		}
	}
	return mrb.AotCall1(self, recv, sym, idx, false)
}

func aotOpOrd(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrOrd, recv) {
		if cv, ok := mrb.AotStrOrd(recv); ok {
			return mrb.AotIntValue(cv), nil
		}
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpStartWith(mrb *oruby.MrbState, self, recv, arg oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrStartWith, recv) {
		if res, ok := mrb.AotStrStartWith(recv, arg); ok {
			return mrb.BoolValue(res), nil
		}
	}
	return mrb.AotCall1(self, recv, sym, arg, false)
}

func aotOpInclude(mrb *oruby.MrbState, self, recv, arg oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrInclude, recv) {
		if res, ok := mrb.AotStrInclude(recv, arg); ok {
			return mrb.BoolValue(res), nil
		}
	}
	return mrb.AotCall1(self, recv, sym, arg, false)
}

func aotOpEndWith(mrb *oruby.MrbState, self, recv, arg oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(oruby.AotCoreStrEndWith, recv) {
		if res, ok := mrb.AotStrEndWith(recv, arg); ok {
			return mrb.BoolValue(res), nil
		}
	}
	return mrb.AotCall1(self, recv, sym, arg, false)
}

func aotOpNilP(mrb *oruby.MrbState, self, recv oruby.Value, sym oruby.MrbSym) (oruby.Value, error) {
	if v, ok := mrb.AotNilP(recv); ok {
		return v, nil
	}
	return mrb.AotCall0(self, recv, sym, false)
}

func aotOpHashKeyP(mrb *oruby.MrbState, self, recv, key oruby.Value, slot oruby.AotCoreID, sym oruby.MrbSym) (oruby.Value, error) {
	if mrb.AotCoreOK(slot, recv) {
		if res, ok := mrb.AotHashKeyPFast(recv, key); ok {
			return mrb.BoolValue(res), nil
		}
	}
	return mrb.AotCall1(self, recv, sym, key, false)
}
`, g.getIdxStart(), symIdx, symSetIdx, symSetIdx))
}

// buildEmbeddedVirtualOrb keeps the source archive's load paths, assets and
// VM-only entries, including Ruby source stored for consumers such as I18n.
// Only Go-backed bytecode entries can be replaced with a placeholder.
func buildEmbeddedVirtualOrb(modules []*ModuleUnit) ([]byte, error) {
	return buildEmbeddedVirtualOrbWithOptions(modules, false, nil)
}

func keepOrbSourceEntry(path string, keep []string) bool {
	for _, pat := range keep {
		if pat != "" && strings.Contains(path, pat) {
			return true
		}
	}
	return false
}

// keepCompiledBytecode (ORUBY_AOT_KEEP_BYTECODE=1) keeps the bytecode of
// compiled files in the embedded bundle instead of a placeholder: the
// runtime's ORUBY_AOT_SKIP / ORUBY_AOT_ONLY can then run any of them as
// bytecode, to find a miscompiled file without rebuilding.
var keepCompiledBytecode = os.Getenv("ORUBY_AOT_KEEP_BYTECODE") == "1"

func buildEmbeddedVirtualOrbWithOptions(modules []*ModuleUnit, noOrbSource bool, orbSourceKeep []string) ([]byte, error) {
	builder := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	backed := make(map[string]bool, len(modules))
	for _, m := range modules {
		backed[oruby.NormalizeOrbPath(m.RelPath)] = true
	}
	var srcOrb *oruby.OrbFile
	for _, m := range modules {
		if m.SourceOrb != nil {
			srcOrb = m.SourceOrb
			break
		}
	}
	if srcOrb != nil {
		for i := range srcOrb.Entries {
			entry := &srcOrb.Entries[i]
			if noOrbSource && strings.HasPrefix(entry.Path, oruby.OrbSourcePrefix) && !keepOrbSourceEntry(entry.Path, orbSourceKeep) {
				continue
			}
			data := srcOrb.EntryData(entry)
			if backed[entry.Path] && entry.Kind == oruby.OrbKindMrb && !keepCompiledBytecode {
				data = []byte{0}
			}
			if err := builder.AddEntry(entry.Path, entry.Kind, entry.Flags, entry.Mode, data); err != nil {
				return nil, err
			}
		}
	}
	for i, m := range modules {
		if srcOrb != nil && m.SourceOrb == srcOrb {
			continue
		}
		vpath := oruby.NormalizeOrbPath(m.RelPath)
		if vpath == "" {
			continue
		}
		var flags uint8
		if i == 0 {
			flags = oruby.OrbFlagEntrypoint
			builder.SetEntrypoint(vpath)
		}
		if err := builder.AddEntry(vpath, oruby.OrbKindMrb, flags, 0644, []byte{0}); err != nil {
			return nil, err
		}
		if strings.HasPrefix(vpath, "lib/") {
			if err := builder.AddDir("lib", true); err != nil {
				return nil, err
			}
		}
	}
	builder.SetEntrypoint(modules[0].RelPath)
	return builder.Bytes()
}

func (g *CodeGen) emitRequireHooks(b *bytes.Buffer, modules []*ModuleUnit) {
	// ORB entries can all be resolved by the normal loader. It must own
	// both feature selection and circular-require tracking for the archive.
	runtimeLoadsOrb := modules[0].SourceOrb != nil

	b.WriteString(`type compiledModule struct {
	id string
	vpath string
	run func(*oruby.MrbState) (oruby.Value, error)
}

var compiledRegistry map[string]compiledModule
var compiledRuns []func(*oruby.MrbState) (oruby.Value, error)

func compiledFeatureSet(mrb *oruby.MrbState) oruby.Value {
	features := mrb.GetGV("$__ORUBY_COMPILED_FEATURES")
	if features.IsNil() {
		features = mrb.HashNew().Value()
		mrb.SetGV("$__ORUBY_COMPILED_FEATURES", features)
	}
	return features
}

func compiledBegin(mrb *oruby.MrbState, id string) {
	mrb.HashSet(compiledFeatureSet(mrb), mrb.AotStrNew(id), mrb.TrueValue())
	if mod, ok := compiledRegistry[id]; ok && mod.vpath != "" {
		vp := oruby.OrbVirtualRoot + "/0/" + mod.vpath
		mrb.HashSet(compiledFeatureSet(mrb), mrb.AotStrNew(vp), mrb.TrueValue())
	}
}

func compiledFinish(mrb *oruby.MrbState, id string, success bool) {
	features := compiledFeatureSet(mrb)
	key := mrb.AotStrNew(id)
	var vpathKey oruby.Value
	hasVpath := false
	if mod, ok := compiledRegistry[id]; ok && mod.vpath != "" {
		vp := oruby.OrbVirtualRoot + "/0/" + mod.vpath
		if vp != id {
			vpathKey = mrb.AotStrNew(vp)
			hasVpath = true
		}
	}
	if !success {
		mrb.HashDeleteKey(features, key)
		if hasVpath {
			mrb.HashDeleteKey(features, vpathKey)
		}
		return
	}
	mrb.FeatureAdd(id)
	loaded := mrb.GVGet(mrb.Intern("$LOADED_FEATURES"))
	if loaded.Type() == oruby.MrbTTArray {
		pushUnique := func(k oruby.Value) {
			ks := k.String()
			for i := 0; i < loaded.Len(); i++ {
				item := mrb.AryEntry(loaded, i)
				if item.Type() == oruby.MrbTTString && item.String() == ks {
					return
				}
			}
			mrb.AryPush(loaded, k)
		}
		pushUnique(key)
		if hasVpath {
			pushUnique(vpathKey)
		}
	}
}

	`)
	b.WriteString("func init() {\n")
	var entries bytes.Buffer
	seenKeys := make(map[string]bool)
	// one run function per module, shared by all the keys that name it
	runFns := make(map[string]string)
	addKey := func(key, id, vpath, fnName string) {
		if key == "" || seenKeys[key] {
			return
		}
		seenKeys[key] = true
		run, ok := runFns[fnName]
		if !ok {
			run = fmt.Sprintf("compiledRuns[%d]", len(runFns))
			runFns[fnName] = run
		}
		entries.WriteString(fmt.Sprintf("\t\t%q: compiledModule{id: %q, vpath: %q, run: %s},\n", key, id, vpath, run))
	}
	var evalEntries, erbEntries bytes.Buffer
	for _, mod := range modules {
		if mod.Eval != nil {
			if mod.Eval.ERB {
				fmt.Fprintf(&erbEntries, "\t\t%q: %s,\n", pure.AotERBKey(mod.Eval.Src, mod.Eval.File, mod.Eval.Line), g.qualFn(g.info[mod.Root].fn))
				continue
			}
			// a recorded eval: found by its source, not required
			fmt.Fprintf(&evalEntries, "\t\t0x%x: %s,\n", EvalKeyScoped(mod.Eval.Src, mod.Eval.File, mod.Eval.Line, mod.Eval.Scope), g.qualFn(g.info[mod.Root].fn))
			continue
		}
		id := mod.FilePath
		if id == "" {
			id = mod.RelPath
		}
		vpath := oruby.NormalizeOrbPath(filepath.ToSlash(mod.RelPath))
		addKey(id, id, vpath, g.info[mod.Root].fn)
		if !runtimeLoadsOrb {
			strong, _ := mod.KeyGroups()
			for _, key := range strong {
				addKey(key, id, vpath, g.info[mod.Root].fn)
			}
		}
	}
	// Bare-basename aliases ("socket" for shared/file/socket.rb) are not
	// registered: the require hook asks the registry before the runtime
	// loader, so such an alias would answer a `require "socket"` made by the
	// standard library (or any file not in the bundle) with an unrelated
	// bundled file. A file is named by its path keys and its load-path keys.
	fns := make([]string, len(runFns))
	for fn, run := range runFns {
		var k int
		fmt.Sscanf(run, "compiledRuns[%d]", &k)
		fns[k] = fn
	}
	b.WriteString("\tcompiledRuns = []func(*oruby.MrbState) (oruby.Value, error){\n")
	for _, fn := range fns {
		fmt.Fprintf(b, "\t\tfunc(mrb *oruby.MrbState) (oruby.Value, error) { return %s(mrb, mrb.TopSelf(), nil, mrb.NilValue(), mrb.AotTopCtx(), nil) },\n", g.qualFn(fn))
	}
	b.WriteString("\t}\n")
	b.WriteString("\tcompiledRegistry = map[string]compiledModule{\n")
	b.Write(entries.Bytes())
	b.WriteString("\t}\n}\n\n")
	if g.pure() {
		// the recorded string evals compiled in (oruby-compiler -evals)
		b.WriteString("// initCompiledEvals hands the compiled string evals to the runtime.\n")
		b.WriteString("func initCompiledEvals(mrb *oruby.MrbState) {\n")
		if evalEntries.Len() > 0 {
			b.WriteString("\tmrb.AotSetCompiledEvals(map[uint64]oruby.AotFunc{\n")
			b.Write(evalEntries.Bytes())
			b.WriteString("\t})\n")
		}
		if erbEntries.Len() > 0 {
			b.WriteString("\tmrb.AotSetCompiledERB(map[string]oruby.AotFunc{\n")
			b.Write(erbEntries.Bytes())
			b.WriteString("\t})\n")
		}
		b.WriteString("}\n\n")
	}

	// require_relative from bytecode reaches the Kernel hook without a
	// directory; on pure it resolves against the calling file (the cgo
	// runtime keeps its own resolution)
	hookDir := `""`
	if g.pure() {
		hookDir = `func() string {
				if kind == 1 {
					return mrb.AotCallerDir()
				}
				return ""
			}()`
	}
	b.WriteString(fmt.Sprintf(`// compiledFind resolves feature to a compiled module key
func compiledFind(mrb *oruby.MrbState, feature, dir string, relative bool) string {
	var candidates []string
	if relative || strings.HasPrefix(feature, "./") || strings.HasPrefix(feature, "../") {
		base := dir
		if base == "" {
			base = "."
		}
		p := feature
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, feature)
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		candidates = append(candidates, p, p+".rb", p+".mrb")
	}
	if !relative {
		if filepath.IsAbs(feature) {
			candidates = append(candidates, feature, feature+".rb", feature+".mrb")
		} else if abs, err := filepath.Abs(feature); err == nil {
			candidates = append(candidates, abs, abs+".rb", abs+".mrb")
		}
		clean := strings.TrimPrefix(feature, "./")
		candidates = append(candidates, clean, clean+".rb", clean+".mrb")
	}
	for _, c := range candidates {
		if _, ok := compiledRegistry[c]; ok {
			return c
		}
	}
	// the load path as the program has it now: a file of the bundle is found
	// through a directory the program added with $:.unshift or -I
	if !relative && !filepath.IsAbs(feature) && !strings.HasPrefix(feature, "./") && !strings.HasPrefix(feature, "../") {
		lp := mrb.GVGet(mrb.Intern("$LOAD_PATH"))
		if lp.Type() == oruby.MrbTTArray {
			for i, n := 0, mrb.AotAryLen(lp); i < n; i++ {
				dirv := mrb.AotAryRef(lp, i)
				if dirv.Type() != oruby.MrbTTString {
					continue
				}
				p := filepath.Join(dirv.String(), feature)
				for _, c := range []string{p, p + ".rb", p + ".mrb"} {
					if _, ok := compiledRegistry[c]; ok {
						return c
					}
				}
			}
		}
	}
	return ""
}

func compiledRun(mrb *oruby.MrbState, key string, once bool) (oruby.Value, error) {
	mod, ok := compiledRegistry[key]
	if !ok {
		return mrb.FalseValue(), nil
	}
	id := mod.id
	if once {
		features := compiledFeatureSet(mrb)
		featureKey := mrb.AotStrNew(id)
		if mrb.HashKeyP(features, featureKey) {
			return mrb.FalseValue(), nil
		}
		if mod.vpath != "" {
			vpKey := mrb.AotStrNew(oruby.OrbVirtualRoot + "/0/" + mod.vpath)
			if mrb.HashKeyP(features, vpKey) {
				return mrb.FalseValue(), nil
			}
		}
		compiledBegin(mrb, id)
	}
	_sc := mrb.AotScopePush(mrb.ObjectClass().Value(), true)
	_, err := mod.run(mrb)
	mrb.AotScopePop(_sc)
	if err != nil {
		if once {
			compiledFinish(mrb, id, false)
		}
		return mrb.NilValue(), err
	}
	if once {
		compiledFinish(mrb, id, true)
	}
	return mrb.TrueValue(), nil
}

// doCompiledRequire loads precompiled module, or falls back to runtime loader
func doCompiledRequire(mrb *oruby.MrbState, self, feature oruby.Value, dir string, kind int) (oruby.Value, error) {
	_t := mrb.AotPkg(aotPkgID)
	_ = _t
	if !%t && feature.Type() == oruby.MrbTTString {
		name := feature.String()
		// The regular loader decides whether a registered gem takes priority.
		// If it selects a newer bundled file, the virtual ORB runs its AOT callback.
		if kind != 0 || !mrb.GemAvailable(name) {
			if key := compiledFind(mrb, name, dir, kind == 1); key != "" {
				return compiledRun(mrb, key, kind != 2)
			}
		}
	}
	orig := %s
	switch kind {
	case 1:
		orig = %s
		if feature.Type() == oruby.MrbTTString && dir != "" && !filepath.IsAbs(feature.String()) {
			return mrb.AotCall1(self, self, %s, mrb.AotStrNew(filepath.Join(dir, feature.String())), true)
		}
	case 2:
		orig = %s
	}
	return mrb.AotCall1(self, self, orig, feature, true)
}

func initCompiledRequire(mrb *oruby.MrbState) {
	_t := mrb.AotPkg(aotPkgID)
	_ = _t
	if len(compiledOrbImage) > 0 {
		if orb, err := mrb.MountOrbBytes("<aot:orb>", compiledOrbImage); err == nil && orb != nil {
			for _, mod := range compiledRegistry {
				if mod.vpath != "" {
					orb.RegisterAotFunc(mod.vpath, mod.run)
				}
			}
		}
	}
	kernel := mrb.KernelModule().Value()
	for _, pair := range [][2]oruby.MrbSym{{%s, %s}, {%s, %s}, {%s, %s}} {
		mrb.AotCall(kernel, kernel, %s, []oruby.Value{mrb.AotSym(pair[1]), mrb.AotSym(pair[0])}, mrb.NilValue(), true, false)
		mrb.ExcClear()
	}
	hook := func(kind int) oruby.MrbFuncT {
		return func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			args, _ := mrb.AotArgs()
			if len(args) < 1 {
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			res, err := doCompiledRequire(mrb, self, args[0], %s, kind)
			if err != nil {
				return mrb.AotRaiseValue(err)
			}
			return res
		}
	}
	mrb.DefineModuleFunctionID(mrb.KernelModule(), %s, hook(0), mrb.ArgsAny())
	mrb.DefineModuleFunctionID(mrb.KernelModule(), %s, hook(1), mrb.ArgsAny())
	mrb.DefineModuleFunctionID(mrb.KernelModule(), %s, hook(2), mrb.ArgsAny())
}
`,
		runtimeLoadsOrb,
		g.internSym("__aot_orig_require"), g.internSym("__aot_orig_require_relative"), g.internSym("__aot_orig_require"), g.internSym("__aot_orig_load"),
		g.internSym("require"), g.internSym("__aot_orig_require"),
		g.internSym("require_relative"), g.internSym("__aot_orig_require_relative"),
		g.internSym("load"), g.internSym("__aot_orig_load"),
		g.internSym("alias_method"),
		hookDir,
		g.internSym("require"), g.internSym("require_relative"), g.internSym("load")))
}

func unitHasClosure(unit *IRepUnit) bool {
	for _, ins := range unit.Instructions {
		if ins.Op == OpBLOCK || ins.Op == OpLAMBDA {
			return true
		}
	}
	return false
}

func unitUsesUpvars(unit *IRepUnit) bool {
	for _, ins := range unit.Instructions {
		if ins.Op == OpGETUPVAR || ins.Op == OpSETUPVAR || ins.Op == OpBLOCK || ins.Op == OpLAMBDA {
			return true
		}
	}
	return false
}

func unitHasOpEnter(unit *IRepUnit) bool {
	for _, ins := range unit.Instructions {
		if ins.Op == OpENTER {
			return true
		}
	}
	return false
}

// unitFixedArity returns number of required args for methods taking only
// required positional arguments, or -1.
func unitFixedArity(unit *IRepUnit) int {
	if len(unit.Instructions) == 0 || unitUsesUpvars(unit) {
		return -1
	}
	first := unit.Instructions[0]
	if first.Op != OpENTER {
		if !unitHasOpEnter(unit) {
			return 0
		}
		return -1
	}
	req := int((first.A >> 18) & 0x1f)
	if first.A == uint32(req)<<18 && req >= 0 && req <= 6 {
		return req
	}
	return -1
}

// unitFixedArityBlockParam is unitFixedArity for a method of required
// parameters and an &blk parameter (aspec bit 0), -1 otherwise.
func unitFixedArityBlockParam(unit *IRepUnit) int {
	if len(unit.Instructions) == 0 || unitUsesUpvars(unit) {
		return -1
	}
	first := unit.Instructions[0]
	if first.Op != OpENTER {
		return -1
	}
	req := int((first.A >> 18) & 0x1f)
	if first.A == uint32(req)<<18|1 && req <= 6 {
		return req
	}
	return -1
}

func unitHasDebugCall(unit *IRepUnit) bool {
	for _, ins := range unit.Instructions {
		if isSendOp(ins.Op) && int(ins.B) < len(unit.Syms) {
			if unit.Syms[ins.B] == "debug" {
				return true
			}
		}
	}
	return false
}

func cmpOpStr(op Opcode) string {
	switch op {
	case OpLT:
		return "<"
	case OpLE:
		return "<="
	case OpGT:
		return ">"
	case OpGE:
		return ">="
	}
	return "=="
}

func cmpHelper(op Opcode) string {
	switch op {
	case OpLT:
		return "fastLt"
	case OpLE:
		return "fastLe"
	case OpGT:
		return "fastGt"
	case OpGE:
		return "fastGe"
	}
	return "fastEq"
}

// aspec helpers (OP_ENTER operand)
func aspecReq(a uint32) int   { return int((a >> 18) & 0x1f) }
func aspecOpt(a uint32) int   { return int((a >> 13) & 0x1f) }
func aspecRest(a uint32) int  { return int((a >> 12) & 0x1) }
func aspecPost(a uint32) int  { return int((a >> 7) & 0x1f) }
func aspecKey(a uint32) int   { return int((a >> 2) & 0x1f) }
func aspecKdict(a uint32) int { return int((a >> 1) & 0x1) }

// enterLayout returns positions of keyword dict (-1 if none) and block
// registers for unit's argument spec.
func enterLayout(u *IRepUnit) (kidx, bidx int) {
	for _, ins := range u.Instructions {
		if ins.Op == OpENTER {
			a := ins.A
			length := aspecReq(a) + aspecOpt(a) + aspecRest(a) + aspecPost(a)
			kd := 0
			if aspecKey(a) > 0 || aspecKdict(a) > 0 {
				kd = 1
			}
			if kd == 1 {
				return length + 1, length + 2
			}
			return -1, length + 1
		}
	}
	return -1, 1
}

// unitEmitter generates Go code of a single irep.
type unitEmitter struct {
	// kwShared: the next splat send's keyword Hash is the caller's own
	// (HASHCAT peephole, kwSrcForSend)
	kwShared bool
	// fwdSend: index of the one splat send a `def f(*r, **k, &b)` method
	// hands its arguments on to (forwardSend), -1 when none
	fwdSend             int
	g                   *CodeGen
	u                   *IRepUnit
	inf                 *unitInfo
	b                   bytes.Buffer
	nregs               int
	isERB               bool
	litArg              map[int]string  // SEND `<<` / `safe_append=` index -> pre-interned literal Value
	litStr              map[int]string  // SEND `safe_append=` index -> raw Go string literal
	skipIns             map[int]bool    // instructions folded into litArg
	litCat              map[int]string  // STRCAT index -> the literal its operand was (foldLiteralCat)
	targets             map[int]bool    // offsets which may get a label
	refs                map[string]bool // referenced labels
	stubs               map[string][]int
	stubIDs             []string
	unwind              bool // uses pending return/jump through ensure
	kidx                int
	bidx                int
	fixed               int // fixed arity (-1 if not)
	file                string
	mayReadMatchData    bool  // true if unit or nested blocks may read $~ / $1.. / last_match
	jmpuw               []int // JMPUW targets
	icCount             int
	icOwner             *unitEmitter
	inline              bool
	inlineSite          int
	inlineSiteSeq       int
	inlineResult        string
	inlineLoopLabel     string
	inlineNeedLoopLabel *bool
	inlineHasBreak      *bool
	inlineReadOnlyUp0   map[uint32]bool
	readOnlyUp0         map[uint32]bool
	envDepthShift       int
	loops               []bool // instruction index -> fast paths go in the open (openAt)
	hasFrame            bool
	lazyLine            int // lazy source frames: the line of the last line mark (-1: none on this path)
}

// lazyLineMark starts a Ruby line in lazy source frames: a comment that
// lazySourceTables turns, after formatting, into the function's table from
// Go line to Ruby line.
const lazyLineMark = "//oruby:line "

// frameLineW sets the current line of the unit's source frame.
func (e *unitEmitter) frameLineW(frameLine string, line int) {
	if e.g.lazyFrames() {
		if e.g.opts.MethodFrames {
			return // the method's first line only (the prologue's mark)
		}
		if line != e.lazyLine {
			e.w("\t%s%d\n", lazyLineMark, line)
			e.lazyLine = line
		}
		return
	}
	e.w("\tmrb.%s(_fp, %d)\n", frameLine, line)
}

func (e *unitEmitter) w(format string, args ...interface{}) {
	e.b.WriteString(fmt.Sprintf(format, args...))
}

func (e *unitEmitter) lbl(off int) string {
	l := fmt.Sprintf("L_%04d", off)
	if e.inline {
		l = fmt.Sprintf("IB%d_%04d", e.inlineSite, off)
	}
	e.refs[l] = true
	return l
}

func (e *unitEmitter) sym(name string) string { return e.g.internSym(name) }

func (e *unitEmitter) symAt(i uint32) string {
	if int(i) < len(e.u.Syms) {
		return e.u.Syms[i]
	}
	return ""
}

func coversNext(h CatchHandler, next int) bool {
	return next > h.Begin && next <= h.End
}

// handlers returns indices of catch handlers covering instruction, innermost first
func (e *unitEmitter) handlers(idx int) []int {
	next := e.u.Instructions[idx].Next
	var hs []int
	for i := len(e.u.Catch) - 1; i >= 0; i-- {
		if coversNext(e.u.Catch[i], next) {
			hs = append(hs, i)
		}
	}
	return hs
}

func (e *unitEmitter) ensures(idx int) []int {
	var res []int
	for _, h := range e.handlers(idx) {
		if e.u.Catch[h].Type == CatchEnsure {
			res = append(res, h)
		}
	}
	return res
}

// exc returns label to jump to when an exception is pending at instruction idx
func (e *unitEmitter) exc(idx int) string {
	if e.inline {
		l := fmt.Sprintf("IB%d_err", e.inlineSite)
		e.refs[l] = true
		return l
	}
	hs := e.handlers(idx)
	if len(hs) == 0 {
		e.refs["E_ret"] = true
		return "E_ret"
	}
	var parts []string
	for _, h := range hs {
		parts = append(parts, fmt.Sprint(h))
	}
	key := "X_" + strings.Join(parts, "_")
	if _, ok := e.stubs[key]; !ok {
		e.stubs[key] = hs
		e.stubIDs = append(e.stubIDs, key)
	}
	e.refs[key] = true
	return key
}

func (e *unitEmitter) chk(idx int) string {
	return fmt.Sprintf("if mrb.HasExc() { goto %s }", e.exc(idx))
}

func (e *unitEmitter) errChk(idx int) string {
	return fmt.Sprintf("if err != nil { goto %s }", e.exc(idx))
}

// requiredKw are the required keywords (no OP_KEY_P tests them) from
// instruction from on.
func (e *unitEmitter) requiredKw(from int) []string {
	tested := map[uint32]bool{}
	var syms []string
	for i, in := range e.u.Instructions {
		switch {
		case in.Op == OpKEY_P:
			tested[uint32(in.B)] = true
		case in.Op == OpKARG && !tested[uint32(in.B)] && i >= from:
			syms = append(syms, e.sym(e.symAt(uint32(in.B))))
		}
	}
	return syms
}

// noKeywords reports whether the method or block is declared with **nil
// (pure: cgo names the error itself).
func (e *unitEmitter) noKeywords() bool {
	if !e.g.pure() || len(e.u.Instructions) == 0 || e.u.Instructions[0].Op != OpENTER || aspecKdict(e.u.Instructions[0].A) == 0 {
		return false
	}
	_, params := methodSignature(e.u, true)
	return strings.Contains(params, "nokey:")
}

// kwChk is chk after an OP_KARG. On pure the error of a missing keyword names
// the other missing ones too.
func (e *unitEmitter) kwChk(idx int, pairs, hash string) string {
	if e.g.pure() {
		if syms := e.requiredKw(idx); len(syms) > 1 && e.u.Instructions[idx].Op == OpKARG && e.sym(e.symAt(uint32(e.u.Instructions[idx].B))) == syms[0] {
			return fmt.Sprintf("if mrb.HasExc() { mrb.AotMissingKw(%s, %s, []oruby.MrbSym{%s}); goto %s }", pairs, hash, strings.Join(syms, ", "), e.exc(idx))
		}
	}
	return e.chk(idx)
}

// enterChk is errChk after AotEnter. The error of a wrong count names the
// required keywords; on pure **nil refuses keywords first.
func (e *unitEmitter) enterChk(idx int) string {
	if e.strict() {
		if syms := e.requiredKw(0); len(syms) > 0 {
			return fmt.Sprintf("if err != nil { err = mrb.AotEnterKwErr(err, []oruby.MrbSym{%s}); goto %s }", strings.Join(syms, ", "), e.exc(idx))
		}
		if e.noKeywords() {
			return fmt.Sprintf("if err != nil { err = mrb.AotNoKwErr(err, args); goto %s }", e.exc(idx))
		}
	}
	return e.errChk(idx)
}

func (e *unitEmitter) backEdge(idx int) string {
	if e.inf.needEnv {
		return fmt.Sprintf("if mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { goto %s } }; ", e.exc(idx))
	}
	return fmt.Sprintf("if mrb.AotNeedBackEdge(_ai) { if mrb.AotProtectRegs(_ai, r[:]) { goto %s } }; ", e.exc(idx))
}

func (e *unitEmitter) jump(idx, from, to int) string {
	if to <= from {
		return e.backEdge(idx) + "goto " + e.lbl(to)
	}
	return "goto " + e.lbl(to)
}

func (e *unitEmitter) retStmt(expr string) string {
	if e.inf.needEnv && e.g.pure() {
		// the result may be a register of env: read it before the env is
		// released for reuse (AotEnvRelease)
		return fmt.Sprintf("{ _rv := %s; env.Done = true; mrb.AotEnvRelease(env); return _rv, nil }", expr)
	}
	if e.inf.needEnv {
		return fmt.Sprintf("env.Done = true; mrb.AotWB(env); return %s, nil", expr)
	}
	return fmt.Sprintf("return %s, nil", expr)
}

// ret emits return from instruction idx, running ensure clauses first
func (e *unitEmitter) ret(idx int, expr string) {
	if e.inline {
		if e.inlineResult != "" {
			e.w("\t%s = %s\n", e.inlineResult, expr)
		}
		if idx < len(e.u.Instructions)-1 {
			nxt := fmt.Sprintf("IB%d_next", e.inlineSite)
			e.refs[nxt] = true
			e.w("\tgoto %s\n", nxt)
		}
		return
	}
	if ens := e.ensures(idx); len(ens) > 0 {
		e.w("\t_uwk = 1; _uwv = %s; goto %s\n", expr, e.lbl(e.u.Catch[ens[0]].Target))
		return
	}
	e.w("\t%s\n", e.retStmt(expr))
}

func (e *unitEmitter) reg(i uint32) string { return fmt.Sprintf("r[%d]", i) }

func (e *unitEmitter) upEnv(depth int) string {
	if e.inline {
		s := "env"
		for i := 0; i < depth; i++ {
			s += ".Up"
		}
		return s
	}
	s := "up"
	for i := 0; i < depth; i++ {
		s += ".Up"
	}
	return s
}

func (e *unitEmitter) childFn(i uint16) string {
	if int(i) < len(e.u.Children) {
		return e.g.info[e.u.Children[i]].fn
	}
	return ""
}

// blockLit is the expression that makes the Proc of block or lambda literal
// child in a frame with env. On the pure runtime its signature is static
// data (emitUnit of the child writes it).
func (e *unitEmitter) blockLit(child *IRepUnit, lambda bool) string {
	inf := e.g.info[child]
	if e.g.pure() && lambda == (inf.kind == kindLambda) {
		if lambda {
			return fmt.Sprintf("mrb.AotLambdaLit(%s, self, cx, env, &%s_sig)", inf.fn, inf.fn)
		}
		return fmt.Sprintf("mrb.AotBlockLit(%s, self, cx, env, &%s_sig)", inf.fn, inf.fn)
	}
	return fmt.Sprintf("mrb.AotBlockSig(%s, self, cx, env, %v, %s)", inf.fn, lambda, signatureLiteral(child, lambda))
}

func unitMayReadMatchData(u *IRepUnit) bool {
	if u == nil {
		return false
	}
	for _, ins := range u.Instructions {
		switch ins.Op {
		case OpGETSV:
			return true
		case OpGETGV:
			if int(ins.B) < len(u.Syms) {
				s := u.Syms[ins.B]
				if s == "$~" || s == "$&" || s == "$`" || s == "$'" || s == "$+" || (len(s) >= 2 && s[0] == '$' && s[1] >= '1' && s[1] <= '9') {
					return true
				}
			}
		case OpSEND, OpSEND0, OpSSEND, OpSSEND0, OpSENDB, OpSSENDB:
			if int(ins.B) < len(u.Syms) {
				switch u.Syms[ins.B] {
				case "last_match", "binding", "eval", "instance_eval", "class_eval", "module_eval":
					return true
				}
			}
		}
	}
	for _, ch := range u.Children {
		if unitMayReadMatchData(ch) {
			return true
		}
	}
	return false
}

func unitNeedsShadowFrame(u *IRepUnit) bool {
	for _, ins := range u.Instructions {
		switch ins.Op {
		case OpSEND, OpSEND0, OpSENDB, OpSSEND, OpSSEND0, OpSSENDB, OpSUPER, OpBLKCALL, OpCLASS, OpMODULE, OpEXEC:
			return true
		}
	}
	return false
}

// emitOptEntries writes the entry points of a method with optional
// parameters and opens the function with its body, fn_fo: that one gets the
// argument count and every positional parameter, so the entries for a known
// count (fn_f0..fn_f2) and the variable-arity one only pass them on.
func (g *CodeGen) emitOptEntries(out *bytes.Buffer, fn, sig string, req, opt int) {
	call := func(n int, arg string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%s_fo(mrb, self, blk, cx, %d", fn, n)
		for i := 0; i < req+opt; i++ {
			if i < n {
				fmt.Fprintf(&b, ", "+arg, i)
			} else {
				b.WriteString(", _z")
			}
		}
		return b.String() + ")"
	}
	params := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, ", _a%d oruby.Value", i)
		}
		return b.String()
	}
	fmt.Fprintf(out, "func %s(%s) (oruby.Value, error) {\n\tvar _z oruby.Value\n\t_ = _z\n\tswitch len(args) {\n", fn, sig)
	for n := req; n <= req+opt; n++ {
		fmt.Fprintf(out, "\tcase %d:\n\t\treturn %s\n", n, call(n, "args[%d]"))
	}
	fmt.Fprintf(out, "\t}\n\treturn mrb.NilValue(), mrb.AotArgnumError(len(args), %d, %d)\n}\n\n", req, req+opt)
	for n := req; n <= req+opt && n <= 2; n++ {
		fmt.Fprintf(out, "func %s_f%d(mrb *oruby.MrbState, self oruby.Value, blk oruby.Value, cx *oruby.AotCtx%s) (oruby.Value, error) {\n", fn, n, params(n))
		if n < req+opt {
			out.WriteString("\tvar _z oruby.Value\n")
		}
		fmt.Fprintf(out, "\treturn %s\n}\n\n", call(n, "_a%d"))
	}
	fmt.Fprintf(out, "func %s_fo(mrb *oruby.MrbState, self oruby.Value, blk oruby.Value, cx *oruby.AotCtx, _argc int%s) (oruby.Value, error) {\n", fn, params(req+opt))
	out.WriteString("\t_t := mrb.AotPkg(aotPkgID)\n\t_ = _t\n\tvar up *oruby.AotEnv\n\t_ = up\n")
}

func (g *CodeGen) emitUnit(out *bytes.Buffer, unit *IRepUnit) error {
	if !g.pure() {
		return g.emitUnitCode(out, unit)
	}
	return g.emitPureUnit(out, unit)
}

func (g *CodeGen) emitUnitCode(out *bytes.Buffer, unit *IRepUnit) error {
	inf := g.info[unit]
	e := &unitEmitter{
		g:                g,
		u:                unit,
		inf:              inf,
		targets:          make(map[int]bool),
		refs:             make(map[string]bool),
		stubs:            make(map[string][]int),
		fixed:            -1,
		file:             inf.file,
		isERB:            strings.HasSuffix(inf.file, ".erb") && inf.kind == kindMethod && g.pure(),
		mayReadMatchData: unitMayReadMatchData(unit),
		hasFrame:         inf.file != "" && unitNeedsShadowFrame(unit) && (!g.pure() || g.opts.PureSourceFrames),
	}
	e.kidx, e.bidx = enterLayout(unit)
	if a, ok := g.compiledArity[inf.fn]; ok {
		e.fixed = a
	}
	// mruby may use operand registers at nregs (e.g. A+1 of OP_EQ), relying
	// on VM stack slack, so register files get some headroom
	e.nregs = unit.NRegs + 3
	if e.nregs < 4 {
		e.nregs = 4
	}
	if e.bidx >= e.nregs {
		e.nregs = e.bidx + 1
	}

	if e.isERB {
		e.w("\t_erbRaw, _erbBuf := mrb.AotErbRawBuf(self)\n\t_, _ = _erbRaw, _erbBuf\n")
	}
	for idx, ins := range unit.Instructions {
		if ins.IsJump() && ins.Target >= 0 {
			e.targets[ins.Target] = true
		}
		if ins.Op == OpENTER {
			o := aspecOpt(ins.A)
			for k := 0; k <= o && idx+1+k < len(unit.Instructions); k++ {
				e.targets[unit.Instructions[idx+1+k].Offset] = true
			}
		}
		if ins.Op == OpJMPUW {
			e.jmpuw = append(e.jmpuw, ins.Target)
		}
		if (ins.IsReturn() || ins.Op == OpJMPUW) && len(e.ensures(idx)) > 0 {
			e.unwind = true
		}
	}
	for _, h := range unit.Catch {
		e.targets[h.Target] = true
	}
	e.fwdSend = e.forwardSend()

	hasDebug := g.opts.Debug || unitHasDebugCall(unit)
	fn := inf.fn
	sig := "mrb *oruby.MrbState, self oruby.Value, args []oruby.Value, blk oruby.Value, cx *oruby.AotCtx, up *oruby.AotEnv"

	srcLabel := inf.method
	if inf.kind == kindTop {
		srcLabel = "<main>"
	}
	if e.hasFrame && g.pure() {
		// the file and label of its source frames, by id (AotSourcePushMeta)
		out.WriteString(fmt.Sprintf("var %s_src = oruby.AotSourceMeta(%q, %q)\n\n", fn, e.file, srcLabel))
	}
	if g.pure() && (inf.kind == kindBlock || inf.kind == kindLambda) {
		out.WriteString(fmt.Sprintf("var %s_sig = %s\n\n", fn, withNoDef(withCapture(signatureLiteral(unit, inf.kind == kindLambda), unit), unit)))
	}
	out.WriteString(fmt.Sprintf("// %s implements compiled irep %d (%s)\n", fn, unit.Index, kindName(inf.kind)))
	if e.fixed >= 0 {
		if plan := g.typedPlans[fn]; plan != nil {
			g.emitTypedSpecializedUnit(out, plan)
		}
		var callArgs []string
		for i := 0; i < e.fixed; i++ {
			callArgs = append(callArgs, fmt.Sprintf("args[%d]", i))
		}
		out.WriteString(fmt.Sprintf("func %s(%s) (oruby.Value, error) {\n", fn, sig))
		out.WriteString(fmt.Sprintf("\tif len(args) != %d {\n\t\treturn mrb.NilValue(), mrb.AotArgnumError(len(args), %d, %d)\n\t}\n", e.fixed, e.fixed, e.fixed))
		out.WriteString(fmt.Sprintf("\treturn %s_f%d(mrb, self, blk, cx%s)\n}\n\n", fn, e.fixed, prefixComma(callArgs)))

		var params []string
		for i := 0; i < e.fixed; i++ {
			params = append(params, fmt.Sprintf("_a%d oruby.Value", i+1))
		}
		out.WriteString(fmt.Sprintf("func %s_f%d(mrb *oruby.MrbState, self oruby.Value, blk oruby.Value, cx *oruby.AotCtx%s) (oruby.Value, error) {\n", fn, e.fixed, prefixComma(params)))
		out.WriteString("\t_t := mrb.AotPkg(aotPkgID)\n\t_ = _t\n")
		out.WriteString("\tvar args []oruby.Value\n\t_ = args\n\tvar up *oruby.AotEnv\n\t_ = up\n")
		if plan := g.typedPlans[fn]; plan != nil {
			g.emitTypedEntryGuard(out, plan)
		}
	} else if o, ok := g.optArity[fn]; ok {
		g.emitOptEntries(out, fn, sig, o[0], o[1])
	} else {
		// a method with blocks has no fixed-arity entry; when its blocks
		// inline into a typed function, that function is tried first
		plan := g.typedPlans[fn]
		if plan != nil {
			g.emitTypedSpecializedUnit(out, plan)
		}
		out.WriteString(fmt.Sprintf("func %s(%s) (oruby.Value, error) {\n", fn, sig))
		out.WriteString("\t_t := mrb.AotPkg(aotPkgID)\n\t_ = _t\n")
		if plan != nil {
			out.WriteString(fmt.Sprintf("\tif len(args) == %d {\n", len(plan.Params)))
			for i := range plan.Params {
				out.WriteString(fmt.Sprintf("\t\t_a%d := args[%d]\n", i+1, i))
			}
			g.emitTypedEntryGuard(out, plan)
			out.WriteString("\t}\n")
		}
	}

	// Prologue
	out.WriteString("\tvar err error\n\t_ = err\n")
	if e.hasFrame {
		firstLine := 1
		if len(unit.Instructions) > 0 && unit.Instructions[0].Line > 0 {
			firstLine = unit.Instructions[0].Line
		}
		if g.lazyFrames() {
			out.WriteString(fmt.Sprintf("\t%s%d\n", lazyLineMark, firstLine))
		} else if g.pure() {
			out.WriteString(fmt.Sprintf("\t_fp := mrb.AotSourcePushMeta(%s_src, %d)\n\tdefer mrb.AotSourcePop(_fp)\n", fn, firstLine))
		} else {
			btKind := 0
			btDepth := 0
			midExpr := "oruby.MrbSym(0)"
			switch inf.kind {
			case kindMethod:
				btKind = 1
				if inf.method != "" {
					midExpr = e.sym(inf.method)
				}
			case kindClass:
				btKind = 2
			case kindTop:
				btKind = 3
			case kindBlock, kindLambda:
				if inf.method != "" {
					btKind = 1
					midExpr = e.sym(inf.method)
					btDepth = inf.homeDepth
					if btDepth == 0 {
						btDepth = 1
					}
				}
			}
			out.WriteString(fmt.Sprintf("\t_fp := mrb.AotFramePush(cx, self, mrb.AotCFile(%q), %d, %s, %d, %d)\n\tdefer mrb.AotFramePop(_fp)\n",
				e.file, firstLine, midExpr, btDepth, btKind))
		}
	}
	if inf.needEnv {
		out.WriteString(fmt.Sprintf("\tenv := mrb.AotNewEnv(%d, up)\n\tr := env.R\n", e.nregs))
	} else {
		out.WriteString(fmt.Sprintf("\tvar r [%d]oruby.Value\n", e.nregs))
	}
	out.WriteString("\tr[0] = self\n")
	if g.pure() {
		out.WriteString(selfObjMark)
	}
	out.WriteString("\t_ai := mrb.GCArenaSave()\n\t_ = _ai\n")
	out.WriteString("\tvar _k int\n\t_ = _k\n")
	if e.fwdSend >= 0 {
		out.WriteString("\tvar _fargs []oruby.Value\n\tvar _fkw oruby.Value\n")
	}
	if e.readOnlyKw() {
		out.WriteString("\tvar _kwn int\n\t_ = _kwn\n")
	}
	if e.keywordPairs() {
		out.WriteString("\t_kwpairs := mrb.AotTakeKeywordPairs()\n\t_kwi := -1\n\t_, _ = _kwpairs, _kwi\n")
	}
	if e.unwind {
		out.WriteString("\tvar _uwk, _uwt int\n\tvar _uwv oruby.Value\n\t_, _, _ = _uwk, _uwt, _uwv\n")
		// each ensure keeps the return or jump it runs for while its body
		// runs (mruby keeps it in the EXCEPT register), so a rescue or
		// ensure nested in that body cannot lose or start it
		for _, a := range e.exceptRegs() {
			fmt.Fprintf(out, "\tvar _pk%[1]d, _pt%[1]d int\n\tvar _pv%[1]d oruby.Value\n\t_, _, _ = _pk%[1]d, _pt%[1]d, _pv%[1]d\n", a)
		}
	}
	if hasDebug {
		var quotedLocals []string
		for _, ln := range unit.Locals {
			quotedLocals = append(quotedLocals, fmt.Sprintf("%q", ln))
		}
		out.WriteString(fmt.Sprintf("\t_locals := []string{%s}\n\t_ = _locals\n", strings.Join(quotedLocals, ", ")))
	}
	if len(unit.Instructions) == 0 || unit.Instructions[0].Op != OpENTER {
		out.WriteString("\tr[1] = blk\n")
	}
	out.WriteString("\n")

	if err := e.emitBody(hasDebug); err != nil {
		return err
	}

	// Exception stubs
	for i := 0; i < len(e.stubIDs); i++ {
		key := e.stubIDs[i]
		e.w("%s:\n", key)
		if e.unwind {
			e.w("\t_uwk = 0\n")
		}
		done := false
		for _, h := range e.stubs[key] {
			ch := unit.Catch[h]
			if ch.Type == CatchEnsure {
				e.w("\tgoto %s\n", e.lbl(ch.Target))
				done = true
				break
			}
			e.w("\tif !mrb.AotExcIsUnwind() { goto %s }\n", e.lbl(ch.Target))
		}
		if !done {
			e.refs["E_ret"] = true
			e.w("\tgoto E_ret\n")
		}
	}
	if e.refs["E_ret"] {
		e.w("E_ret:\n")
		if inf.needEnv {
			e.w("\tenv.Done = true\n")
		}
		release := "mrb.AotWB(env)"
		if e.g.pure() {
			release = "mrb.AotEnvRelease(env)"
		}
		if inf.retHome {
			if inf.needEnv {
				e.w("\tif _v, _ok := mrb.AotCatchReturn(env); _ok { %s; return _v, nil }\n", release)
			}
		}
		if inf.needEnv {
			e.w("\t%s\n", release)
		}
		e.w("\treturn mrb.NilValue(), mrb.AotErr()\n")
	}

	// Drop labels which are never referenced, and a top-level return right
	// after a return or a goto with no label between: the bytecode's
	// own unreachable returns and the fall-off-the-end one, which go vet
	// reports as unreachable code
	body := e.b.String()
	var sb strings.Builder
	jumped := false
	for _, line := range strings.SplitAfter(body, "\n") {
		if strings.HasPrefix(line, "L_") && strings.HasSuffix(line, ":\n") {
			if !e.refs[strings.TrimSuffix(line, ":\n")] {
				continue
			}
		}
		ends := topLevelExit(line)
		// a goto stays: it may be its label's only use
		if jumped && ends && !strings.HasPrefix(line, "\tgoto ") {
			continue
		}
		if line != "\n" {
			jumped = ends
		}
		sb.WriteString(line)
	}
	out.WriteString(sb.String())
	out.WriteString("}\n\n")
	return nil
}

// topLevelExit reports whether line is a statement of the function's own
// block (one tab in) that leaves it: a return, a goto, or retStmt's
// "env.Done = true; ...; return x, nil".
func topLevelExit(line string) bool {
	if !strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "\t\t") || strings.Contains(line, "{") {
		return false
	}
	return strings.HasPrefix(line, "\treturn ") || strings.HasPrefix(line, "\tgoto ") ||
		strings.HasPrefix(line, "\tenv.Done = true; ") && strings.Contains(line, "; return ")
}

// definesInScope are the methods that define others with the default
// visibility of the class body they are called from.
var definesInScope = map[string]bool{
	"define_method": true, "attr": true, "attr_reader": true, "attr_writer": true, "attr_accessor": true,
}

func kindName(k unitKind) string {
	switch k {
	case kindMethod:
		return "method"
	case kindBlock:
		return "block"
	case kindLambda:
		return "lambda"
	case kindClass:
		return "class body"
	}
	return "top level"
}

func prefixComma(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return ", " + strings.Join(list, ", ")
}

func (e *unitEmitter) strict() bool {
	return e.inf.kind == kindMethod || e.inf.kind == kindLambda
}

// argRegs returns Go expressions for call arguments of SEND-like instruction
// at register a with c = n|(nk<<4). It returns positional args expression
// (a slice expression), list form when not splatted, keyword hash expression
// and the block register.
func (e *unitEmitter) callArgs(a uint32, c uint16) (list []string, splat string, kw string, blkReg uint32) {
	n := int(c & 0xf)
	nk := int((c >> 4) & 0xf)
	pos := uint32(n)
	if n == 15 {
		splat = fmt.Sprintf("mrb.AotAryValues(r[%d])", a+1)
		pos = 1
	} else {
		for i := 1; i <= n; i++ {
			list = append(list, fmt.Sprintf("r[%d]", a+uint32(i)))
		}
	}
	kwRegs := uint32(0)
	if nk == 15 {
		kw = fmt.Sprintf("r[%d]", a+pos+1)
		kwRegs = 1
	} else if nk > 0 {
		var kv []string
		for i := 0; i < nk; i++ {
			kv = append(kv, fmt.Sprintf("r[%d]", a+pos+1+uint32(2*i)), fmt.Sprintf("r[%d]", a+pos+2+uint32(2*i)))
		}
		if nk <= 4 {
			kw = fmt.Sprintf("mrb.AotHash%d(%s)", nk, strings.Join(kv, ", "))
		} else {
			kw = fmt.Sprintf("mrb.AotKwHash(%s)", strings.Join(kv, ", "))
		}
		kwRegs = uint32(2 * nk)
	}
	blkReg = a + pos + kwRegs + 1
	return
}

func (e *unitEmitter) argaryRegisters(operand uint16) string {
	if level := int(operand & 0xf); level > 0 {
		return e.upEnv(level-1) + ".R"
	}
	return "r[:]"
}

func (e *unitEmitter) emitBody(hasDebug bool) error {
	u := e.u
	g := e.g
	lastDebugLine := -1
	frameLine := "AotFrameLine"
	if g.pure() {
		frameLine = "AotSourceLine"
	}

	var intLoops map[int]*intLoop
	if !g.opts.Debug && !e.inline {
		intLoops = findIntLoops(u)
	}
	// the line the frame holds on the straight path here (-1: unknown); a
	// call on that line needs no AotSourceLine (calls do not change it)
	frameLineNow := -1
	if g.pure() && len(u.Instructions) > 0 && u.Instructions[0].Line > 0 {
		frameLineNow = u.Instructions[0].Line // AotSourcePushMeta's
	}
	// lazy source frames: a line mark costs nothing at run time, so every
	// instruction's line is marked (the line of a Go stack frame is that of
	// the mark before it in the text: a jump target needs its own)
	lazy := g.lazyFrames() && !g.opts.MethodFrames && e.hasFrame && !e.inline
	e.lazyLine = frameLineNow
	for idx := 0; idx < len(u.Instructions); idx++ {
		ins := u.Instructions[idx]
		if l := intLoops[idx]; l != nil && e.targets[ins.Offset] {
			e.emitIntLoop(l) // its typed form, tried before the generic loop below
		}
		if e.targets[ins.Offset] {
			frameLineNow = -1 // reached from elsewhere too
		}
		if e.targets[ins.Offset] {
			if e.inline {
				e.w("IB%d_%04d:\n", e.inlineSite, ins.Offset)
			} else {
				e.w("L_%04d:\n", ins.Offset)
			}
			e.lazyLine = -1
		}
		if lazy && ins.Line > 0 {
			e.frameLineW(frameLine, ins.Line)
		}
		if g.opts.Debug && ins.Line > 0 && ins.Op != OpENTER && (ins.Line != lastDebugLine || e.targets[ins.Offset]) {
			e.w("\tif mrb.LineDebug() {\n\t\tmrb.TriggerDebug(\"step\", %q, %d, self, nil, r[:], _locals)\n\t}\n", e.file, ins.Line)
			lastDebugLine = ins.Line
		}
		if e.hasFrame && !e.inline && ins.Line > 0 {
			switch ins.Op {
			case OpSEND, OpSEND0, OpSENDB, OpSSEND, OpSSEND0, OpSSENDB, OpSUPER, OpBLKCALL, OpCLASS, OpMODULE, OpEXEC:
				if !g.pure() || ins.Line != frameLineNow {
					e.frameLineW(frameLine, ins.Line)
					frameLineNow = ins.Line
				}
			}
		}

		// The SUPER argument registers are temporaries. Snapshot them
		// directly for the call instead of writing a Ruby Array to a register.
		if g.pure() && !g.opts.Debug && !e.inline && ins.Op == OpARGARY && idx+1 < len(u.Instructions) {
			nx := u.Instructions[idx+1]
			argc := uint16(15)
			if ins.B&0x10 != 0 {
				argc = 0xff
			}
			if nx.Op == OpSUPER && nx.A+1 == ins.A && int(ins.A) >= u.NLocals &&
				nx.B == argc && !e.targets[nx.Offset] {
				if e.hasFrame && nx.Line > 0 && (!g.pure() || nx.Line != frameLineNow) {
					e.frameLineW(frameLine, nx.Line)
					frameLineNow = nx.Line
				}
				e.superSelf(idx + 1)
				e.w("\tr[%d], err = mrb.AotSuperForwarded(self, cx, %s, %d)\n\t%s\n",
					nx.A, e.argaryRegisters(ins.B), ins.B, e.errChk(idx+1))
				idx++
				continue
			}
		}

		// Peephole: fused comparison + conditional branch
		if (ins.Op == OpEQ || ins.Op == OpLT || ins.Op == OpLE || ins.Op == OpGT || ins.Op == OpGE) && idx+1 < len(u.Instructions) {
			nx := u.Instructions[idx+1]
			if !e.targets[nx.Offset] && (nx.Op == OpJMPNOT || nx.Op == OpJMPIF) && nx.A == ins.A {
				a := ins.A
				op := cmpOpStr(ins.Op)
				jmp := e.jump(idx+1, nx.Offset, nx.Target)
				cond := "!_c"
				vcond := "!_v.Bool()"
				if nx.Op == OpJMPIF {
					cond = "_c"
					vcond = "_v.Bool()"
				}
				e.w("\tif %s {\n", g.intPair(a, a+1))
				e.w("\t\t_c := _x %s _y\n\t\tr[%d] = mrb.BoolValue(_c)\n\t\tif %s { %s }\n", op, a, cond, jmp)
				e.w("\t} else {\n\t\t_v := %s(mrb, r[%d], r[%d])\n\t\t%s\n\t\tr[%d] = _v\n\t\tif %s { %s }\n\t}\n",
					cmpHelper(ins.Op), a, a+1, e.chk(idx), a, vcond, jmp)
				idx++
				continue
			}
		}

		// Peephole: `[x, y].hash` (Rails' #hash methods) hashes the elements
		// without the Array while the site holds the builtin Array#hash,
		// as the VM's opArrayHash does
		if g.pure() && ins.Op == OpARRAY && ins.B > 0 && idx+1 < len(u.Instructions) {
			nx := u.Instructions[idx+1]
			if !e.targets[nx.Offset] && (nx.Op == OpSEND0 || nx.Op == OpSEND && nx.C == 0) && nx.A == ins.A && e.symAt(uint32(nx.B)) == "hash" {
				var list []string
				for i := 0; i < int(ins.B); i++ {
					list = append(list, e.reg(ins.A+uint32(i)))
				}
				icIdx := g.icCount
				g.icCount++
				e.w("\tif _hv, _ok := mrb.AotAryLitHash(&_ic_%d, %s); _ok {\n\t\tr[%d] = _hv\n\t} else {\n", icIdx, strings.Join(list, ", "), ins.A)
				e.w("\tr[%d] = mrb.AotAryNew(%s)\n", ins.A, strings.Join(list, ", "))
				if e.hasFrame && nx.Line > 0 {
					e.frameLineW(frameLine, nx.Line)
				}
				if err := e.emitIns(idx+1, nx); err != nil {
					return err
				}
				e.w("\t}\n")
				if e.hasFrame && nx.Line > 0 && nx.Line != frameLineNow {
					frameLineNow = -1 // written on one branch only
				}
				idx++
				continue
			}
		}

		// Peephole: BLOCK + SENDB for hot Array, Range, and Integer iteration loops.
		if !e.inline && ins.Op == OpBLOCK && idx+1 < len(u.Instructions) && int(ins.B) < len(u.Children) {
			nx := u.Instructions[idx+1]
			child := e.childFn(ins.B)
			if !e.targets[nx.Offset] && nx.Op == OpSENDB && !g.opts.Debug {
				// the iterating call's line (its block's frames sit above it)
				if e.hasFrame && nx.Line > 0 && (!g.pure() || nx.Line != frameLineNow) {
					e.frameLineW(frameLine, nx.Line)
					frameLineNow = nx.Line
				}
				if e.emitBlockLoopPeephole(idx, ins, nx, child) {
					idx++
					continue
				}
			}
			if !e.targets[nx.Offset] && isLambdaCall(u, idx) {
				e.w("\tr[%d] = %s\n", nx.A, e.blockLit(u.Children[ins.B], true))
				idx++
				continue
			}
		}

		if err := e.emitIns(idx, ins); err != nil {
			return err
		}
	}
	if !e.inline {
		// fall off the end (should not happen: ireps end with return)
		e.w("\t%s\n", e.retStmt("r[0]"))
	}
	return nil
}

func readOnlyLevel0Upvars(parent *IRepUnit) map[uint32]bool {
	written := make(map[uint32]bool)
	var walk func(u *IRepUnit, depth uint32)
	walk = func(u *IRepUnit, depth uint32) {
		for _, ins := range u.Instructions {
			if ins.Op == OpSETUPVAR && uint32(ins.C) == depth {
				written[uint32(ins.B)] = true
			}
		}
		for _, ch := range u.Children {
			walk(ch, depth+1)
		}
	}
	for _, ch := range parent.Children {
		walk(ch, 0)
	}
	ro := make(map[uint32]bool)
	for i := 0; i < parent.NRegs+3; i++ {
		if !written[uint32(i)] {
			ro[uint32(i)] = true
		}
	}
	return ro
}

func (e *unitEmitter) canInlineLoopBlock(child *IRepUnit, yieldArity int) (m1 int, hasEnter bool, ok bool) {
	inf := e.g.info[child]
	if e.g.opts.DebugFrames || inf == nil || inf.kind != kindBlock || inf.needEnv || len(child.Catch) > 0 || len(child.Instructions) == 0 || len(child.Instructions) > 64 || unitHasDebugCall(child) {
		return 0, false, false
	}
	start := 0
	if child.Instructions[0].Op == OpENTER {
		hasEnter = true
		start = 1
		a := child.Instructions[0].A
		m1 = aspecReq(a)
		if a != uint32(m1)<<18 || m1 > yieldArity {
			return 0, false, false
		}
	}
	for _, ins := range child.Instructions[start:] {
		switch ins.Op {
		case OpENTER, OpARGARY, OpBLKPUSH, OpSUPER, OpDEF, OpTDEF, OpSDEF,
			OpCLASS, OpMODULE, OpEXEC, OpBLOCK, OpLAMBDA, OpMETHOD, OpJMPUW, OpSTOP:
			return 0, false, false
		}
	}
	return m1, hasEnter, true
}

func (e *unitEmitter) emitInlinedBlock(site int, child *IRepUnit, m1 int, hasEnter bool, yieldArgs []string, resultVar string, loopLabel string, needLoopLabel, hasBreak *bool) {
	if e.readOnlyUp0 == nil {
		e.readOnlyUp0 = readOnlyLevel0Upvars(e.u)
	}
	icOwner := e.icOwner
	if icOwner == nil {
		icOwner = e
	}
	nregs := child.NRegs + 3
	if nregs < 4 {
		nregs = 4
	}
	if hasEnter && m1+2 > nregs {
		nregs = m1 + 2
	}
	ce := &unitEmitter{
		g:                   e.g,
		u:                   child,
		inf:                 e.g.info[child],
		targets:             make(map[int]bool),
		refs:                make(map[string]bool),
		stubs:               make(map[string][]int),
		fixed:               -1,
		file:                e.file,
		mayReadMatchData:    e.mayReadMatchData,
		icOwner:             icOwner,
		inline:              true,
		inlineSite:          site,
		inlineResult:        resultVar,
		inlineLoopLabel:     loopLabel,
		inlineNeedLoopLabel: needLoopLabel,
		inlineHasBreak:      hasBreak,
		inlineReadOnlyUp0:   e.readOnlyUp0,
		envDepthShift:       1,
	}
	for _, ins := range child.Instructions {
		if ins.IsJump() && ins.Target >= 0 {
			ce.targets[ins.Target] = true
		}
	}
	_ = ce.emitBody(false)

	lblPrefix := fmt.Sprintf("IB%d_", site)
	var sb strings.Builder
	for _, line := range strings.SplitAfter(ce.b.String(), "\n") {
		if strings.HasPrefix(line, lblPrefix) && strings.HasSuffix(line, ":\n") {
			if !ce.refs[strings.TrimSuffix(line, ":\n")] {
				continue
			}
		}
		sb.WriteString(line)
	}

	e.w("\t\t\t{\n\t\t\t\tvar r [%d]oruby.Value\n\t\t\t\tr[0] = self\n", nregs)
	for i := 0; i < m1 && i < len(yieldArgs); i++ {
		e.w("\t\t\t\tr[%d] = %s\n", i+1, yieldArgs[i])
	}
	for i := m1; i < len(yieldArgs); i++ {
		e.w("\t\t\t\t_ = %s\n", yieldArgs[i])
	}
	if hasEnter {
		e.w("\t\t\t\tr[%d] = mrb.NilValue()\n", m1+1)
	} else {
		e.w("\t\t\t\tr[1] = mrb.NilValue()\n")
	}
	e.b.WriteString(sb.String())
	errLbl := fmt.Sprintf("IB%d_err", site)
	nextLbl := fmt.Sprintf("IB%d_next", site)
	if ce.refs[errLbl] {
		*needLoopLabel = true
		e.w("\t\t\t\tgoto %s\n", nextLbl)
		e.w("%s:\n\t\t\t\tif err == nil { err = mrb.AotErr() }\n\t\t\t\tbreak %s\n", errLbl, loopLabel)
		e.w("%s:\n\t\t\t\t_ = r[0]\n", nextLbl)
	} else if ce.refs[nextLbl] {
		e.w("%s:\n\t\t\t\t_ = r[0]\n", nextLbl)
	}
	e.w("\t\t\t}\n")
}

// emitPushReserve emits, for the pure runtime, a capacity reservation before
// a loop of count iterations (a Go int64 expression, after the statements
// pre) whose block pushes onto an Array in a local of this method exactly
// once each time: one `x << v` or `x.push(v)` on an outer variable, with no
// jump, break or other push in the block, and the variable not assigned in
// it. Go grows a slice by about 1.25x once it is large, so a big Array filled
// one push at a time would be copied into fresh memory many times. The
// reservation changes no behavior (it only sets capacity).
func (e *unitEmitter) emitPushReserve(child *IRepUnit, pre []string, count string) {
	if !e.g.pure() || e.inline || !e.inf.needEnv {
		return
	}
	upOf := map[uint32]int{} // register -> outer variable it holds (GETUPVAR, level 0)
	slot := -1
	pushes := 0
	written := map[int]bool{}
	for _, ins := range child.Instructions {
		switch {
		case ins.IsJump(), ins.Op == OpBREAK, ins.Op == OpRETURN_BLK:
			return
		case ins.Op == OpGETUPVAR:
			if ins.C == 0 {
				upOf[ins.A] = int(ins.B)
			} else {
				delete(upOf, ins.A)
			}
			continue
		case ins.Op == OpSETUPVAR:
			if ins.C == 0 {
				written[int(ins.B)] = true
			}
		case ins.Op == OpSEND || ins.Op == OpSSEND:
			name := ""
			if int(ins.B) < len(child.Syms) {
				name = child.Syms[ins.B]
			}
			if name == "<<" || name == "push" {
				pushes++
				if u, ok := upOf[ins.A]; ok && ins.Op == OpSEND && ins.C == 1 {
					slot = u
				}
			}
		}
		// any other instruction writing a register ends what it held
		delete(upOf, ins.A)
	}
	if pushes != 1 || slot < 0 || written[slot] {
		return
	}
	for _, p := range pre {
		e.w("\t\t%s\n", p)
	}
	e.w("\t\tmrb.AotAryReserve(env.R[%d], %s)\n", slot, count)
}

func (e *unitEmitter) emitBlockLoopPeephole(idx int, ins, nx Instruction, child string) bool {
	u := e.u
	symName := e.symAt(uint32(nx.B))
	argc := int(nx.C)
	if nx.A+uint32(argc)+1 != ins.A {
		return false
	}
	childUnit := u.Children[ins.B]

	finishFallback := func(fallbackArgs string, inlined bool) {
		symVar := e.sym(symName)
		e.w("\t} else {\n")
		if inlined {
			e.w("\t\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\t\tr[%d] = %s\n", ins.A, e.blockLit(childUnit, false))
		e.w("\t\tr[%d], err = mrb.AotCall(self, r[%d], %s, %s, r[%d], false, false)\n", nx.A, nx.A, symVar, fallbackArgs, ins.A)
		if inlined {
			e.w("\t\tenv.AotBlockCallEnd(%d)\n", ins.B)
			e.w("\t\tif err != nil {\n\t\t\tif _v, _ok := mrb.AotCatchBreak(env, %d); _ok { r[%d] = _v; err = nil }\n\t\t}\n", ins.B, nx.A)
		}
		e.w("\t}\n")
		if inlined {
			e.w("\tif err != nil { goto %s }\n", e.exc(idx+1))
		} else {
			e.w("\tenv.AotBlockCallEnd(%d)\n", ins.B)
			e.w("\tif err != nil {\n\t\tif _v, _ok := mrb.AotCatchBreak(env, %d); _ok { r[%d] = _v; err = nil } else { goto %s }\n\t}\n", ins.B, nx.A, e.exc(idx+1))
		}
	}

	wrapInlinedLoop := func(emitFn func(site int, loopLabel string, needLabel, hasBreak *bool)) bool {
		site := e.inlineSiteSeq
		e.inlineSiteSeq++
		loopLabel := fmt.Sprintf("L_loop_%d", site)
		needLabel := false
		hasBreak := false
		saved := e.b
		e.b = bytes.Buffer{}
		emitFn(site, loopLabel, &needLabel, &hasBreak)
		loopCode := e.b.Bytes()
		e.b = saved
		if hasBreak {
			e.w("\t\tvar _broke bool\n\t\tvar _breakVal oruby.Value\n")
		}
		if needLabel {
			e.w("\t%s:\n", loopLabel)
		}
		e.b.Write(loopCode)
		return hasBreak
	}

	emitTypedSetup := func(tb *typedBlockLoop, site int, extraPre []string, extraConds []string) {
		for _, p := range extraPre {
			e.w("\t\t%s\n", p)
		}
		for i, acc := range tb.pureAccessors {
			e.w("\t\t_ap%d, _aok%d := mrb.AotResolvePureAccessor(env.R[%d], %s)\n", i, i, acc.upSlot, e.sym(acc.sym))
		}
		conds := []string{"mrb.AotIntCanRun()"}
		conds = append(conds, extraConds...)
		for _, u := range tb.intUpvars {
			conds = append(conds, fmt.Sprintf("env.R[%d].Type() == oruby.MrbTTInteger", u))
		}
		for i := range tb.pureAccessors {
			conds = append(conds, fmt.Sprintf("_aok%d", i))
		}
		e.w("\t\tif %s {\n", strings.Join(conds, " && "))
		for _, u := range tb.intUpvars {
			e.w("\t\t\t_uv%d := aotInt(env.R[%d])\n\t\t\t_ = _uv%d\n", u, u, u)
		}
		for _, u := range tb.writtenUpvars {
			e.w("\t\t\tvar _snap%d int64\n", u)
		}
	}

	emitTypedFlush := func(tb *typedBlockLoop, prefix string) {
		for _, u := range tb.writtenUpvars {
			e.w("\t\t\tenv.R[%d] = mrb.AotIntValue(%s%d)\n", u, prefix, u)
		}
	}

	switch {
	case argc == 0 && symName == "each":
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 1, bkUnknown)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif mrb.AotCoreOK(oruby.AotCoreAryEach, r[%d]) {\n", nx.A)
		e.w("\t\t_recv := r[%d]\n", nx.A)
		e.emitPushReserve(childUnit, nil, "int64(mrb.AotAryLen(_recv))")
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := 0\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site, []string{"_src, _sok := mrb.AotArySlice(_recv)"}, []string{"_sok"})
				e.w("\t\t\tfor _i := 0; _i < len(_src); _i++ {\n")
				e.w("\t\t\t\tif mrb.AotHookPending() || _src[_i].Type() != oruby.MrbTTInteger { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				e.emitTypedBlockBody(tb, site, []string{"aotInt(_src[_i])"}, "", deoptLbl)
				e.w("\t\t\t}\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					e.w("\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
				e.w("\t\t}\n")
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					e.w("\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
			}
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t_ea[0] = mrb.AotAryRef(_recv, _i)\n")
			e.w("\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n\t\t}\n", child)
		}
		e.w("\t} else if _beg, _end, _excl, _rok := mrb.AotRangeIntBounds(r[%d]); _rok && mrb.AotCoreOK(oruby.AotCoreRangeEach, r[%d]) {\n", nx.A, nx.A)
		e.emitPushReserve(childUnit, []string{"_rn := _end - _beg", "if !_excl { _rn++ }"}, "_rn")
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := _beg\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site, nil, nil)
				e.w("\t\t\tfor _i := _beg; ; _i++ {\n")
				e.w("\t\t\t\tif _excl { if _i >= _end { break } } else { if _i > _end { break } }\n")
				e.w("\t\t\t\tif mrb.AotHookPending() { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				e.emitTypedBlockBody(tb, site, []string{"_i"}, "", deoptLbl)
				e.w("\t\t\t\tif !_excl && _i == _end { break }\n\t\t\t}\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; ; _i++ {\n")
					e.w("\t\t\tif _excl { if _i >= _end { break } } else { if _i > _end { break } }\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					e.w("\t\t\t_y0 := mrb.AotIntValue(_i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					e.w("\t\t\tif !_excl && _i == _end { break }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
				e.w("\t\t}\n")
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _beg; ; _i++ {\n")
					e.w("\t\t\tif _excl { if _i >= _end { break } } else { if _i > _end { break } }\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					e.w("\t\t\t_y0 := mrb.AotIntValue(_i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					e.w("\t\t\tif !_excl && _i == _end { break }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
			}
			finishFallback("nil", true)
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := _beg; ; _i++ {\n")
			e.w("\t\t\tif _excl { if _i >= _end { break } } else { if _i > _end { break } }\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t_ea[0] = mrb.AotIntValue(_i)\n")
			e.w("\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n", child)
			e.w("\t\t\tif !_excl && _i == _end { break }\n\t\t}\n")
			finishFallback("nil", false)
		}
		return true

	case argc == 0 && (symName == "map" || symName == "collect"):
		slot := "oruby.AotCoreAryMap"
		if symName == "collect" {
			slot = "oruby.AotCoreAryCollect"
		}
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 1, bkInt64)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif mrb.AotCoreOK(%s, r[%d]) {\n", slot, nx.A)
		e.w("\t\t_recv := r[%d]\n\t\t_res := mrb.AotAryNewCapa(mrb.AotAryLen(_recv))\n\t\tvar _bv oruby.Value\n", nx.A)
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := 0\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site,
					[]string{"_src, _sok := mrb.AotArySlice(_recv)", "_dst, _dok := mrb.AotAryCapaSlice(_res)"},
					[]string{"_sok", "_dok", "len(_dst) >= len(_src)"})
				e.w("\t\t\tvar _bvI int64\n")
				e.w("\t\t\tfor _i := 0; _i < len(_src); _i++ {\n")
				e.w("\t\t\t\tif mrb.AotHookPending() || _src[_i].Type() != oruby.MrbTTInteger { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				e.emitTypedBlockBody(tb, site, []string{"aotInt(_src[_i])"}, "_bvI", deoptLbl)
				e.w("\t\t\t\t_dst[_i] = mrb.AotIntValue(_bvI)\n\t\t\t}\n")
				e.w("\t\t\tmrb.AotArySetLen(_res, len(_src))\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n", deoptLbl)
				e.w("\t\t\t\tmrb.AotArySetLen(_res, _ti)\n")
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_res) }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "_bv", loopLabel, nl, hb)
					e.w("\t\t\tmrb.AotAryPushFast(_res, _bv)\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil { if _broke { r[%d] = _breakVal } else { r[%d] = _res } }\n", nx.A, nx.A)
				} else {
					e.w("\t\tif err == nil { r[%d] = _res }\n", nx.A)
				}
				e.w("\t\t} else {\n\t\t\tr[%d] = _res\n\t\t}\n", nx.A)
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_res) }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "_bv", loopLabel, nl, hb)
					e.w("\t\t\tmrb.AotAryPushFast(_res, _bv)\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil { if _broke { r[%d] = _breakVal } else { r[%d] = _res } }\n", nx.A, nx.A)
				} else {
					e.w("\t\tif err == nil { r[%d] = _res }\n", nx.A)
				}
			}
			finishFallback("nil", true)
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_res) }\n")
			e.w("\t\t\t_ea[0] = mrb.AotAryRef(_recv, _i)\n")
			e.w("\t\t\tif _bv, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n", child)
			e.w("\t\t\tmrb.AotAryPushFast(_res, _bv)\n\t\t}\n")
			e.w("\t\tif err == nil { r[%d] = _res }\n", nx.A)
			finishFallback("nil", false)
		}
		return true

	case argc == 0 && symName == "select":
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 1, bkBool)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif mrb.AotCoreOK(oruby.AotCoreArySelect, r[%d]) {\n", nx.A)
		e.w("\t\t_recv := r[%d]\n\t\t_res := mrb.AotAryNewCapa(0)\n\t\tvar _bv oruby.Value\n", nx.A)
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := 0\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site, []string{"_src, _sok := mrb.AotArySlice(_recv)"}, []string{"_sok"})
				e.w("\t\t\tvar _bvB bool\n")
				e.w("\t\t\tfor _i := 0; _i < len(_src); _i++ {\n")
				e.w("\t\t\t\tif mrb.AotHookPending() || _src[_i].Type() != oruby.MrbTTInteger { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				e.emitTypedBlockBody(tb, site, []string{"aotInt(_src[_i])"}, "_bvB", deoptLbl)
				e.w("\t\t\t\tif _bvB { mrb.AotAryPushFast(_res, _src[_i]) }\n\t\t\t}\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_res) }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "_bv", loopLabel, nl, hb)
					e.w("\t\t\tif _bv.Bool() { mrb.AotAryPushFast(_res, _y0) }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil { if _broke { r[%d] = _breakVal } else { r[%d] = _res } }\n", nx.A, nx.A)
				} else {
					e.w("\t\tif err == nil { r[%d] = _res }\n", nx.A)
				}
				e.w("\t\t} else {\n\t\t\tr[%d] = _res\n\t\t}\n", nx.A)
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_res) }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "_bv", loopLabel, nl, hb)
					e.w("\t\t\tif _bv.Bool() { mrb.AotAryPushFast(_res, _y0) }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil { if _broke { r[%d] = _breakVal } else { r[%d] = _res } }\n", nx.A, nx.A)
				} else {
					e.w("\t\tif err == nil { r[%d] = _res }\n", nx.A)
				}
			}
			finishFallback("nil", true)
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_res) }\n")
			e.w("\t\t\t_ea[0] = mrb.AotAryRef(_recv, _i)\n")
			e.w("\t\t\tif _bv, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n", child)
			e.w("\t\t\tif _bv.Bool() {\n\t\t\t\tmrb.AotAryPushFast(_res, _ea[0])\n\t\t\t}\n\t\t}\n")
			e.w("\t\tif err == nil { r[%d] = _res }\n", nx.A)
			finishFallback("nil", false)
		}
		return true

	case argc == 0 && symName == "each_with_index":
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 2)
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif mrb.AotCoreOK(oruby.AotCoreAryEachWithIndex, r[%d]) {\n", nx.A)
		e.w("\t\t_recv := r[%d]\n", nx.A)
		if canInline {
			hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
				e.w("\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
				e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
				e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n\t\t\t_y1 := oruby.AotFixnum(int64(_i))\n")
				e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0", "_y1"}, "", loopLabel, nl, hb)
				e.w("\t\t}\n")
			})
			if hasBreak {
				e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
			}
			finishFallback("nil", true)
		} else {
			e.w("\t\tvar _ea [2]oruby.Value\n\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t_ea[0] = mrb.AotAryRef(_recv, _i)\n\t\t\t_ea[1] = oruby.AotFixnum(int64(_i))\n")
			e.w("\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n\t\t}\n", child)
			finishFallback("nil", false)
		}
		return true

	case argc == 0 && symName == "sum":
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 1, bkInt64)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif mrb.AotCoreOK(oruby.AotCoreArySum, r[%d]) {\n", nx.A)
		e.w("\t\t_recv := r[%d]\n\t\t_acc := oruby.AotFixnum(0)\n\t\tvar _bv oruby.Value\n", nx.A)
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := 0\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site, []string{"_src, _sok := mrb.AotArySlice(_recv)"}, []string{"_sok"})
				e.w("\t\t\tvar _accI int64\n\t\t\tvar _bvI int64\n")
				e.w("\t\t\tfor _i := 0; _i < len(_src); _i++ {\n")
				e.w("\t\t\t\tif mrb.AotHookPending() || _src[_i].Type() != oruby.MrbTTInteger { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				e.emitTypedBlockBody(tb, site, []string{"aotInt(_src[_i])"}, "_bvI", deoptLbl)
				e.w("\t\t\t\tif _zI, _zok := aotIntAdd64(_accI, _bvI); _zok { _accI = _zI } else {\n")
				e.w("\t\t\t\t\t_acc = fastAdd(mrb, mrb.AotIntValue(_accI), mrb.AotIntValue(_bvI))\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t\t\tif mrb.HasExc() { err = mrb.AotErr(); _typedDone = true } else { _ti = _i + 1 }\n")
				e.w("\t\t\t\t\tgoto %s_skip_snap\n\t\t\t\t}\n", deoptLbl)
				e.w("\t\t\t}\n")
				e.w("\t\t\t_acc = mrb.AotIntValue(_accI)\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n\t\t\t\t_acc = mrb.AotIntValue(_accI)\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t%s_skip_snap:\n\t\t}\n", deoptLbl)
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "_bv", loopLabel, nl, hb)
					e.w("\t\t\tif _z, _ok := aotAddII(mrb, _acc, _bv); _ok { _acc = _z } else { _acc = fastAdd(mrb, _acc, _bv); if mrb.HasExc() { err = mrb.AotErr(); break } }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil { if _broke { r[%d] = _breakVal } else { r[%d] = _acc } }\n", nx.A, nx.A)
				} else {
					e.w("\t\tif err == nil { r[%d] = _acc }\n", nx.A)
				}
				e.w("\t\t} else if err == nil {\n\t\t\tr[%d] = _acc\n\t\t}\n", nx.A)
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
					e.w("\t\t\t_y0 := mrb.AotAryRef(_recv, _i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "_bv", loopLabel, nl, hb)
					e.w("\t\t\tif _z, _ok := aotAddII(mrb, _acc, _bv); _ok { _acc = _z } else { _acc = fastAdd(mrb, _acc, _bv); if mrb.HasExc() { err = mrb.AotErr(); break } }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil { if _broke { r[%d] = _breakVal } else { r[%d] = _acc } }\n", nx.A, nx.A)
				} else {
					e.w("\t\tif err == nil { r[%d] = _acc }\n", nx.A)
				}
			}
			finishFallback("nil", true)
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
			e.w("\t\t\t_ea[0] = mrb.AotAryRef(_recv, _i)\n")
			e.w("\t\t\tif _bv, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n", child)
			e.w("\t\t\tif _z, _ok := aotAddII(mrb, _acc, _bv); _ok { _acc = _z } else { _acc = fastAdd(mrb, _acc, _bv); if mrb.HasExc() { err = mrb.AotErr(); break } }\n\t\t}\n")
			e.w("\t\tif err == nil { r[%d] = _acc }\n", nx.A)
			finishFallback("nil", false)
		}
		return true

	case (argc == 0 || argc == 1) && (symName == "inject" || symName == "reduce"):
		slot := "oruby.AotCoreAryInject"
		if symName == "reduce" {
			slot = "oruby.AotCoreAryReduce"
		}
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 2)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 2, bkInt64)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif mrb.AotCoreOK(%s, r[%d]) {\n", slot, nx.A)
		e.w("\t\t_recv := r[%d]\n", nx.A)
		if canInline {
			emitTypedInject := func(startIdx int) {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := %d\n\t\t_typedDone := false\n", startIdx)
				emitTypedSetup(tb, site, []string{"_src, _sok := mrb.AotArySlice(_recv)"}, []string{"_sok", "_acc.Type() == oruby.MrbTTInteger"})
				e.w("\t\t\t_accI := aotInt(_acc)\n")
				e.w("\t\t\tfor _i := %d; _i < len(_src); _i++ {\n", startIdx)
				e.w("\t\t\t\tif mrb.AotHookPending() || _src[_i].Type() != oruby.MrbTTInteger { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				e.emitTypedBlockBody(tb, site, []string{"_accI", "aotInt(_src[_i])"}, "_accI", deoptLbl)
				e.w("\t\t\t}\n")
				e.w("\t\t\t_acc = mrb.AotIntValue(_accI)\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n\t\t\t\t_acc = mrb.AotIntValue(_accI)\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
			}
			if argc == 0 {
				e.w("\t\t_acc := mrb.NilValue()\n\t\tif mrb.AotAryLen(_recv) > 0 {\n\t\t\t_acc = mrb.AotAryRef(_recv, 0)\n")
				if tb != nil {
					emitTypedInject(1)
					hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
						e.w("\t\t\tfor _i := _ti; _i < mrb.AotAryLen(_recv); _i++ {\n")
						e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
						e.w("\t\t\t\t_y0, _y1 := _acc, mrb.AotAryRef(_recv, _i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0", "_y1"}, "_acc", loopLabel, nl, hb)
						e.w("\t\t\t}\n")
					})
					if hasBreak {
						e.w("\t\t\tif err == nil && _broke { _acc = _breakVal }\n")
					}
					e.w("\t\t}\n")
				} else {
					hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
						e.w("\t\t\tfor _i := 1; _i < mrb.AotAryLen(_recv); _i++ {\n")
						e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
						e.w("\t\t\t\t_y0, _y1 := _acc, mrb.AotAryRef(_recv, _i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0", "_y1"}, "_acc", loopLabel, nl, hb)
						e.w("\t\t\t}\n")
					})
					if hasBreak {
						e.w("\t\t\tif err == nil && _broke { _acc = _breakVal }\n")
					}
				}
				e.w("\t\t}\n")
			} else {
				e.w("\t\t_acc := r[%d]\n", nx.A+1)
				if tb != nil {
					emitTypedInject(0)
					hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
						e.w("\t\tfor _i := _ti; _i < mrb.AotAryLen(_recv); _i++ {\n")
						e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
						e.w("\t\t\t_y0, _y1 := _acc, mrb.AotAryRef(_recv, _i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0", "_y1"}, "_acc", loopLabel, nl, hb)
						e.w("\t\t}\n")
					})
					if hasBreak {
						e.w("\t\tif err == nil && _broke { _acc = _breakVal }\n")
					}
					e.w("\t\t}\n")
				} else {
					hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
						e.w("\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n")
						e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
						e.w("\t\t\t_y0, _y1 := _acc, mrb.AotAryRef(_recv, _i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0", "_y1"}, "_acc", loopLabel, nl, hb)
						e.w("\t\t}\n")
					})
					if hasBreak {
						e.w("\t\tif err == nil && _broke { _acc = _breakVal }\n")
					}
				}
			}
			e.w("\t\tif err == nil { r[%d] = _acc }\n", nx.A)
			if argc == 0 {
				finishFallback("nil", true)
			} else {
				finishFallback(fmt.Sprintf("[]oruby.Value{r[%d]}", nx.A+1), true)
			}
		} else {
			e.w("\t\tvar _ea [2]oruby.Value\n")
			if argc == 0 {
				e.w("\t\t_acc := mrb.NilValue()\n\t\tif mrb.AotAryLen(_recv) > 0 {\n\t\t\t_acc = mrb.AotAryRef(_recv, 0)\n")
				e.w("\t\t\tfor _i := 1; _i < mrb.AotAryLen(_recv); _i++ {\n")
			} else {
				e.w("\t\t_acc := r[%d]\n\t\t{\n\t\t\tfor _i := 0; _i < mrb.AotAryLen(_recv); _i++ {\n", nx.A+1)
			}
			e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break }; mrb.AotKeep(_acc) }\n")
			e.w("\t\t\t\t_ea[0] = _acc\n\t\t\t\t_ea[1] = mrb.AotAryRef(_recv, _i)\n")
			e.w("\t\t\t\tif _acc, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\t\tbreak\n\t\t\t\t}\n\t\t\t}\n\t\t}\n", child)
			e.w("\t\tif err == nil { r[%d] = _acc }\n", nx.A)
			if argc == 0 {
				finishFallback("nil", false)
			} else {
				finishFallback(fmt.Sprintf("[]oruby.Value{r[%d]}", nx.A+1), false)
			}
		}
		return true

	case argc == 0 && symName == "times":
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 1, bkUnknown)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif r[%d].Type() == oruby.MrbTTInteger && mrb.AotCoreOK(oruby.AotCoreIntTimes, r[%d]) {\n", nx.A, nx.A)
		e.w("\t\t_n := aotInt(r[%d])\n", nx.A)
		e.emitPushReserve(childUnit, nil, "_n")
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := int64(0)\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site, nil, nil)
				e.w("\t\t\tfor _i := int64(0); _i < _n; _i++ {\n")
				e.w("\t\t\t\tif mrb.AotHookPending() { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				if tb.m1 > 0 {
					e.emitTypedBlockBody(tb, site, []string{"_i"}, "", deoptLbl)
				} else {
					e.emitTypedBlockBody(tb, site, nil, "", deoptLbl)
				}
				e.w("\t\t\t}\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; _i < _n; _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					if m1 > 0 {
						e.w("\t\t\t_y0 := mrb.AotIntValue(_i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					} else {
						e.emitInlinedBlock(site, childUnit, 0, hasEnter, nil, "", loopLabel, nl, hb)
					}
					e.w("\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
				e.w("\t\t}\n")
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := int64(0); _i < _n; _i++ {\n")
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					if m1 > 0 {
						e.w("\t\t\t_y0 := mrb.AotIntValue(_i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					} else {
						e.emitInlinedBlock(site, childUnit, 0, hasEnter, nil, "", loopLabel, nl, hb)
					}
					e.w("\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
			}
			finishFallback("nil", true)
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := int64(0); _i < _n; _i++ {\n")
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t_ea[0] = mrb.AotIntValue(_i)\n")
			e.w("\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n\t\t}\n", child)
			finishFallback("nil", false)
		}
		return true

	case argc == 1 && (symName == "upto" || symName == "downto"):
		slot := "oruby.AotCoreIntUpto"
		cmp, inc := "<=", "_i++"
		if symName == "downto" {
			slot = "oruby.AotCoreIntDownto"
			cmp, inc = ">=", "_i--"
		}
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		var tb *typedBlockLoop
		if canInline {
			tb = e.analyzeTypedBlockLoop(childUnit, 1, bkUnknown)
		}
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		e.w("\tif r[%d].Type() == oruby.MrbTTInteger && r[%d].Type() == oruby.MrbTTInteger && mrb.AotCoreOK(%s, r[%d]) {\n", nx.A, nx.A+1, slot, nx.A)
		e.w("\t\t_beg, _lim := aotInt(r[%d]), aotInt(r[%d])\n", nx.A, nx.A+1)
		if symName == "upto" {
			e.emitPushReserve(childUnit, nil, "_lim - _beg + 1")
		} else {
			e.emitPushReserve(childUnit, nil, "_beg - _lim + 1")
		}
		if canInline {
			if tb != nil {
				site := e.inlineSiteSeq
				e.inlineSiteSeq++
				deoptLbl := fmt.Sprintf("TB_deopt_%d", site)
				e.w("\t\t_ti := _beg\n\t\t_typedDone := false\n")
				emitTypedSetup(tb, site, nil, nil)
				e.w("\t\t\tfor _i := _beg; _i %s _lim; %s {\n", cmp, inc)
				e.w("\t\t\t\tif mrb.AotHookPending() { _ti = _i; goto %s }\n", deoptLbl)
				for _, u := range tb.writtenUpvars {
					e.w("\t\t\t\t_snap%d = _uv%d\n", u, u)
				}
				if tb.m1 > 0 {
					e.emitTypedBlockBody(tb, site, []string{"_i"}, "", deoptLbl)
				} else {
					e.emitTypedBlockBody(tb, site, nil, "", deoptLbl)
				}
				e.w("\t\t\t\tif _i == _lim { break }\n\t\t\t}\n")
				emitTypedFlush(tb, "_uv")
				e.w("\t\t\t_typedDone = true\n")
				e.w("\t\t%s:\n\t\t\tif !_typedDone {\n", deoptLbl)
				emitTypedFlush(tb, "_snap")
				e.w("\t\t\t}\n\t\t}\n")
				e.w("\t\tif !_typedDone {\n")
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _ti; _i %s _lim; %s {\n", cmp, inc)
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					if m1 > 0 {
						e.w("\t\t\t_y0 := mrb.AotIntValue(_i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					} else {
						e.emitInlinedBlock(site, childUnit, 0, hasEnter, nil, "", loopLabel, nl, hb)
					}
					e.w("\t\t\tif _i == _lim { break }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
				e.w("\t\t}\n")
			} else {
				hasBreak := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
					e.w("\t\tfor _i := _beg; _i %s _lim; %s {\n", cmp, inc)
					e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
					if m1 > 0 {
						e.w("\t\t\t_y0 := mrb.AotIntValue(_i)\n")
						e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
					} else {
						e.emitInlinedBlock(site, childUnit, 0, hasEnter, nil, "", loopLabel, nl, hb)
					}
					e.w("\t\t\tif _i == _lim { break }\n\t\t}\n")
				})
				if hasBreak {
					e.w("\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
				}
			}
			finishFallback(fmt.Sprintf("[]oruby.Value{r[%d]}", nx.A+1), true)
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tfor _i := _beg; _i %s _lim; %s {\n", cmp, inc)
			e.w("\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t_ea[0] = mrb.AotIntValue(_i)\n")
			e.w("\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\tbreak\n\t\t\t}\n", child)
			e.w("\t\t\tif _i == _lim { break }\n\t\t}\n")
			finishFallback(fmt.Sprintf("[]oruby.Value{r[%d]}", nx.A+1), false)
		}
		return true

	case (argc == 1 || argc == 2) && symName == "step":
		m1, hasEnter, canInline := e.canInlineLoopBlock(childUnit, 1)
		if !canInline {
			e.w("\tenv.AotBlockCallBegin(%d)\n", ins.B)
		}
		if argc == 1 {
			e.w("\tif r[%d].Type() == oruby.MrbTTInteger && r[%d].Type() == oruby.MrbTTInteger && mrb.AotCoreOK(oruby.AotCoreIntStep, r[%d]) {\n", nx.A, nx.A+1, nx.A)
			e.w("\t\t_beg, _lim, _step := aotInt(r[%d]), aotInt(r[%d]), int64(1)\n", nx.A, nx.A+1)
		} else {
			e.w("\tif r[%d].Type() == oruby.MrbTTInteger && r[%d].Type() == oruby.MrbTTInteger && r[%d].Type() == oruby.MrbTTInteger && aotInt(r[%d]) != 0 && mrb.AotCoreOK(oruby.AotCoreIntStep, r[%d]) {\n", nx.A, nx.A+1, nx.A+2, nx.A+2, nx.A)
			e.w("\t\t_beg, _lim, _step := aotInt(r[%d]), aotInt(r[%d]), aotInt(r[%d])\n", nx.A, nx.A+1, nx.A+2)
		}
		if canInline {
			e.w("\t\tif _step > 0 {\n")
			hasBreakPos := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
				e.w("\t\t\tfor _i := _beg; _i <= _lim; {\n")
				e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
				if m1 > 0 {
					e.w("\t\t\t\t_y0 := mrb.AotIntValue(_i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
				} else {
					e.emitInlinedBlock(site, childUnit, 0, hasEnter, nil, "", loopLabel, nl, hb)
				}
				e.w("\t\t\t\tif _i > (1<<63-1)-_step { break }\n\t\t\t\t_i += _step\n\t\t\t}\n")
			})
			if hasBreakPos {
				e.w("\t\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
			}
			e.w("\t\t} else {\n")
			hasBreakNeg := wrapInlinedLoop(func(site int, loopLabel string, nl, hb *bool) {
				e.w("\t\t\tfor _i := _beg; _i >= _lim; {\n")
				e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
				if m1 > 0 {
					e.w("\t\t\t\t_y0 := mrb.AotIntValue(_i)\n")
					e.emitInlinedBlock(site, childUnit, m1, hasEnter, []string{"_y0"}, "", loopLabel, nl, hb)
				} else {
					e.emitInlinedBlock(site, childUnit, 0, hasEnter, nil, "", loopLabel, nl, hb)
				}
				e.w("\t\t\t\tif _i < (-1<<63)-_step { break }\n\t\t\t\t_i += _step\n\t\t\t}\n")
			})
			if hasBreakNeg {
				e.w("\t\t\tif err == nil && _broke { r[%d] = _breakVal }\n", nx.A)
			}
			e.w("\t\t}\n")
			if argc == 1 {
				finishFallback(fmt.Sprintf("[]oruby.Value{r[%d]}", nx.A+1), true)
			} else {
				finishFallback(fmt.Sprintf("[]oruby.Value{r[%d], r[%d]}", nx.A+1, nx.A+2), true)
			}
		} else {
			e.w("\t\tvar _ea [1]oruby.Value\n\t\tif _step > 0 {\n\t\t\tfor _i := _beg; _i <= _lim; {\n")
			e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t\t_ea[0] = mrb.AotIntValue(_i)\n")
			e.w("\t\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\t\tbreak\n\t\t\t\t}\n", child)
			e.w("\t\t\t\tif _i > (1<<63-1)-_step { break }\n\t\t\t\t_i += _step\n\t\t\t}\n")
			e.w("\t\t} else {\n\t\t\tfor _i := _beg; _i >= _lim; {\n")
			e.w("\t\t\t\tif mrb.AotNeedBackEdge(_ai) { if mrb.AotBackEdge(_ai, env) { err = mrb.AotErr(); break } }\n")
			e.w("\t\t\t\t_ea[0] = mrb.AotIntValue(_i)\n")
			e.w("\t\t\t\tif _, err = %s(mrb, self, _ea[:], mrb.NilValue(), cx, env); err != nil {\n\t\t\t\t\tbreak\n\t\t\t\t}\n", child)
			e.w("\t\t\t\tif _i < (-1<<63)-_step { break }\n\t\t\t\t_i += _step\n\t\t\t}\n\t\t}\n")
			if argc == 1 {
				finishFallback(fmt.Sprintf("[]oruby.Value{r[%d]}", nx.A+1), false)
			} else {
				finishFallback(fmt.Sprintf("[]oruby.Value{r[%d], r[%d]}", nx.A+1, nx.A+2), false)
			}
		}
		return true
	}
	return false
}

// foldLiteralAppend recognizes `recv << "literal"`: STRING into the argument
// register (and its chilled marker), then the SEND of `<<` with that register as
// its only argument. The literal is only read by the append, so a core String
// receiver takes the bytes of the literal prototype and no copy is made; the
// copy happens in aotOpConcatLit when the receiver is anything else (it may
// keep its argument). An argument register is a temporary: nothing reads it
// after the call.
func (e *unitEmitter) foldLiteralAppend(idx int, ins Instruction, proto, rawStr string) bool {
	insns := e.u.Instructions
	j := idx + 1
	skip := -1
	if j < len(insns) && insns[j].Op == OpDEBUG && insns[j].A == ins.A && insns[j].B == oruby.AotChilledLiteralTag && insns[j].C <= 1 {
		if e.targets[insns[j].Offset] {
			return false
		}
		skip = j
		j++
	}
	skipFreeze := -1
	if e.g.pure() && j < len(insns) && !e.targets[insns[j].Offset] {
		fz := insns[j]
		if fz.Op == OpSEND0 && fz.A == ins.A && int(fz.B) < len(e.u.Syms) {
			fs := e.u.Syms[fz.B]
			if fs == "freeze" || fs == "-@" {
				skipFreeze = j
				j++
			}
		}
	}
	if j >= len(insns) || e.targets[insns[j].Offset] {
		return false
	}
	send := insns[j]
	if send.Op != OpSEND || send.A+1 != ins.A || send.C != 1 || int(send.B) >= len(e.u.Syms) {
		return false
	}
	sym := e.u.Syms[send.B]
	if sym != "<<" && !(e.g.pure() && (sym == "safe_append=" || sym == "safe_concat")) {
		return false
	}
	if skipFreeze >= 0 && sym == "<<" {
		return false
	}
	if e.litArg == nil {
		e.litArg = map[int]string{}
		e.litStr = map[int]string{}
		e.skipIns = map[int]bool{}
	}
	e.litArg[j] = proto
	e.litStr[j] = rawStr
	if skip >= 0 {
		e.skipIns[skip] = true
	}
	if skipFreeze >= 0 {
		e.skipIns[skipFreeze] = true
	}
	return true
}

// foldLiteralCat recognizes the literal piece of an interpolation: STRING
// into R[a+1] (and its chilled marker), then STRCAT R[a]. R[a+1] is scratch
// above the expression once STRCAT consumes it (as foldLiteralAppend
// relies on for a SEND's argument), so on the pure runtime the STRCAT
// appends the shared literal's bytes and no String is made for it.
func (e *unitEmitter) foldLiteralCat(idx int, ins Instruction, proto string) bool {
	if !e.g.pure() || ins.A == 0 {
		return false
	}
	insns := e.u.Instructions
	j := idx + 1
	skip := -1
	if j < len(insns) && insns[j].Op == OpDEBUG && insns[j].A == ins.A && insns[j].B == oruby.AotChilledLiteralTag && insns[j].C <= 1 {
		if e.targets[insns[j].Offset] {
			return false
		}
		skip = j
		j++
	}
	if j >= len(insns) || e.targets[insns[j].Offset] || insns[j].Op != OpSTRCAT || insns[j].A+1 != ins.A {
		return false
	}
	if e.litCat == nil {
		e.litCat = map[int]string{}
	}
	if e.skipIns == nil {
		e.skipIns = map[int]bool{}
	}
	e.litCat[j] = proto
	if skip >= 0 {
		e.skipIns[skip] = true
	}
	return true
}

// foldFrozenLiteral recognizes a frozen literal, "lit".-@ (prism.go's
// frozen_string_literal rewrite): STRING, its chilled marker, then SEND0 of
// -@ on the same register. On the pure runtime it becomes one
// AotFStringLiteral call: the state's frozen String for the literal while
// String#-@ is the builtin (as the interpreter's opFString), else a copy
// sent -@.
func (e *unitEmitter) foldFrozenLiteral(idx int, ins Instruction, proto string) bool {
	if !e.g.pure() {
		return false
	}
	insns := e.u.Instructions
	j := idx + 1
	skip := -1
	if j < len(insns) && insns[j].Op == OpDEBUG && insns[j].A == ins.A && insns[j].B == oruby.AotChilledLiteralTag && insns[j].C <= 1 {
		if e.targets[insns[j].Offset] {
			return false
		}
		skip = j
		j++
	}
	if j >= len(insns) || e.targets[insns[j].Offset] {
		return false
	}
	send := insns[j]
	if send.Op != OpSEND0 || send.A != ins.A || int(send.B) >= len(e.u.Syms) || e.u.Syms[send.B] != "-@" {
		return false
	}
	if e.skipIns == nil {
		e.skipIns = map[int]bool{}
	}
	if skip >= 0 {
		e.skipIns[skip] = true
	}
	e.skipIns[j] = true
	e.w("\tr[%d], err = mrb.AotFStringLiteral(self, %s, %s)\n\t%s\n", ins.A, proto, e.sym("-@"), e.errChk(j))
	return true
}

func (e *unitEmitter) emitIns(idx int, ins Instruction) error {
	if e.skipIns[idx] {
		return nil // folded into the instruction before it
	}
	u := e.u
	g := e.g
	a := ins.A
	switch ins.Op {
	case OpNOP:

	case OpDEBUG:
		// oruby's mrbc tags a chilled string literal (AotChilledLiteralTag);
		// a compiled app is a Go app and does not chill: the literal is a
		// plain mutable String (no deprecation warning on mutation). The
		// tag still marks literal sequences for the folds above.

	case OpENTER:
		e.emitEnter(idx, ins)

	case OpMOVE:
		e.w("\tr[%d] = r[%d]\n", a, ins.B)

	case OpLOADL:
		if int(ins.B) < len(u.Pool) {
			switch v := u.Pool[ins.B].(type) {
			case string:
				e.w("\tr[%d] = mrb.AotStrDup(%s)\n", a, g.internStr(v))
			case int32:
				e.w("\tr[%d] = mrb.FixnumValue(%d)\n", a, v)
			case int64:
				e.w("\tr[%d] = mrb.FixnumValue(%d)\n", a, v)
			case float64:
				e.w("\tr[%d] = mrb.FloatValue(oruby.AotF64(0x%x)) // %v\n", a, math.Float64bits(v), v)
			case oruby.IrepBigInt:
				e.w("\tr[%d] = mrb.AotBigInt(%q, %d)\n", a, v.Digits, v.Base)
			default:
				e.w("\tr[%d] = mrb.NilValue()\n", a)
			}
		}

	case OpSTRING:
		strVal := ""
		if int(ins.B) < len(u.Pool) {
			if s, ok := u.Pool[ins.B].(string); ok {
				strVal = s
			}
		}
		if e.foldLiteralAppend(idx, ins, g.internStr(strVal), strVal) || e.foldFrozenLiteral(idx, ins, g.internStr(strVal)) ||
			e.foldLiteralFreeze(idx, ins, g.internStr(strVal)) ||
			e.foldLiteralCat(idx, ins, g.internStr(strVal)) {
			break
		}
		e.w("\tr[%d] = mrb.AotStrDup(%s)\n", a, g.internStr(strVal))

	case OpSTRCAT:
		if lit, ok := e.litCat[idx]; ok {
			// a literal piece of an interpolation: its bytes are appended
			// from the shared literal, no String made for it
			e.w("\tif !mrb.AotStrConcatInPlace(r[%d], %s) {\n\t\tmrb.AotOp(oruby.AotOpStrCat, r[%d], mrb.AotStrDup(%s), mrb.NilValue(), 0)\n\t\t%s\n\t}\n", a, lit, a, lit, e.chk(idx))
			break
		}
		e.w("\tif r[%d].Type() != oruby.MrbTTString || !aotStrCat(mrb, r[%d], r[%d]) {\n\t\tmrb.AotOp(oruby.AotOpStrCat, r[%d], r[%d], mrb.NilValue(), 0)\n\t\t%s\n\t}\n", a, a, a+1, a, a+1, e.chk(idx))

	case OpSYMBOL:
		symName := ""
		if int(ins.B) < len(u.Pool) {
			if s, ok := u.Pool[ins.B].(string); ok {
				symName = s
			}
		}
		e.w("\tr[%d] = mrb.SymbolValue(%s)\n", a, e.sym(symName))

	case OpINTERN:
		e.w("\tr[%d] = mrb.AotOp(oruby.AotOpIntern, r[%d], mrb.NilValue(), mrb.NilValue(), 0)\n\t%s\n", a, a, e.chk(idx))

	case OpLOADI8:
		e.w("\tr[%d] = mrb.FixnumValue(%d)\n", a, ins.B)
	case OpLOADINEG:
		e.w("\tr[%d] = mrb.FixnumValue(-%d)\n", a, ins.B)
	case OpLOADI__1:
		e.w("\tr[%d] = mrb.FixnumValue(-1)\n", a)
	case OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
		e.w("\tr[%d] = mrb.FixnumValue(%d)\n", a, int(ins.Op-OpLOADI_0))
	case OpLOADI16:
		e.w("\tr[%d] = mrb.FixnumValue(%d)\n", a, int16(ins.B))
	case OpLOADI32:
		e.w("\tr[%d] = mrb.FixnumValue(%d)\n", a, int32(uint32(ins.B)<<16|uint32(ins.C)))
	case OpLOADSYM:
		e.w("\tr[%d] = mrb.SymbolValue(%s)\n", a, e.sym(e.symAt(uint32(ins.B))))
	case OpLOADNIL:
		e.w("\tr[%d] = mrb.NilValue()\n", a)
	case OpLOADSELF:
		e.w("\tr[%d] = self\n", a)
	case OpLOADTRUE:
		e.w("\tr[%d] = mrb.TrueValue()\n", a)
	case OpLOADFALSE:
		e.w("\tr[%d] = mrb.FalseValue()\n", a)

	case OpADD, OpSUB, OpMUL, OpDIV:
		ii := map[Opcode]string{OpADD: "aotAddII", OpSUB: "aotSubII", OpMUL: "aotMulII", OpDIV: "aotDivII"}[ins.Op]
		slow := map[Opcode]string{OpADD: "fastAdd", OpSUB: "fastSub", OpMUL: "fastMul", OpDIV: "fastDiv"}[ins.Op]
		if e.compact(idx) && ins.Op != OpDIV {
			e.w("\tr[%d] = %s(mrb, r[%d], r[%d])\n\t%s\n", a, slow, a, a+1, e.chk(idx))
			break
		}
		if fix := map[Opcode]string{OpADD: "AotAddFix", OpSUB: "AotSubFix", OpMUL: "AotMulFix"}[ins.Op]; g.pure() && fix != "" {
			e.w("\tif _z, _ok := oruby.%s(r[%d], r[%d]); _ok && !mrb.AotIntOpsRedefined() {\n\t\tr[%d] = _z\n\t} else {\n\t\tr[%d] = %s(mrb, r[%d], r[%d])\n\t\t%s\n\t}\n",
				fix, a, a+1, a, a, slow, a, a+1, e.chk(idx))
			break
		}
		if op64 := map[Opcode]string{OpADD: "aotIntAdd64", OpSUB: "aotIntSub64", OpMUL: "aotIntMul64"}[ins.Op]; op64 != "" {
			// Integer operands and no overflow in the open (aotCmpII, the 64-bit op and
			// aotSetInt are all small enough to be inlined); everything else, bignums
			// and other types included, is the generic helper
			e.w("	{\n\t\t_done := false\n\t\tif _x, _y, _ok := aotCmpII(mrb, r[%d], r[%d]); _ok {\n\t\t\tif _z, _o := %s(_x, _y); _o {\n\t\t\t\tr[%d] = aotSetInt(mrb, _z)\n\t\t\t\t_done = true\n\t\t\t}\n\t\t}\n\t\tif !_done {\n\t\t\tr[%d] = %s(mrb, r[%d], r[%d])\n\t\t\t%s\n\t\t}\n\t}\n",
				a, a+1, op64, a, a, slow, a, a+1, e.chk(idx))
			break
		}
		e.w("\tif _z, _ok := %s(mrb, r[%d], r[%d]); _ok {\n\t\tr[%d] = _z\n\t} else {\n\t\tr[%d] = %s(mrb, r[%d], r[%d])\n\t\t%s\n\t}\n",
			ii, a, a+1, a, a, slow, a, a+1, e.chk(idx))

	case OpADDI, OpSUBI, OpADDILV, OpSUBILV:
		imm := int(ins.B)
		if ins.Op == OpADDILV || ins.Op == OpSUBILV {
			imm = int(ins.C)
		}
		op64, slow := "aotIntAdd64", "fastAdd"
		if ins.Op == OpSUBI || ins.Op == OpSUBILV {
			op64, slow = "aotIntSub64", "fastSub"
		}
		if e.compact(idx) {
			e.w("\tr[%d] = %s(mrb, r[%d], mrb.FixnumValue(%d))\n\t%s\n", a, slow, a, imm, e.chk(idx))
			break
		}
		if g.pure() {
			fix := map[string]string{"aotIntAdd64": "AotAddFix", "aotIntSub64": "AotSubFix"}[op64]
			e.w("\tif _z, _ok := oruby.%s(r[%d], %d); _ok && !mrb.AotIntOpsRedefined() {\n\t\tr[%d] = _z\n\t} else {\n\t\tr[%d] = %s(mrb, r[%d], mrb.FixnumValue(%d))\n\t\t%s\n\t}\n",
				fix, a, imm<<1|1, a, a, slow, a, imm, e.chk(idx))
			break
		}
		e.w("\t{\n\t\t_done := false\n\t\tif _x := r[%d]; _x.Type() == oruby.MrbTTInteger && !mrb.AotIntOpsRedefined() {\n\t\t\tif _z, _o := %s(aotInt(_x), %d); _o {\n\t\t\t\tr[%d] = aotSetInt(mrb, _z)\n\t\t\t\t_done = true\n\t\t\t}\n\t\t}\n\t\tif !_done {\n\t\t\tr[%d] = %s(mrb, r[%d], mrb.FixnumValue(%d))\n\t\t\t%s\n\t\t}\n\t}\n",
			a, op64, imm, a, a, slow, a, imm, e.chk(idx))

	case OpEQ, OpLT, OpLE, OpGT, OpGE:
		e.w("\tif %s {\n\t\tr[%d] = mrb.BoolValue(_x %s _y)\n\t} else {\n\t\tr[%d] = %s(mrb, r[%d], r[%d])\n\t\t%s\n\t}\n",
			g.intPair(a, a+1), a, cmpOpStr(ins.Op), a, cmpHelper(ins.Op), a, a+1, e.chk(idx))

	case OpJMP:
		e.w("\t%s\n", e.jump(idx, ins.Offset, ins.Target))
	case OpJMPIF:
		e.w("\tif r[%d].Bool() { %s }\n", a, e.jump(idx, ins.Offset, ins.Target))
	case OpJMPNOT:
		e.w("\tif !r[%d].Bool() { %s }\n", a, e.jump(idx, ins.Offset, ins.Target))
	case OpJMPNIL:
		e.w("\tif r[%d].AotIsNil() { %s }\n", a, e.jump(idx, ins.Offset, ins.Target))

	case OpJMPUW:
		ens := e.ensures(idx)
		if len(ens) > 0 {
			h := u.Catch[ens[0]]
			if ins.Target < h.Begin || ins.Target > h.End {
				e.w("\t_uwk = 2; _uwt = %d; goto %s\n", ins.Target, e.lbl(h.Target))
				break
			}
		}
		e.w("\t%s\n", e.jump(idx, ins.Offset, ins.Target))

	case OpRETURN:
		e.ret(idx, e.reg(a))
	case OpRETURN_BLK:
		if e.inf.kind == kindBlock && e.inf.home != nil {
			home := e.upEnv(e.inf.homeDepth - 1)
			e.w("\terr = mrb.AotReturn(r[%d], %s)\n\tgoto %s\n", a, home, e.exc(idx))
		} else {
			e.ret(idx, e.reg(a))
		}
	case OpBREAK:
		if e.inline {
			*e.inlineNeedLoopLabel = true
			*e.inlineHasBreak = true
			e.w("\t_breakVal = r[%d]\n\t_broke = true\n\tbreak %s\n", a, e.inlineLoopLabel)
		} else if e.inf.kind == kindBlock && e.inf.parent != nil {
			e.w("\terr = mrb.AotBreak(r[%d], up, %d)\n\tgoto %s\n", a, e.inf.childIdx, e.exc(idx))
		} else {
			e.ret(idx, e.reg(a))
		}
	case OpRETSELF:
		e.ret(idx, "self")
	case OpRETNIL:
		e.ret(idx, "mrb.NilValue()")
	case OpRETTRUE:
		e.ret(idx, "mrb.TrueValue()")
	case OpRETFALSE:
		e.ret(idx, "mrb.FalseValue()")
	case OpSTOP:
		e.w("\t%s\n", e.retStmt("mrb.NilValue()"))

	case OpSEND, OpSSEND, OpSEND0, OpSSEND0, OpSENDB, OpSSENDB:
		if (e.inf.kind == kindClass || e.inf.kind == kindBlock) && ins.Op != OpSEND && ins.Op != OpSEND0 && ins.Op != OpSENDB && definesInScope[e.symAt(uint32(ins.B))] {
			e.w("\tmrb.AotBodyDef(self)\n")
			e.emitSend(idx, ins)
			e.w("\tmrb.AotBodyDefEnd()\n")
			break
		}
		e.emitSend(idx, ins)

	case OpSUPER:
		list, splat, kw, blkReg := e.callArgs(a, ins.B)
		e.w("\t{\n")
		if splat != "" {
			e.w("\t\t_args := %s\n", splat)
		} else {
			e.w("\t\t_args := []oruby.Value{%s}\n", strings.Join(list, ", "))
		}
		kwFlag := "false"
		if kw != "" {
			e.w("\t\t_kw := %s\n\t\t%s\n\t\tif _kw.Type() == oruby.MrbTTHash { _args = append(_args, _kw) }\n", kw, e.chk(idx))
			kwFlag = "_kw.Type() == oruby.MrbTTHash"
		} else if splat != "" && g.pure() {
			e.w("\t\t_args, _skw := mrb.AotSplatKw(_args)\n")
			kwFlag = "_skw"
		}
		e.superSelf(idx)
		lit := -1
		if idx > 0 {
			if prev := u.Instructions[idx-1]; prev.Op == OpBLOCK && prev.A == blkReg && int(prev.B) < len(u.Children) && g.info[u.Children[prev.B]].kind == kindBlock {
				lit = int(prev.B)
			}
		}
		if lit >= 0 {
			e.w("\t\tenv.AotBlockCallBegin(%d)\n", lit)
		}
		e.w("\t\tr[%d], err = mrb.AotSuper(self, cx, _args, r[%d], %s)\n", a, blkReg, kwFlag)
		if lit >= 0 {
			e.w("\t\tenv.AotBlockCallEnd(%d)\n", lit)
			e.w("\t\tif err != nil {\n\t\t\tif _v, _ok := mrb.AotCatchBreak(env, %d); _ok { r[%d] = _v; err = nil }\n\t\t}\n", lit, a)
		}
		e.w("\t}\n\t%s\n", e.errChk(idx))

	case OpARGARY:
		stack := e.argaryRegisters(ins.B)
		kd := (ins.B >> 4) & 1
		if g.pure() {
			third := "_"
			if kd == 1 {
				third = fmt.Sprintf("r[%d]", a+2)
			}
			e.w("\tr[%d], r[%d], %s, err = mrb.AotArgAry(%s, %d)\n\t%s\n", a, a+1, third, stack, ins.B, e.errChk(idx))
		} else if kd == 1 {
			e.w("\tr[%d], r[%d], r[%d] = mrb.AotArgAry(%s, %d)\n", a, a+1, a+2, stack, ins.B)
		} else {
			e.w("\tr[%d], r[%d], _ = mrb.AotArgAry(%s, %d)\n", a, a+1, stack, ins.B)
		}

	case OpBLKPUSH:
		lv := int(ins.B & 0xf)
		stack := "r[:]"
		if lv > 0 {
			stack = e.upEnv(lv-1) + ".R"
		}
		if off := int((ins.B>>11)&0x3f + (ins.B>>10)&1 + (ins.B>>5)&0x1f + (ins.B>>4)&1 + 1); g.pure() && lv == 0 && off < e.nregs {
			e.w("\tif r[%d] = r[%d]; r[%d].IsNil() {\n\t\tr[%d], err = mrb.AotBlkPush(%s, %d)\n\t\t%s\n\t}\n", a, off, a, a, stack, ins.B, e.errChk(idx))
			break
		}
		e.w("\tr[%d], err = mrb.AotBlkPush(%s, %d)\n\t%s\n", a, stack, ins.B, e.errChk(idx))

	case OpBLKCALL:
		var list []string
		for i := 1; i <= int(ins.B); i++ {
			list = append(list, e.reg(a+uint32(i)))
		}
		if g.pure() {
			fn := "N"
			if len(list) <= 2 {
				fn = fmt.Sprint(len(list))
			}
			e.w("\tr[%d], err = mrb.AotYield%s(r[%d]%s)\n\t%s\n", a, fn, a, prefixComma(list), e.errChk(idx))
		} else {
			e.w("\tr[%d], err = mrb.AotYield(r[%d], []oruby.Value{%s})\n\t%s\n", a, a, strings.Join(list, ", "), e.errChk(idx))
		}

	case OpKARG:
		kd := "mrb.NilValue()"
		if e.kidx >= 0 {
			kd = e.reg(uint32(e.kidx))
		}
		if e.keywordPairs() {
			if e.kwArgAfterKeyP(idx) {
				// OP_KEY_P found it (_kwi)
				e.w("\tif _kwi >= 0 {\n\t\tr[%d] = _kwpairs[_kwi]\n\t\t_kwn++\n\t} else {\n\t", a)
				e.w("\tr[%d], _kwn = mrb.AotKeywordPairArg(_kwpairs, %s, %s, _kwn)\n\t\t%s\n\t}\n", a, kd, e.sym(e.symAt(uint32(ins.B))), e.chk(idx))
				break
			}
			e.w("\tr[%d], _kwn = mrb.AotKeywordPairArg(_kwpairs, %s, %s, _kwn)\n\t%s\n", a, kd, e.sym(e.symAt(uint32(ins.B))), e.kwChk(idx, "_kwpairs", kd))
			break
		}
		if e.readOnlyKw() {
			// pure, no **rest: read the caller's Hash, count what was taken
			e.w("\tr[%d], _kwn = mrb.AotKArgN(%s, %s, _kwn)\n\t%s\n", a, kd, e.sym(e.symAt(uint32(ins.B))), e.kwChk(idx, "nil", kd))
			break
		}
		e.w("\tr[%d] = mrb.AotOp(oruby.AotOpKArg, %s, mrb.NilValue(), mrb.NilValue(), %s)\n\t%s\n", a, kd, e.sym(e.symAt(uint32(ins.B))), e.kwChk(idx, "nil", kd))
	case OpKEY_P:
		kd := "mrb.NilValue()"
		if e.kidx >= 0 {
			kd = e.reg(uint32(e.kidx))
		}
		if e.keywordPairs() {
			sym := e.sym(e.symAt(uint32(ins.B)))
			e.w("\tif len(_kwpairs) != 0 {\n\t\t_kwi = oruby.AotKwIndex(_kwpairs, %s)\n\t\tr[%d] = mrb.BoolValue(_kwi >= 0)\n\t} else {\n\t\t_kwi = -1\n\t\tr[%d] = mrb.AotKeyP(%s, %s)\n\t}\n", sym, a, a, kd, sym)
		} else {
			e.w("\tr[%d] = mrb.AotKeyP(%s, %s)\n", a, kd, e.sym(e.symAt(uint32(ins.B))))
		}
	case OpKEYEND:
		if e.kidx >= 0 && e.readOnlyKw() {
			var syms []string
			for _, in := range e.u.Instructions {
				if in.Op == OpKARG {
					syms = append(syms, e.sym(e.symAt(uint32(in.B))))
				}
			}
			if e.keywordPairs() {
				e.w("\tif len(_kwpairs) != 0 && len(_kwpairs) != 2*_kwn || len(_kwpairs) == 0 && mrb.AotKwExtra(r[%d], _kwn) {\n\t\tmrb.AotKeywordPairsEnd(_kwpairs, r[%d], _kwn, []oruby.MrbSym{%s})\n\t\t%s\n\t}\n", e.kidx, e.kidx, strings.Join(syms, ", "), e.chk(idx))
			} else {
				e.w("\tif mrb.AotKwExtra(r[%d], _kwn) {\n\t\tmrb.AotUnknownKw(r[%d], []oruby.MrbSym{%s})\n\t\t%s\n\t}\n", e.kidx, e.kidx, strings.Join(syms, ", "), e.chk(idx))
			}
			break
		}
		if e.kidx >= 0 && e.noKeywords() {
			e.w("\tif mrb.AotKwExtra(r[%d], 0) {\n\t\tmrb.AotNoKeywords()\n\t\t%s\n\t}\n", e.kidx, e.chk(idx))
			break
		}
		if e.kidx >= 0 {
			e.w("\tmrb.AotOp(oruby.AotOpKeyEnd, r[%d], mrb.NilValue(), mrb.NilValue(), 0)\n\t%s\n", e.kidx, e.chk(idx))
		}

	case OpDEF:
		symName := e.symAt(uint32(ins.B))
		if idx > 0 && u.Instructions[idx-1].Op == OpMETHOD && u.Instructions[idx-1].A == a+1 {
			child := u.Children[u.Instructions[idx-1].B]
			ci := g.info[child]
			end := ""
			if !g.pure() {
				// `def obj.x` past OP_SDEF's irep index comes as OP_SCLASS and
				// OP_DEF: public, whatever the scope's visibility
				e.w("\tmrb.AotDefPublic(r[%d] != mrb.AotDefTarget(cx))\n", a)
				end = "mrb.AotDefPublic(false)\n\t"
			}
			if ci.vmMethod {
				e.w("\t%s\n\t%s\n", e.defineVMMethod(fmt.Sprintf("r[%d]", a), e.sym(symName), child), end+e.chk(idx))
			} else {
				fast := g.fastFuncsArg(ci.fn)
				if slot, tracked := g.trackedSlots[child]; tracked {
					e.w("\tmrb.AotDefineMethodTrackedSig(%d, r[%d], %s, cx, %v, %s, %s%s)\n\t%s\n", slot, a, e.sym(symName), ci.needCtx, ci.fn, e.methodSig(child), fast, end+e.chk(idx))
				} else {
					e.w("\tmrb.AotDefineMethodSig(r[%d], %s, cx, %v, %s, %s%s)\n\t%s\n", a, e.sym(symName), ci.needCtx, ci.fn, e.methodSig(child), fast, end+e.chk(idx))
				}
			}
		} else {
			e.w("\t_, err = mrb.AotCall(self, r[%d], %s, []oruby.Value{mrb.SymbolValue(%s), r[%d]}, mrb.NilValue(), true, false)\n\t%s\n",
				a, e.sym("define_method"), e.sym(symName), a+1, e.errChk(idx))
		}
		e.w("\tr[%d] = mrb.SymbolValue(%s)\n", a, e.sym(symName))

	case OpMETHOD:
		if idx+1 < len(u.Instructions) && u.Instructions[idx+1].Op == OpDEF && u.Instructions[idx+1].A+1 == a {
			break // consumed by OpDEF
		}
		e.w("\tr[%d] = mrb.AotBlockSig(%s, self, cx, nil, true, %s)\n", a, e.childFn(ins.B), signatureLiteral(u.Children[ins.B], true))

	case OpTDEF, OpSDEF:
		sym := e.sym(e.symAt(uint32(ins.B)))
		if e.inf.erbEval {
			sym = "cx.Mid"
		}
		child := u.Children[ins.C]
		ci := g.info[child]
		fast := g.fastFuncsArg(ci.fn)
		slot, tracked := g.trackedSlots[child]
		if ins.Op == OpTDEF {
			if ci.vmMethod {
				e.w("\t%s\n\t%s\n", e.defineVMMethod("mrb.AotDefTarget(cx)", sym, child), e.chk(idx))
			} else if tracked {
				e.w("\tmrb.AotDefineMethodTrackedSig(%d, mrb.AotDefTarget(cx), %s, cx, %v, %s, %s%s)\n\t%s\n", slot, sym, ci.needCtx, ci.fn, e.methodSig(child), fast, e.chk(idx))
			} else {
				e.w("\tmrb.AotDefineMethodSig(mrb.AotDefTarget(cx), %s, cx, %v, %s, %s%s)\n\t%s\n", sym, ci.needCtx, ci.fn, e.methodSig(child), fast, e.chk(idx))
			}
		} else {
			e.w("\t{\n\t\t_sc := mrb.AotOp(oruby.AotOpSingletonClass, r[%d], mrb.NilValue(), mrb.NilValue(), 0)\n\t\t%s\n\t\tmrb.AotDefPublic(true)\n", a, e.chk(idx))
			if ci.vmMethod {
				e.w("\t\t%s\n\t\tmrb.AotDefPublic(false)\n\t\t%s\n\t}\n", e.defineVMMethod("_sc", sym, child), e.chk(idx))
			} else if tracked {
				e.w("\t\tmrb.AotDefineMethodTrackedSig(%d, _sc, %s, cx, %v, %s, %s%s)\n\t\tmrb.AotDefPublic(false)\n\t\t%s\n\t}\n", slot, sym, ci.needCtx, ci.fn, e.methodSig(child), fast, e.chk(idx))
			} else {
				e.w("\t\tmrb.AotDefineMethodSig(_sc, %s, cx, %v, %s, %s%s)\n\t\tmrb.AotDefPublic(false)\n\t\t%s\n\t}\n", sym, ci.needCtx, ci.fn, e.methodSig(child), fast, e.chk(idx))
			}
		}
		e.w("\tr[%d] = mrb.SymbolValue(%s)\n", a, sym)

	case OpALIAS:
		e.w("\tmrb.AotOp(oruby.AotOpAlias, mrb.AotDefTarget(cx), mrb.SymbolValue(%s), mrb.NilValue(), %s)\n\t%s\n",
			e.sym(e.symAt(uint32(ins.B))), e.sym(e.symAt(a)), e.chk(idx))
	case OpUNDEF:
		e.w("\tmrb.AotOp(oruby.AotOpUndef, mrb.AotDefTarget(cx), mrb.NilValue(), mrb.NilValue(), %s)\n\t%s\n", e.sym(e.symAt(a)), e.chk(idx))

	case OpSCLASS:
		e.w("\tr[%d] = mrb.AotOp(oruby.AotOpSingletonClass, r[%d], mrb.NilValue(), mrb.NilValue(), 0)\n\t%s\n", a, a, e.chk(idx))
	case OpTCLASS:
		e.w("\tr[%d] = mrb.AotDefTarget(cx)\n", a)
	case OpOCLASS:
		e.w("\tr[%d] = mrb.ObjectClass().Value()\n", a)

	case OpBLOCK, OpLAMBDA:
		{
			lam := ins.Op == OpLAMBDA || g.info[u.Children[ins.B]].kind == kindLambda
			e.w("\tr[%d] = %s\n", a, e.blockLit(u.Children[ins.B], lam))
		}

	case OpGETUPVAR:
		if e.inline && ins.C == 0 && e.inlineReadOnlyUp0[uint32(ins.B)] {
			e.w("\tr[%d] = %s.R[%d]\n", a, e.upEnv(int(ins.C)), ins.B)
		} else {
			e.w("\tr[%d] = %s.R[%d]\n\tmrb.AotProtect(r[%d])\n", a, e.upEnv(int(ins.C)), ins.B, a)
		}
	case OpSETUPVAR:
		e.w("\t%s.R[%d] = r[%d]\n\tmrb.AotWBVal(%s, r[%d])\n", e.upEnv(int(ins.C)), ins.B, a, e.upEnv(int(ins.C)), a)

	case OpARRAY:
		var list []string
		for i := 0; i < int(ins.B); i++ {
			list = append(list, e.reg(a+uint32(i)))
		}
		e.w("\tr[%d] = mrb.AotAryNew(%s)\n", a, strings.Join(list, ", "))
	case OpARRAY2:
		var list []string
		for i := 0; i < int(ins.C); i++ {
			list = append(list, e.reg(uint32(ins.B)+uint32(i)))
		}
		e.w("\tr[%d] = mrb.AotAryNew(%s)\n", a, strings.Join(list, ", "))
	case OpARYCAT:
		if e.fwdSend >= 0 && idx < e.fwdSend && idx+8 >= e.fwdSend && e.u.Instructions[idx-1].B == 1 && e.u.Instructions[idx-1].Op == OpMOVE {
			break // the forwarded arguments: AotCallFwd
		}
		if g.pure() && e.splatOnlyForSend(idx) {
			// [*x] only for the splat of the next call, which copies the
			// elements: x itself when it is an Array
			e.w("\tr[%d] = mrb.AotSplatSrc(r[%d])\n\t%s\n", a, a+1, e.chk(idx))
			break
		}
		e.w("\tr[%d] = mrb.AotOp(oruby.AotOpAryCat, r[%d], r[%d], mrb.NilValue(), 0)\n\t%s\n", a, a, a+1, e.chk(idx))
	case OpARYPUSH:
		if ins.B == 1 {
			e.w("\tif !mrb.AotAryPushRedefined() && mrb.AotIsPlainArray(r[%d]) {\n\t\tmrb.AotAryPushFast(r[%d], r[%d])\n\t\t%s\n\t} else {\n\t\tmrb.AotOp(oruby.AotOpAryPush, r[%d], r[%d], mrb.NilValue(), 0)\n\t\t%s\n\t}\n",
				a, a, a+1, e.chk(idx), a, a+1, e.chk(idx))
		} else {
			for i := 1; i <= int(ins.B); i++ {
				e.w("\tmrb.AotOp(oruby.AotOpAryPush, r[%d], r[%d], mrb.NilValue(), 0)\n\t%s\n", a, a+uint32(i), e.chk(idx))
			}
		}
	case OpARYSPLAT:
		e.w("\tr[%d] = mrb.AotOp(oruby.AotOpArySplat, r[%d], mrb.NilValue(), mrb.NilValue(), 0)\n\t%s\n", a, a, e.chk(idx))
	case OpAREF:
		e.w("\tif r[%d].Type() == oruby.MrbTTArray {\n\t\tr[%d] = mrb.AotAryRef(r[%d], %d)\n\t} else {\n", ins.B, a, ins.B, ins.C)
		if ins.C == 0 {
			e.w("\t\tr[%d] = r[%d]\n\t}\n", a, ins.B)
		} else {
			e.w("\t\tr[%d] = mrb.NilValue()\n\t}\n", a)
		}
	case OpASET:
		e.w("\tmrb.AotOp(oruby.AotOpArySet, r[%d], r[%d], mrb.FixnumValue(%d), 0)\n\t%s\n", ins.B, a, ins.C, e.chk(idx))
	case OpAPOST:
		e.w("\tmrb.AotApost(r[:], %d, %d, %d)\n", a, ins.B, ins.C)

	case OpGETIDX:
		e.getIdx(idx, a, e.reg(a), e.reg(a+1))
	case OpGETIDX0:
		e.getIdx(idx, a, e.reg(uint32(ins.B)), "mrb.FixnumValue(0)")
	case OpSETIDX:
		e.w("\terr = fastSetIdx(mrb, self, r[%d], r[%d], r[%d])\n\t%s\n", a, a+1, a+2, e.errChk(idx))

	case OpHASH:
		if g.pure() && ins.B == 0 && idx+2 < len(u.Instructions) && e.kwSrcForSend(idx+2) {
			break // the HASHCAT that follows makes the Hash
		}
		var list []string
		for i := 0; i < 2*int(ins.B); i++ {
			list = append(list, e.reg(a+uint32(i)))
		}
		if ins.B <= 4 {
			e.w("\tr[%d] = mrb.AotHash%d(%s)\n\t%s\n", a, ins.B, strings.Join(list, ", "), e.chk(idx))
		} else {
			e.w("\tr[%d] = mrb.AotKwHash(%s)\n\t%s\n", a, strings.Join(list, ", "), e.chk(idx))
		}
	case OpHASHADD:
		e.w("\tmrb.AotHashAdd(r[%d], r[%d:%d])\n\t%s\n", a, a+1, a+1+2*uint32(ins.B), e.chk(idx))
	case OpHASHCAT:
		if e.fwdSend >= 0 && idx < e.fwdSend && idx+8 >= e.fwdSend && e.u.Instructions[idx-1].B == 2 && e.u.Instructions[idx-1].Op == OpMOVE {
			break // the forwarded keywords: AotCallFwd
		}
		if g.pure() && e.kwSrcForSend(idx) {
			// {**h} only for the keywords of the next splat call: h itself
			// when it is a Hash (AotCallSplat copies it for a callee that
			// is not compiled)
			e.w("\tr[%d] = mrb.AotKwSrc(r[%d])\n\t%s\n", a, a+1, e.chk(idx))
			e.kwShared = true
			break
		}
		e.w("\tmrb.AotOp(oruby.AotOpHashCat, r[%d], r[%d], mrb.NilValue(), 0)\n\t%s\n", a, a+1, e.chk(idx))

	case OpGETCONST:
		if g.pure() {
			icIdx := g.icCount
			g.icCount++
			e.w("\tr[%d] = mrb.AotConstGetIC(cx, %s, &_ic_%d)\n\t%s\n", a, e.sym(e.symAt(uint32(ins.B))), icIdx, e.chk(idx))
		} else {
			e.w("\tr[%d] = mrb.AotConstGet(cx, %s)\n\t%s\n", a, e.sym(e.symAt(uint32(ins.B))), e.chk(idx))
		}
	case OpSETCONST:
		e.w("\tmrb.AotConstSet(cx, %s, r[%d])\n\t%s\n", e.sym(e.symAt(uint32(ins.B))), a, e.chk(idx))
	case OpGETMCNST:
		if g.pure() {
			icIdx := g.icCount
			g.icCount++
			e.w("\tr[%d] = mrb.AotScopedConstGetIC(r[%d], %s, &_ic_%d)\n\t%s\n", a, a, e.sym(e.symAt(uint32(ins.B))), icIdx, e.chk(idx))
		} else {
			e.w("\tr[%d] = mrb.AotOp(oruby.AotOpConstGet, r[%d], mrb.NilValue(), mrb.NilValue(), %s)\n\t%s\n", a, a, e.sym(e.symAt(uint32(ins.B))), e.chk(idx))
		}
	case OpSETMCNST:
		e.w("\tmrb.AotOp(oruby.AotOpConstSet, r[%d], r[%d], mrb.NilValue(), %s)\n\t%s\n", a+1, a, e.sym(e.symAt(uint32(ins.B))), e.chk(idx))

	case OpGETGV, OpGETSV:
		e.w("\tr[%d] = mrb.AotGVGet(%s)\n", a, e.sym(e.symAt(uint32(ins.B))))
	case OpSETGV, OpSETSV:
		e.w("\tmrb.AotOp(oruby.AotOpGVSet, r[%d], mrb.NilValue(), mrb.NilValue(), %s)\n\t%s\n", a, e.sym(e.symAt(uint32(ins.B))), e.chk(idx))
	case OpGETIV:
		icIdx := g.icCount
		g.icCount++
		if g.pure() && !e.compact(idx) {
			e.w("\tif _v, _ok := _so.AotIV(mrb, &_ic_%d); _ok {\n\t\tr[%d] = _v\n\t} else {\n\t\tr[%d] = mrb.AotIVMiss(self, %s, &_ic_%d)\n\t}\n",
				icIdx, a, a, e.sym(e.symAt(uint32(ins.B))), icIdx)
			break
		}
		e.w("\tr[%d] = mrb.AotIVGetIC(self, %s, &_ic_%d)\n", a, e.sym(e.symAt(uint32(ins.B))), icIdx)
	case OpSETIV:
		ivSym := e.sym(e.symAt(uint32(ins.B)))
		icIdx := g.icCount
		g.icCount++
		put := fmt.Sprintf("!mrb.AotIVSetFastIC(self, %s, r[%d], &_ic_%d)", ivSym, a, icIdx)
		if g.pure() && !e.compact(idx) {
			put = fmt.Sprintf("!_so.AotIVPut(mrb, &_ic_%d, r[%d]) && !mrb.AotIVPutMiss(self, %s, r[%d], &_ic_%d)", icIdx, a, ivSym, a, icIdx)
		}
		e.w("\tif %s {\n\t\tmrb.AotOp(oruby.AotOpIVSet, self, r[%d], mrb.NilValue(), %s)\n\t\t%s\n\t}\n", put, a, ivSym, e.chk(idx))
		if e.isERB && e.symAt(uint32(ins.B)) == "@output_buffer" {
			e.w("\t_erbRaw, _erbBuf = mrb.AotErbRawBuf(self)\n")
		}
	case OpGETCV:
		e.w("\tr[%d] = mrb.AotCVGet(cx, self, %s)\n\t%s\n", a, e.sym(e.symAt(uint32(ins.B))), e.chk(idx))
	case OpSETCV:
		e.w("\tmrb.AotCVSet(cx, self, %s, r[%d])\n\t%s\n", e.sym(e.symAt(uint32(ins.B))), a, e.chk(idx))

	case OpRANGE_INC, OpRANGE_EXC:
		e.w("\tr[%d] = mrb.AotOp(oruby.AotOpRangeNew, r[%d], r[%d], mrb.BoolValue(%v), 0)\n\t%s\n", a, a, a+1, ins.Op == OpRANGE_EXC, e.chk(idx))

	case OpCLASS, OpMODULE:
		symName := e.symAt(uint32(ins.B))
		e.w("\t{\n\t\t_base := r[%d]\n\t\tif _base.AotIsNil() { _base = mrb.AotCrefClass(cx) }\n", a)
		if ins.Op == OpCLASS {
			e.w("\t\tr[%d] = mrb.AotOp(oruby.AotOpDefineClass, _base, r[%d], mrb.NilValue(), %s)\n", a, a+1, e.sym(symName))
		} else {
			e.w("\t\tr[%d] = mrb.AotOp(oruby.AotOpDefineModule, _base, mrb.NilValue(), mrb.NilValue(), %s)\n", a, e.sym(symName))
		}
		e.w("\t}\n\t%s\n", e.chk(idx))

	case OpEXEC:
		e.w("\t{\n\t\t_sc := mrb.AotScopePush(r[%d], false)\n\t\tr[%d], err = %s(mrb, r[%d], nil, mrb.NilValue(), mrb.AotClassCtx(cx, r[%d]), nil)\n\t\tmrb.AotScopePop(_sc)\n\t}\n\t%s\n", a, a, e.childFn(ins.B), a, a, e.errChk(idx))

	case OpEXCEPT:
		if e.inf.kind == kindClass {
			e.w("\tmrb.AotBodyDefEnd()\n") // the call that raised
		}
		// the exception is taken: err must not hold it on, as code that does
		// its work without a call (an inlined each, an attribute) leaves err
		// alone and is followed by the check of it
		e.w("\terr = nil\n")
		if e.unwind {
			e.w("\tif _uwk != 0 {\n\t\t_pk%[1]d, _pt%[1]d, _pv%[1]d = _uwk, _uwt, _uwv\n\t\t_uwk = 0\n\t\tr[%[1]d] = oruby.AotPending\n\t} else {\n\t\tr[%[1]d] = mrb.AotExcept()\n\t}\n", a)
		} else {
			e.w("\tr[%d] = mrb.AotExcept()\n", a)
		}
	case OpRESCUE:
		e.w("\tif _rv, _rok := mrb.AotRescueP(r[%d], r[%d]); _rok {\n\t\tr[%d] = _rv\n\t} else {\n\t\tr[%d] = mrb.AotOp(oruby.AotOpRescueP, r[%d], r[%d], mrb.NilValue(), 0)\n\t\t%s\n\t}\n",
			a, ins.B, ins.B, ins.B, a, ins.B, e.chk(idx))
	case OpRAISEIF:
		if e.unwind {
			e.w("\tif r[%d] == oruby.AotPending {\n", a)
			if e.isExceptReg(int(a)) {
				e.w("\t\t_uwk, _uwt, _uwv = _pk%[1]d, _pt%[1]d, _pv%[1]d\n", a)
			}
			e.emitPendingDispatch(idx)
			e.w("\t} else if !r[%d].AotIsNil() {\n\t\terr = mrb.AotSetExc(r[%d])\n\t\tgoto %s\n\t}\n", a, a, e.exc(idx))
		} else {
			e.w("\tif !r[%d].AotIsNil() {\n\t\terr = mrb.AotSetExc(r[%d])\n\t\tgoto %s\n\t}\n", a, a, e.exc(idx))
		}
	case OpMATCHERR:
		e.w("\tif !r[%d].Bool() {\n\t\tmrb.AotOp(oruby.AotOpNoMatch, mrb.NilValue(), mrb.NilValue(), mrb.NilValue(), 0)\n\t\tgoto %s\n\t}\n", a, e.exc(idx))
	case OpERR:
		msg := "LocalJumpError"
		if int(a) < len(u.Pool) {
			if s, ok := u.Pool[a].(string); ok {
				msg = s
			}
		}
		e.w("\tmrb.AotOp(oruby.AotOpLocalJump, mrb.AotStrNew(%q), mrb.NilValue(), mrb.NilValue(), 0)\n\tgoto %s\n", msg, e.exc(idx))

	default:
		return fmt.Errorf("%s: unsupported opcode %s in irep %d", e.file, ins.Op, u.Index)
	}
	return nil
}

// splatOnlyForSend reports whether ARYCAT idx is LOADNIL a; ...; ARYCAT a
// whose result is only the splat of a send that follows in the same basic
// block (the send's A is a-1, n 15): the instructions between write only
// registers above a and read only registers above a or the send's
// receiver register below it, and none is a jump target.
func (e *unitEmitter) splatOnlyForSend(idx int) bool {
	u := e.u
	ins := u.Instructions[idx]
	a := ins.A
	if idx < 2 || a == 0 || e.targets[ins.Offset] {
		return false
	}
	if p := u.Instructions[idx-2]; p.Op != OpLOADNIL || p.A != a || e.targets[u.Instructions[idx-1].Offset] {
		return false
	}
	if m := u.Instructions[idx-1]; m.Op != OpMOVE || m.A != a+1 {
		return false
	}
	for j := idx + 1; j < len(u.Instructions) && j <= idx+8; j++ {
		nx := u.Instructions[j]
		if e.targets[nx.Offset] {
			return false
		}
		switch nx.Op {
		case OpSEND, OpSSEND, OpSENDB, OpSSENDB:
			return nx.A == a-1 && nx.C&0xf == 15
		case OpMOVE:
			if nx.A <= a || uint32(nx.B) == a {
				return false
			}
		case OpLOADNIL, OpLOADSELF, OpLOADSYM, OpLOADI8, OpLOADI16, OpLOADI32, OpLOADINEG, OpLOADI__1, OpLOADI_0, OpLOADI_1,
			OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7, OpLOADTRUE, OpLOADFALSE, OpLOADL:
			if nx.A <= a {
				return false
			}
		case OpHASH, OpHASHCAT, OpHASHADD:
			if nx.A <= a {
				return false
			}
		default:
			return false
		}
	}
	return false
}

// kwSrcForSend reports whether HASHCAT idx is HASH a 0; MOVE a+1; HASHCAT a
// whose result is only the keyword Hash of a splat send that follows in the
// same basic block (see splatOnlyForSend).
func (e *unitEmitter) kwSrcForSend(idx int) bool {
	u := e.u
	if idx < 2 || idx >= len(u.Instructions) {
		return false
	}
	ins := u.Instructions[idx]
	a := ins.A
	if ins.Op != OpHASHCAT || e.targets[ins.Offset] || e.targets[u.Instructions[idx-1].Offset] {
		return false
	}
	if p := u.Instructions[idx-2]; p.Op != OpHASH || p.A != a || p.B != 0 {
		return false
	}
	if m := u.Instructions[idx-1]; m.Op != OpMOVE || m.A != a+1 {
		return false
	}
	for j := idx + 1; j < len(u.Instructions) && j <= idx+8; j++ {
		nx := u.Instructions[j]
		if e.targets[nx.Offset] {
			return false
		}
		switch nx.Op {
		case OpSEND, OpSSEND, OpSENDB, OpSSENDB:
			return nx.C&0xf == 15 && (nx.C>>4)&0xf == 15 && nx.A+2 == a
		case OpMOVE:
			if nx.A <= a || uint32(nx.B) == a {
				return false
			}
		default:
			return false
		}
	}
	return false
}

// forwardSend returns the index of the send a method `def f(*rest, **kw,
// &blk)` hands all its arguments on to (`def f(...)`, delegate), when rest
// and kw are read nowhere else: the method then binds them with
// AotEnterForward and that send passes them with AotCallFwd, with no rest
// Array or keyword Hash. -1 otherwise.
func (e *unitEmitter) forwardSend() int {
	g, u := e.g, e.u
	ins := u.Instructions
	if !g.pure() || e.inf.kind != kindMethod || e.inf.vmMethod || e.fixed >= 0 || e.inline || !u.forwardBlock ||
		len(ins) < 8 || ins[0].Op != OpENTER || ins[0].A != 0x1003 || e.keywordPairs() || e.readOnlyKw() {
		return -1
	}
	cat, hcat := -1, -1
	for i := 1; i < len(ins); i++ {
		in := ins[i]
		switch in.Op {
		case OpARGARY, OpBLKPUSH, OpKARG, OpKEY_P, OpKEYEND:
			return -1 // read the arguments through the frame
		}
		if in.A == 1 || in.A == 2 {
			return -1
		}
		switch in.Op {
		case OpMOVE, OpAREF, OpASET, OpGETIDX0:
			if in.B != 1 && in.B != 2 {
				continue
			}
			if in.Op != OpMOVE || i+1 >= len(ins) || ins[i+1].A+1 != in.A {
				return -1
			}
			if in.B == 1 && cat < 0 && ins[i+1].Op == OpARYCAT && e.splatOnlyForSend(i+1) {
				cat = i + 1
			} else if in.B == 2 && hcat < 0 && ins[i+1].Op == OpHASHCAT && e.kwSrcForSend(i+1) {
				hcat = i + 1
			} else {
				return -1
			}
		case OpARRAY2:
			if in.B <= 2 {
				return -1
			}
		}
	}
	if cat < 0 || hcat < 0 || hcat < cat || !childrenLeaveLocals(u.Children, 0) {
		return -1
	}
	// the send both feed: splat at a+1, keywords at a+2
	for j := hcat + 1; j < len(ins) && j <= hcat+8; j++ {
		switch nx := ins[j]; nx.Op {
		case OpSEND, OpSSEND, OpSENDB, OpSSENDB:
			if nx.A+1 == ins[cat].A && nx.A+2 == ins[hcat].A {
				return j
			}
			return -1
		}
	}
	return -1
}

// childrenLeaveLocals reports whether no closure in units (depth levels
// below the method) reads or writes the method's registers 1 and 2.
func childrenLeaveLocals(units []*IRepUnit, depth uint16) bool {
	for _, c := range units {
		for _, in := range c.Instructions {
			if (in.Op == OpGETUPVAR || in.Op == OpSETUPVAR) && (in.B == 1 || in.B == 2) && in.C == depth {
				return false
			}
			if in.Op == OpARGARY || in.Op == OpBLKPUSH {
				return false
			}
		}
		if !childrenLeaveLocals(c.Children, depth+1) {
			return false
		}
	}
	return true
}

// exceptRegs lists the registers the unit's OP_EXCEPT instructions write.
func (e *unitEmitter) exceptRegs() []int {
	var regs []int
	for _, ins := range e.u.Instructions {
		if ins.Op == OpEXCEPT && !slices.Contains(regs, int(ins.A)) {
			regs = append(regs, int(ins.A))
		}
	}
	return regs
}

func (e *unitEmitter) isExceptReg(a int) bool {
	return slices.Contains(e.exceptRegs(), a)
}

// emitPendingDispatch continues return or jump pending through ensure at RAISEIF idx
func (e *unitEmitter) emitPendingDispatch(idx int) {
	u := e.u
	ens := e.ensures(idx)
	if len(ens) > 0 {
		e.w("\t\tif _uwk == 1 { goto %s }\n", e.lbl(u.Catch[ens[0]].Target))
	} else {
		e.w("\t\tif _uwk == 1 { _uwk = 0; %s }\n", e.retStmt("_uwv"))
	}
	if len(e.jmpuw) > 0 {
		targets := append([]int(nil), e.jmpuw...)
		sort.Ints(targets)
		e.w("\t\tswitch _uwt {\n")
		seen := map[int]bool{}
		for _, t := range targets {
			if seen[t] {
				continue
			}
			seen[t] = true
			if len(ens) > 0 {
				h := u.Catch[ens[0]]
				if t < h.Begin || t > h.End {
					e.w("\t\tcase %d:\n\t\t\tgoto %s\n", t, e.lbl(h.Target))
					continue
				}
			}
			e.w("\t\tcase %d:\n\t\t\t_uwk = 0\n\t\t\tgoto %s\n", t, e.lbl(t))
		}
		e.w("\t\t}\n")
	}
}

// readOnlyKw reports whether the unit's keyword parameters are read
// without taking them out of the Hash (pure runtime, no **rest): AotEnter
// then passes the caller's Hash uncopied, and nil when no keywords came.
// keywordPairMethod limits the fast path to declared keywords without a
// keyword rest Hash or argument forwarding that could expose the Hash.
func keywordPairMethod(u *IRepUnit) bool {
	if len(u.Instructions) == 0 || u.Instructions[0].Op != OpENTER {
		return false
	}
	a := u.Instructions[0].A
	if aspecKey(a) == 0 || aspecKdict(a) != 0 {
		return false
	}
	return !forwardsKeywordArgs(u)
}

// kwArgAfterKeyP reports whether the OP_KARG at idx is reached only from the
// OP_KEY_P of the same keyword that found it given: `k: default` compiles to
// KEY_P r k; JMPIF r set; r = default; JMP done; set: KARG r k.
func (e *unitEmitter) kwArgAfterKeyP(idx int) bool {
	ins := e.u.Instructions
	karg := ins[idx]
	if idx == 0 || ins[idx-1].Op != OpJMP {
		return false // code before it runs into it
	}
	jumps, found := 0, false
	for i, in := range ins {
		if in.Op == OpENTER || !in.IsJump() || in.Target != karg.Offset {
			continue
		}
		jumps++
		found = in.Op == OpJMPIF && i > 0 && ins[i-1].Op == OpKEY_P && ins[i-1].A == in.A &&
			e.symAt(uint32(ins[i-1].B)) == e.symAt(uint32(karg.B))
	}
	return jumps == 1 && found
}

func forwardsKeywordArgs(u *IRepUnit) bool {
	for _, ins := range u.Instructions {
		switch ins.Op {
		case OpARGARY, OpSUPER:
			return true
		}
	}
	for _, child := range u.Children {
		if forwardsKeywordArgs(child) {
			return true
		}
	}
	return false
}

func (e *unitEmitter) keywordPairs() bool {
	return e.g.pure() && e.inf.kind == kindMethod && keywordPairMethod(e.u)
}

func (e *unitEmitter) methodSig(u *IRepUnit) string {
	s := signatureLiteral(u, true)
	if e.g.pure() && keywordPairMethod(u) {
		s = strings.TrimSuffix(s, "}") + ", KeywordPairs: true}"
	}
	if e.g.pure() {
		s = e.g.withTrivialBody(s, u)
	}
	if e.inf.erbEval && u.File != "" && len(u.Instructions) > 0 {
		s = fmt.Sprintf("%s, File: %q, Line: %d}", strings.TrimSuffix(s, "}"), u.File, u.Instructions[0].Line)
	}
	return s
}

func (e *unitEmitter) readOnlyKw() bool {
	if !e.g.pure() || len(e.u.Instructions) == 0 || e.u.Instructions[0].Op != OpENTER {
		return false
	}
	a := e.u.Instructions[0].A
	return (a>>2)&0x1f != 0 && (a>>1)&1 == 0
}

func (e *unitEmitter) emitEnter(idx int, ins Instruction) {
	if e.inline {
		return
	}
	a := ins.A
	m1 := aspecReq(a)
	if e.fixed >= 0 {
		for i := 0; i < e.fixed; i++ {
			e.w("\tr[%d] = _a%d\n", i+1, i+1)
		}
		if e.g.fixedBlockParam[e.inf.fn] && !e.u.forwardBlock {
			// an &blk parameter: the block becomes a local the code can keep
			e.w("\toruby.AotEscapeBlock(blk)\n")
		}
		e.w("\tr[%d] = blk\n", e.fixed+1)
		return
	}
	if o, ok := e.g.optArity[e.inf.fn]; ok {
		n := o[0] + o[1]
		for i := 0; i < n; i++ {
			e.w("\tr[%d] = _a%d\n", i+1, i)
		}
		if a&1 != 0 && !e.u.forwardBlock {
			// an &blk parameter: the block becomes a local the code can keep
			e.w("\toruby.AotEscapeBlock(blk)\n")
		}
		e.w("\tr[%d] = blk\n\t_k = _argc - %d\n", n+1, m1)
		e.emitOptSkip(idx, a)
		return
	}
	simple := a == uint32(m1)<<18
	if simple {
		if e.strict() {
			e.w("\tif len(args) != %d {\n\t\terr = mrb.AotArgnumError(len(args), %d, %d)\n\t\tgoto %s\n\t}\n", m1, m1, m1, e.exc(idx))
			for i := 0; i < m1; i++ {
				e.w("\tr[%d] = args[%d]\n", i+1, i)
			}
		} else {
			if m1 > 1 {
				e.w("\targs = mrb.AotBlockArgs(args)\n")
			}
			for i := 0; i < m1; i++ {
				e.w("\tif len(args) > %d { r[%d] = args[%d] }\n", i, i+1, i)
			}
		}
		e.w("\tr[%d] = blk\n", m1+1)
		return
	}
	forwardBlock := e.g.pure() && e.u.forwardBlock
	if e.fwdSend >= 0 {
		// rest and keywords only go on to one send (forwardSend)
		_, params := methodSignature(e.u, true)
		e.w("\t_fargs, _fkw = mrb.AotEnterForward(args, %v)\n\tr[3] = blk\n", !strings.Contains(params, "keyrest:**;") && !strings.HasSuffix(params, "keyrest:**"))
		return
	}
	if e.keywordPairs() || forwardBlock {
		pairs := "false"
		if e.keywordPairs() {
			pairs = "len(_kwpairs) != 0"
		}
		direct := e.keywordPairs() && e.strict() && a&^(uint32(0x1f)<<18|uint32(0x1f)<<2|1) == 0
		if direct {
			// required parameters and keywords only, given as pairs
			e.w("\tif len(_kwpairs) != 0 && len(args) == %d {\n", m1)
			if a&1 != 0 && !forwardBlock {
				e.w("\t\toruby.AotEscapeBlock(blk)\n")
			}
			for i := 0; i < m1; i++ {
				e.w("\t\tr[%d] = args[%d]\n", i+1, i)
			}
			e.w("\t\tr[%d], r[%d] = mrb.NilValue(), blk\n\t} else {\n\t", e.kidx, e.bidx)
		}
		e.w("\t_k, err = mrb.AotEnterOptimized(r[:], args, blk, 0x%x, %v, %s, %v)\n\t%s\n",
			a, e.strict(), pairs, forwardBlock, e.enterChk(idx))
		if direct {
			e.w("\t}\n")
		}
	} else {
		e.w("\t_k, err = mrb.AotEnter(r[:], args, blk, 0x%x, %v)\n\t%s\n", a, e.strict(), e.enterChk(idx))
	}
	e.emitOptSkip(idx, a)
}

// emitOptSkip jumps over the defaults of the _k optional arguments given.
func (e *unitEmitter) emitOptSkip(idx int, a uint32) {
	o := aspecOpt(a)
	if o > 0 {
		e.w("\tswitch _k {\n")
		for k := 1; k <= o && idx+1+k < len(e.u.Instructions); k++ {
			e.w("\tcase %d:\n\t\tgoto %s\n", k, e.lbl(e.u.Instructions[idx+1+k].Offset))
		}
		e.w("\t}\n")
	}
}

// blockExpr returns expression of the block passed to the current method
// (for block_given? and defined?(yield)), or "" when unknown.
//
// A lambda is a block here, as in MRI: block_given? in it asks about the
// method it is in, not about a block the lambda was called with (its home,
// for return, is the lambda itself).
func (e *unitEmitter) blockExpr() string {
	switch e.inf.kind {
	case kindMethod:
		return fmt.Sprintf("r[%d]", e.bidx)
	case kindBlock, kindLambda:
		depth := 1
		p := e.inf.parent
		for p != nil && (e.g.info[p].kind == kindBlock || e.g.info[p].kind == kindLambda) {
			depth++
			p = e.g.info[p].parent
		}
		if p != nil && e.g.info[p].kind == kindMethod {
			_, hb := enterLayout(p)
			return fmt.Sprintf("%s.R[%d]", e.upEnv(depth-1), hb)
		}
	}
	return ""
}

// superSelf checks the self of a super in a block, which may be another
// object's (instance_eval). An inlined block has the method's.
func (e *unitEmitter) superSelf(idx int) {
	if e.g.pure() && !e.inline && (e.inf.kind == kindBlock || e.inf.kind == kindLambda) {
		e.w("\tif err = mrb.AotSuperSelf(self, cx); err != nil {\n\t\tgoto %s\n\t}\n", e.exc(idx))
	}
}

func (e *unitEmitter) emitSend(idx int, ins Instruction) {
	u := e.u
	g := e.g
	a := ins.A
	symName := e.symAt(uint32(ins.B))
	fcall := ins.Op == OpSSEND || ins.Op == OpSSEND0 || ins.Op == OpSSENDB
	hasBlock := ins.Op == OpSENDB || ins.Op == OpSSENDB
	c := ins.C
	if ins.Op == OpSEND0 || ins.Op == OpSSEND0 {
		c = 0
	}
	n := int(c & 0xf)
	nk := int((c >> 4) & 0xf)
	recv := e.reg(a)
	if fcall {
		recv = "self"
	}
	list, splat, kw, blkReg := e.callArgs(a, c)

	if g.pure() {
		if name := u.directHelper(ins); name != "" {
			e.emitDirectHelper(idx, ins, name)
			return
		}
	}

	if proto, ok := e.litArg[idx]; ok && symName == "<<" && !fcall && !hasBlock && n == 1 && nk == 0 {
		e.w("\tr[%d], err = aotOpConcatLit(mrb, self, r[%d], %s, %s)\n\t%s\n", a, a, proto, e.sym(symName), e.errChk(idx))
		return
	}

	// Statically resolved builtins
	if fcall && n == 0 && nk == 0 && !hasBlock {
		switch symName {
		case "block_given?", "iterator?":
			if blk := e.blockExpr(); blk != "" {
				e.w("\tr[%d] = oruby.AotBlockGiven(%s)\n", a, blk)
				return
			}
		case "__callee__":
			// a block outside a method: a define_method body, called without
			// a frame for Kernel#__callee__ to find
			if e.inf.method == "" && g.pure() {
				e.w("\tr[%d] = mrb.AotCtxMethod(cx)\n", a)
				return
			}
		case "__method__":
			if e.inf.method != "" {
				e.w("\tr[%d] = mrb.SymbolValue(%s)\n", a, e.sym(e.inf.method))
			} else if g.pure() {
				// a block outside a method: a define_method body's name
				e.w("\tr[%d] = mrb.AotCtxMethod(cx)\n", a)
			} else {
				e.w("\tr[%d] = mrb.NilValue()\n", a)
			}
			return
		case "__dir__":
			if e.file != "" && filepath.IsAbs(e.file) {
				e.w("\tr[%d] = mrb.AotStrNew(%q)\n", a, filepath.Dir(e.file))
				return
			}
		}
	}

	// defined? helpers which inspect the caller's VM frame in mruby
	if fcall && nk == 0 && !hasBlock && splat == "" {
		switch {
		case symName == "__defined_const?" && n == 1:
			e.w("\tr[%d] = mrb.AotDefinedConst(cx, r[%d])\n", a, a+1)
			return
		case symName == "__defined_const_path?" && n == 2:
			e.w("\tr[%d] = mrb.AotDefinedConstPath(cx, r[%d], r[%d])\n", a, a+1, a+2)
			return
		case symName == "__defined_ivar?" && n == 1 && g.pure():
			e.w("\tr[%d] = mrb.AotDefinedIVar(self, r[%d])\n", a, a+1)
			return
		case symName == "__defined_cvar?" && n == 1:
			e.w("\tr[%d] = mrb.AotDefinedCVar(cx, self, r[%d])\n", a, a+1)
			return
		case symName == "__defined_super?" && n == 0:
			e.w("\tr[%d] = mrb.AotDefinedSuper(cx)\n", a)
			return
		case symName == "__defined_yield?" && n == 0:
			if blk := e.blockExpr(); blk != "" {
				e.w("\tr[%d] = mrb.AotDefinedYield(%s)\n", a, blk)
				return
			}
		}
	}

	// Compile time resolved require of bundled files
	if g.isBundle && fcall && n == 1 && nk == 0 && !hasBlock && (symName == "require" || symName == "require_relative" || symName == "load") {
		kind := 0
		if symName == "require_relative" {
			kind = 1
		} else if symName == "load" {
			kind = 2
		}
		dir := ""
		if e.file != "" && filepath.IsAbs(e.file) {
			dir = filepath.Dir(e.file)
		}
		// self may define its own require/load (ActionController::Parameters#require)
		e.w("\tif mrb.AotMethodIsKernel(self, %s) {\n\t\tr[%d], err = doCompiledRequire(mrb, self, r[%d], %q, %d)\n\t} else {\n\t\tr[%d], err = mrb.AotCall1(self, self, %s, r[%d], true)\n\t}\n\t%s\n",
			g.internSym(symName), a, a+1, dir, kind, a, g.internSym(symName), a+1, e.errChk(idx))
		return
	}

	if symName == "debug" && fcall && !hasBlock && splat == "" && kw == "" && !g.pure() {
		// the debugger's Kernel#debug, unless self has its own debug (a
		// logger's: ActiveRecord::LogSubscriber#debug); the pure runtime
		// has no breakpoint hook (a compiled app is debugged with Go tools)
		e.w("\tif mrb.AotMethodIsKernel(self, %s) {\n\t\tr[%d] = mrb.TriggerDebug(\"debug\", %q, %d, %s, []oruby.Value{%s}, r[:], _locals)\n\t} else {\n\t\tr[%d], err = mrb.AotCall(self, self, %s, []oruby.Value{%s}, mrb.NilValue(), true, false)\n\t\t%s\n\t}\n",
			g.internSym(symName), a, e.file, ins.Line, recv, strings.Join(list, ", "),
			a, g.internSym(symName), strings.Join(list, ", "), e.errChk(idx))
		return
	}

	// Integer fast paths for common operators sent as methods
	if !fcall && !hasBlock && n == 1 && nk == 0 {
		switch symName {
		case "%":
			mod := "aotModII(mrb, r[%d], r[%d]); _ok"
			if g.pure() {
				mod = "oruby.AotModFix(r[%d], r[%d]); _ok && !mrb.AotIntOpsRedefined()"
			}
			e.w("\tif _z, _ok := "+mod+" {\n\t\tr[%d] = _z\n\t} else {\n\t\tr[%d] = fastMod(mrb, r[%d], r[%d])\n\t\t%s\n\t}\n",
				a, a+1, a, a, a, a+1, e.chk(idx))
			return
		case "!=":
			e.w("\tif %s {\n\t\tr[%d] = mrb.BoolValue(_x != _y)\n\t} else {\n\t\tr[%d] = fastNeq(mrb, r[%d], r[%d])\n\t\t%s\n\t}\n",
				g.intPair(a, a+1), a, a, a, a+1, e.chk(idx))
			return
		}
	}

	// recv[key] and recv[key] = val sent as methods (op-assign `h[k] += 1`,
	// explicit calls): the same builtin fast paths the GETIDX/SETIDX opcodes use
	if !fcall && !hasBlock && nk == 0 && splat == "" && kw == "" {
		switch {
		case symName == "[]" && n == 1:
			e.getIdx(idx, a, e.reg(a), e.reg(a+1))
			return
		case symName == "[]=" && n == 2:
			e.w("\tr[%d], err = fastAset(mrb, self, r[%d], r[%d], r[%d])\n\t%s\n", a, a, a+1, a+2, e.errChk(idx))
			return
		}
	}

	// Guarded direct Go-to-Go intrinsics for enabled AOTDirect goext/ extensions
	if !fcall && !hasBlock && splat == "" && kw == "" && nk == 0 {
		if g.emitGoExtIntrinsic(e, idx, a, recv, symName, list, n) {
			return
		}
		if g.emitCoreStdlibIntrinsic(e, idx, a, recv, symName, list, n) {
			return
		}
	}

	symVar := e.sym(symName)
	blkExpr := "mrb.NilValue()"
	if hasBlock {
		blkExpr = e.reg(blkReg)
	}

	generic := func(indent string) {
		switch {
		case g.pure() && nk > 0 && nk < 15 && splat == "":
			icIdx := g.icCount
			g.icCount++
			e.w("%sr[%d], err = mrb.AotCallKw(self, %s, %s, r[%d:%d], %s, %v, &_ic_%d%s)\n",
				indent, a, recv, symVar, a+1+uint32(n), blkReg, blkExpr, fcall, icIdx, prefixComma(list))
		case splat == "" && kw == "" && !hasBlock && n <= 2:
			icIdx := g.icCount
			g.icCount++
			if g.pure() && !fcall && n == 1 {
				switch symName {
				case "safe_append=", "safe_concat":
					if e.isERB {
						if rawStr, ok := e.litStr[idx]; ok {
							lit := e.litArg[idx]
							e.w("%sif _erbRaw != nil && %s == _erbBuf && !_erbRaw.IsFrozen() {\n%s\t_erbRaw.AppendString(%q)\n%s\tr[%d] = _erbBuf\n%s} else {\n%s\tr[%d], err = mrb.AotErbSafeAppendLit(self, %s, %s, %s, &_ic_%d)\n%s\t_erbRaw, _erbBuf = mrb.AotErbRawBuf(self)\n%s}\n",
								indent, recv, indent, rawStr, indent, a, indent, indent, a, recv, lit, symVar, icIdx, indent, indent)
							return
						}
					}
					if lit, ok := e.litArg[idx]; ok {
						e.w("%sr[%d], err = mrb.AotErbSafeAppendLit(self, %s, %s, %s, &_ic_%d)\n", indent, a, recv, lit, symVar, icIdx)
					} else {
						e.w("%sr[%d], err = mrb.AotErbSafeAppendVal(self, %s, %s, %s, &_ic_%d)\n", indent, a, recv, list[0], symVar, icIdx)
					}
					return
				case "append=":
					if e.isERB {
						e.w("%sif _erbRaw != nil && %s == _erbBuf && !_erbRaw.IsFrozen() && mrb.AotErbAppendDirect(_erbRaw, %s) {\n%s\tr[%d] = _erbBuf\n%s} else {\n%s\tr[%d], err = mrb.AotErbAppendVal(self, %s, %s, &_ic_%d)\n%s\t_erbRaw, _erbBuf = mrb.AotErbRawBuf(self)\n%s}\n",
							indent, recv, list[0], indent, a, indent, indent, a, recv, list[0], icIdx, indent, indent)
						return
					}
					e.w("%sr[%d], err = mrb.AotErbAppendVal(self, %s, %s, &_ic_%d)\n", indent, a, recv, list[0], icIdx)
					return
				case "safe_expr_append=":
					e.w("%sr[%d], err = mrb.AotErbSafeExprAppendVal(self, %s, %s, &_ic_%d)\n", indent, a, recv, list[0], icIdx)
					return
				}
			}
			if g.pure() && !e.compact(idx) && n == 0 && g.attrNames[symName] {
				e.w("%sif _v, _ok := mrb.AotSelfObj(%s).AotAttr(mrb, &_ic_%d); _ok {\n%s\tr[%d] = _v\n%s} else {\n", indent, recv, icIdx, indent, a, indent)
				defer e.w("%s}\n", indent)
			}
			call := fmt.Sprintf("AotCall%dIC", n)
			if n == 0 && g.attrNames[symName] {
				call = "AotAttr0IC"
			}
			if g.pure() && n == 1 && len(symName) > 1 && symName[len(symName)-1] == '=' && isIdentByte(symName[len(symName)-2]) {
				call = "AotAttr1IC"
			}
			self := "self"
			if g.pure() && ins.Op == OpSSEND && n == 0 {
				self = "oruby.AotVcall" // written as a variable: `foo`
			}
			e.w("%sr[%d], err = mrb.%s(%s, %s, %s%s, %v, &_ic_%d)\n",
				indent, a, call, self, recv, symVar, prefixComma(list), fcall, icIdx)
		case idx == e.fwdSend:
			// the method's own arguments, handed on (forwardSend)
			icIdx := g.icCount
			g.icCount++
			e.w("%sr[%d], err = mrb.AotCallFwd(self, %s, %s, _fargs, _fkw, %s, %v, &_ic_%d)\n", indent, a, recv, symVar, blkExpr, fcall, icIdx)
		case g.pure() && splat != "" && n == 15:
			// f(*a, **h) and f(...): the Array's elements and the Hash go in
			// the argument buffer
			icIdx := g.icCount
			g.icCount++
			kwExpr := "mrb.NilValue()"
			e.w("%s{\n", indent)
			if kw != "" {
				e.w("%s\t_kw := %s\n%s\t%s\n", indent, kw, indent, e.chk(idx))
				kwExpr = "_kw"
			}
			e.w("%s\tr[%d], err = mrb.AotCallSplat(self, %s, %s, r[%d], %s, %s, %v, %v, &_ic_%d)\n%s}\n", indent, a, recv, symVar, a+1, kwExpr, blkExpr, fcall, e.kwShared, icIdx, indent)
			e.kwShared = false
		case g.pure() && splat == "" && kw == "":
			// argument buffer and a per-site inline cache (block calls)
			icIdx := g.icCount
			g.icCount++
			fn := "AotCallN"
			if hasBlock && n <= 2 {
				fn = fmt.Sprintf("AotCall%dBlk", n)
			}
			e.w("%sr[%d], err = mrb.%s(self, %s, %s, %s, %v, &_ic_%d%s)\n", indent, a, fn, recv, symVar, blkExpr, fcall, icIdx, prefixComma(list))
		default:
			e.w("%s{\n", indent)
			if splat != "" {
				e.w("%s\t_args := %s\n", indent, splat)
			} else if len(list) > 0 {
				e.w("%s\t_args := []oruby.Value{%s}\n", indent, strings.Join(list, ", "))
			} else {
				e.w("%s\tvar _args []oruby.Value\n", indent)
			}
			kwFlag := "false"
			if kw != "" {
				e.w("%s\t_kw := %s\n%s\t%s\n%s\tif _kw.Type() == oruby.MrbTTHash { _args = append(_args, _kw) }\n", indent, kw, indent, e.chk(idx), indent)
				kwFlag = "_kw.Type() == oruby.MrbTTHash"
			}
			e.w("%s\tr[%d], err = mrb.AotCall(self, %s, %s, _args, %s, %v, %s)\n%s}\n", indent, a, recv, symVar, blkExpr, fcall, kwFlag, indent)
		}
	}

	// break from a block literal passed to this call
	if hasBlock && idx > 0 {
		prev := u.Instructions[idx-1]
		if prev.Op == OpBLOCK && prev.A == blkReg && int(prev.B) < len(u.Children) && g.info[u.Children[prev.B]].kind == kindBlock {
			e.w("\tenv.AotBlockCallBegin(%d)\n", prev.B)
			generic("\t")
			e.w("\tenv.AotBlockCallEnd(%d)\n", prev.B)
			e.w("\tif err != nil {\n\t\tif _v, _ok := mrb.AotCatchBreak(env, %d); _ok { r[%d] = _v; err = nil } else { goto %s }\n\t}\n", prev.B, a, e.exc(idx))
			return
		}
	}
	generic("\t")
	e.w("\t%s\n", e.errChk(idx))
}

// defineVMMethod is the call defining method sym of target from child's
// bytecode. The pure runtime also gets the file the body's __FILE__ must name.
func (e *unitEmitter) defineVMMethod(target, sym string, child *IRepUnit) string {
	code := base64.StdEncoding.EncodeToString(child.VMBytecode)
	if e.g.pure() && e.file != "" {
		return fmt.Sprintf("mrb.AotDefineVMMethodIn(%s, %s, cx, %q, %q)", target, sym, code, e.file)
	}
	return fmt.Sprintf("mrb.AotDefineVMMethod(%s, %s, cx, %q)", target, sym, code)
}

// withCapture notes in block signature sig that block u only returns a local
// variable of the frame around it (AotSig.Capture).
func withCapture(sig string, u *IRepUnit) string {
	if len(u.Children) != 0 || len(u.Catch) != 0 {
		return sig
	}
	var ops []Instruction
	for _, ins := range u.Instructions {
		if ins.Op != OpNOP && !(ins.Op == OpENTER && ins.A == 0) {
			ops = append(ops, ins)
		}
	}
	if len(ops) != 2 || ops[0].Op != OpGETUPVAR || ops[0].C != 0 || ops[1].Op != OpRETURN || ops[0].A != ops[1].A {
		return sig
	}
	return fmt.Sprintf("%s, Capture: %d}", strings.TrimSuffix(sig, "}"), ops[0].B+1)
}

// withNoDef adds to signature sig of block u that nothing in it depends on
// where a def goes, so that the pure runtime's instance_exec need not make a
// singleton class for it (irepNoDefs there).
func withNoDef(sig string, u *IRepUnit) string {
	if !unitNoDefs(u) {
		return sig
	}
	return strings.TrimSuffix(sig, "}") + ", NoDef: true}"
}

func unitNoDefs(u *IRepUnit) bool {
	for _, ins := range u.Instructions {
		switch ins.Op {
		case OpDEF, OpTDEF, OpSDEF, OpTCLASS, OpSCLASS, OpCLASS, OpMODULE, OpEXEC, OpALIAS, OpUNDEF, OpSUPER, OpARGARY:
			return false
		}
	}
	for _, s := range u.Syms {
		switch s {
		case "eval", "instance_eval", "class_eval", "module_eval", "binding", "local_variable_get", "local_variable_set",
			"local_variables", "__defined_super?":
			return false
		}
	}
	for _, c := range u.Children {
		if !unitNoDefs(c) {
			return false
		}
	}
	return true
}

// withTrivialBody adds u's trivialBody shape to signature literal sig.
func (g *CodeGen) withTrivialBody(sig string, u *IRepUnit) string {
	switch body, iv := trivialBody(u); body {
	case "":
		return sig
	case "AotBodyIvarNil", "AotBodySelfCall":
		return fmt.Sprintf("%s, Body: oruby.%s, BodyIV: %q}", strings.TrimSuffix(sig, "}"), body, iv)
	default:
		return fmt.Sprintf("%s, Body: oruby.%s}", strings.TrimSuffix(sig, "}"), body)
	}
}

// trivialBody names the pure runtime's AotBody* shape of method u when its
// body only returns true, false, self, @x.nil? or a call of one method on
// self without arguments (and the instance variable or method name for the
// last two): the idioms that check a method's result (erb_fast.go
// methodReturnsConstBool & co.) cannot read a compiled method's bytecode.
// The patterns are the ones irepReturnsConstBool and co. match.
func trivialBody(u *IRepUnit) (string, string) {
	if len(u.Children) != 0 || len(u.Catch) != 0 {
		return "", ""
	}
	var ops []Instruction
	for _, ins := range u.Instructions {
		if ins.Op != OpNOP {
			ops = append(ops, ins)
		}
	}
	if len(ops) < 2 || ops[0].Op != OpENTER || ops[0].A != 0 {
		return "", ""
	}
	switch len(ops) {
	case 2:
		switch ops[1].Op {
		case OpRETTRUE:
			return "AotBodyTrue", ""
		case OpRETFALSE:
			return "AotBodyFalse", ""
		case OpRETSELF:
			return "AotBodySelf", ""
		}
	case 3:
		if ops[2].Op != OpRETURN || ops[1].A != ops[2].A {
			return "", ""
		}
		switch ops[1].Op {
		case OpLOADTRUE:
			return "AotBodyTrue", ""
		case OpLOADFALSE:
			return "AotBodyFalse", ""
		case OpLOADSELF:
			return "AotBodySelf", ""
		case OpSSEND0, OpSSEND:
			if (ops[1].Op == OpSSEND0 || ops[1].C == 0) && int(ops[1].B) < len(u.Syms) {
				return "AotBodySelfCall", u.Syms[ops[1].B]
			}
		}
	case 4:
		iv, send, ret := ops[1], ops[2], ops[3]
		if iv.Op == OpGETIV && send.Op == OpSEND0 && ret.Op == OpRETURN && iv.A == send.A && send.A == ret.A &&
			int(iv.B) < len(u.Syms) && int(send.B) < len(u.Syms) && u.Syms[send.B] == "nil?" {
			return "AotBodyIvarNil", u.Syms[iv.B]
		}
	}
	return "", ""
}
