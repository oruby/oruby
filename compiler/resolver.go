package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/pure"
)

// ModuleUnit represents a single precompiled Ruby file.
type ModuleUnit struct {
	FilePath  string         // Absolute path on disk (or virtual path anchor)
	RelPath   string         // Normalized relative path (e.g. "calculator.rb", "models/user.rb")
	FuncName  string         // Name of the Go entry function
	Root      *IRepUnit      // Root IRepUnit of this file
	LoadPaths []string       // Search paths for resolving relative require paths
	Hash32    uint32         // FNV-1a 32-bit hash of the module bytecode/source payload
	SourceOrb *oruby.OrbFile // Non-nil when module was resolved from an .orb archive
	InlineRBS *RBSEnv        // Inline RBS annotations extracted from Ruby source comments (if source text was available)
	VM        bool           // runs as bytecode in the VM, not compiled to Go (see vmtier.go)
	VMReason  string         // what in the file needs the VM
	Bytecode  []byte         // the file's bytecode, when VM
	vmMethods []vmFileMethod // method bodies of a VM file compiled to Go (vmtier.go)
	Eval      *EvalSource    // a recorded string eval, not a requirable file
}

// EvalSource is a string eval recorded at run time (module_eval & co. with
// a string), compiled into the bundle so the runtime runs it compiled when
// the same source, file and line are evaluated (oruby-compiler -evals).
type EvalSource struct {
	Src  string `json:"src"`
	File string `json:"file"`
	Line int    `json:"line"`
	ERB  bool   `json:"erb,omitempty"`
	// Scope is the caller's local names (JSON) of an eval recorded in a
	// frame with locals (pure.EvalRecorderLocals); it is part of the key
	Scope string `json:"scope,omitempty"`
}

// EvalKey identifies a recorded eval: FNV-1a 64 of file, source and, for a
// source that says __LINE__, the line.
// The pure runtime computes the same key (pure.AotEvalKey).
func EvalKey(src, file string, line int) uint64 {
	return evalKey(src, file, line)
}

// EvalKeyScoped is EvalKey of an eval with Scope (pure.AotEvalKeyScoped).
func EvalKeyScoped(src, file string, line int, scope string) uint64 {
	if scope == "" {
		return evalKey(src, file, line)
	}
	return evalKey(src+"\x00\x01"+scope, file, line)
}

func evalKey(src, file string, line int) uint64 {
	if !strings.Contains(src, "__LINE__") {
		line = 0
	}
	h := uint64(14695981039346656037)
	add := func(s string) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
	}
	add(file)
	add("\x00" + strconv.Itoa(line) + "\x00")
	add(src)
	return h
}

// compileSource compiles Ruby source to an irep with oruby's rewrites, as
// the interpreter's loader does. When code generation fails it parses once
// more without the per-literal rewrites (frozen literals, cached regexp
// literals): huge generated tables (aws-sdk endpoint rules, marcel's MIME
// tables) overflow mruby's 16-bit jump offsets with them. compile.go's
// LoadString makes the same retry. line 0 keeps the parser's first line.
func (r *DependencyResolver) compileSource(src, filename string, line int) (oruby.MrbIrep, error) {
	compile := func(opts *oruby.PreprocessOptions) (oruby.MrbIrep, error) {
		cxt := r.mrb.MrbCcontextNew()
		defer cxt.Free()
		cxt.SetNoExec(true)
		cxt.Filename(filename)
		if line > 0 {
			cxt.SetLineNo(line)
		}
		parser, err := r.mrb.ParseStringWith(src, cxt, opts)
		if err != nil {
			return oruby.MrbIrep{}, fmt.Errorf("parsing: %w", err)
		}
		defer parser.Free()
		proc, err := r.mrb.GenerateCode(parser)
		if err != nil {
			r.mrb.ExcClear()
			return oruby.MrbIrep{}, fmt.Errorf("generating bytecode: %w", err)
		}
		return proc.IRep(), nil
	}
	irep, err := compile(nil)
	if err == nil || strings.HasPrefix(err.Error(), "parsing:") {
		return irep, err
	}
	if fb, err2 := compile(&oruby.PreprocessOptions{NoRegexpLiterals: true, NoFrozenLiterals: true}); err2 == nil {
		return fb, nil
	}
	return irep, err
}

// resolveEval compiles one recorded eval as a module of its own, with its
// file name and starting line; one that needs the VM is not compiled (the
// runtime then evaluates the source as before).
func (r *DependencyResolver) resolveEval(ev EvalSource, idx int) (*ModuleUnit, error) {
	if ev.ERB {
		canonical, _, ok := pure.AotNormalizeERB(ev.Src, ev.File)
		if !ok {
			return nil, fmt.Errorf("eval at %s:%d is not an Action View template definition", ev.File, ev.Line)
		}
		ev.Src = canonical
	}

	irep, err := r.compileSource(ev.Src, ev.File, ev.Line)
	if err != nil {
		return nil, fmt.Errorf("eval at %s:%d: %w", ev.File, ev.Line, err)
	}
	unit, err := (&Decoder{mrb: r.mrb, pureRuntime: r.pureRuntime}).Decode(irep)
	if err != nil {
		return nil, fmt.Errorf("decoding eval at %s:%d: %w", ev.File, ev.Line, err)
	}
	if ev.ERB {
		if !isERBDefinition(unit) {
			return nil, fmt.Errorf("eval at %s:%d needs a single template method definition", ev.File, ev.Line)
		}
		if observesERBMethodName(unit.Children[0]) {
			return nil, fmt.Errorf("eval at %s:%d observes its template method name", ev.File, ev.Line)
		}
	}
	mod := &ModuleUnit{
		FilePath:  fmt.Sprintf("<eval:%d>", idx),
		RelPath:   fmt.Sprintf("eval_%d.rb", idx),
		FuncName:  fmt.Sprintf("EvalModule_%d", idx),
		Root:      unit,
		LoadPaths: r.loadPaths,
		Eval:      &ev,
	}
	if err := r.markVM(mod, irep, nil); err != nil {
		return nil, err
	}
	if mod.VM {
		return nil, fmt.Errorf("eval at %s:%d needs the VM: %s", ev.File, ev.Line, mod.VMReason)
	}
	return mod, nil
}

// isERBDefinition verifies that the eval itself only defines the method
// and returns its name. The body cannot access the caller's locals.
func isERBDefinition(u *IRepUnit) bool {
	if len(u.Children) != 1 || len(u.Catch) != 0 || len(u.Instructions) != 3 || len(u.Syms) != 1 || u.Syms[0] != pure.AotERBMethodPlaceholder {
		return false
	}
	def, ret, stop := u.Instructions[0], u.Instructions[1], u.Instructions[2]
	return def.Op == OpTDEF && def.B == 0 && def.C == 0 &&
		ret.Op == OpRETURN && ret.A == def.A && stop.Op == OpSTOP
}

// Existing AOT code can fold __method__ to the declaration name. A template
// whose body observes that name stays in the VM until it can use the live name.
func observesERBMethodName(u *IRepUnit) bool {
	for _, name := range u.Syms {
		if name == "__method__" || name == "__callee__" {
			return true
		}
	}
	for _, child := range u.Children {
		if observesERBMethodName(child) {
			return true
		}
	}
	return false
}

// DependencyResolver finds and resolves all require/require_relative dependencies.
type DependencyResolver struct {
	mrb            *oruby.MrbState
	loadPaths      []string
	visited        map[string]*ModuleUnit
	orbProjectOnly bool
	orbVMFiles     []string
	orbGemFiles    []string
	boundedOrbAOT  bool
	pureRuntime    bool
	plainMrbc      bool // pure: compile .rb with plain mrbc, without oruby's rewrites
	mrbc           string
	Progress       ProgressFunc // optional; reports each extra file as it is resolved

	// Features are the names the files require (require, autoload), found or
	// not; Dynamic is set when one requires by a name only run time knows, or
	// a file came without its source (bytecode, .orb): see gems.go.
	Features map[string]bool
	Dynamic  bool
}

// NewDependencyResolver creates a resolver.
func NewDependencyResolver(mrb *oruby.MrbState, loadPaths []string) *DependencyResolver {
	return &DependencyResolver{
		mrb:       mrb,
		loadPaths: loadPaths,
		visited:   make(map[string]*ModuleUnit),
		Features:  make(map[string]bool),
	}
}

// require, require_relative and autoload :Name, "path" with a literal path
var reqRegex = regexp.MustCompile(`(?m)^\s*(require|require_relative|autoload)\s*\(?\s*(?::\w+\s*,\s*)?['"]([^'"]+)['"]\)?`)

// Resolve walks the dependency tree starting from entryFile.
func (r *DependencyResolver) Resolve(entryFile string) ([]*ModuleUnit, error) {
	absEntry, err := filepath.Abs(entryFile)
	if err != nil {
		return nil, fmt.Errorf("resolving absolute path for %s: %w", entryFile, err)
	}

	rootDir := filepath.Dir(absEntry)
	var modules []*ModuleUnit
	moduleIndex := 0

	err = r.resolveRecursive(absEntry, rootDir, &modules, &moduleIndex)
	if err != nil {
		return nil, err
	}

	return modules, nil
}

// ResolveWith resolves entryFile and additional files (and their
// dependencies) into one bundle. Extra files can be loaded at runtime with
// load/require by their absolute path. Extra files which fail to compile
// are skipped and reported in skipped.
func (r *DependencyResolver) ResolveWith(entryFile string, extra []string) (modules []*ModuleUnit, skipped []error, err error) {
	modules, err = r.Resolve(entryFile)
	if err != nil {
		return nil, nil, err
	}
	absEntry, _ := filepath.Abs(entryFile)
	rootDir := filepath.Dir(absEntry)
	for i, f := range extra {
		r.Progress.report("resolve", i+1, len(extra), f)
		abs, err := filepath.Abs(f)
		if err != nil {
			return nil, nil, err
		}
		// resolve into a separate list so a failing file leaves no partial modules
		var part []*ModuleUnit
		counter := len(modules)
		visited := make(map[string]*ModuleUnit, len(r.visited))
		for k, v := range r.visited {
			visited[k] = v
		}
		if err := r.resolveRecursive(abs, rootDir, &part, &counter); err != nil {
			r.visited = visited
			skipped = append(skipped, err)
			continue
		}
		modules = append(modules, part...)
	}
	return modules, skipped, nil
}

func (r *DependencyResolver) resolveRecursive(absPath, rootDir string, list *[]*ModuleUnit, counter *int) error {
	if _, ok := r.visited[absPath]; ok {
		return nil // already resolved
	}

	content, err := os.ReadFile(absPath)
	if err != nil {
		return fmt.Errorf("reading ruby file %s: %w", absPath, err)
	}

	if oruby.IsOrbBinary(content) {
		r.Dynamic = true
		return r.resolveOrbBytes(absPath, rootDir, content, list, counter)
	}

	var irep oruby.MrbIrep
	isBytecode := IsRiteBinary(content)
	if isBytecode {
		irep, err = r.mrb.ReadIrep(content)
		if err != nil {
			return fmt.Errorf("reading bytecode %s: %w", absPath, err)
		}
	} else if r.pureRuntime && r.plainMrbc {
		bc, err := MrbcCompile(r.mrbc, absPath)
		if err != nil {
			return err
		}
		irep, err = r.mrb.ReadIrep(bc)
		if err != nil {
			return fmt.Errorf("reading bytecode %s: %w", absPath, err)
		}
	} else {
		// Compile this file to IRep, with oruby's source rewrites (as the
		// interpreter's eval compiler does, for pure too: one Regexp per
		// literal site, frozen_string_literal, ...)
		irep, err = r.compileSource(string(content), absPath, 0)
		if err != nil {
			return fmt.Errorf("%s: %w", absPath, err)
		}
	}

	decoder := &Decoder{mrb: r.mrb, pureRuntime: r.pureRuntime}
	unit, err := decoder.Decode(irep)
	if err != nil {
		return fmt.Errorf("decoding irep for %s: %w", absPath, err)
	}

	relPath, err := filepath.Rel(rootDir, absPath)
	if err != nil {
		relPath = filepath.Base(absPath)
	}

	idx := *counter
	*counter++

	var inlineRBS *RBSEnv
	if !isBytecode {
		inlineRBS = ExtractInlineRBS(string(content), absPath)
	}
	mod := &ModuleUnit{
		FilePath:  absPath,
		RelPath:   relPath,
		FuncName:  fmt.Sprintf("FileModule_%d", idx),
		Root:      unit,
		LoadPaths: r.loadPaths,
		InlineRBS: inlineRBS,
	}

	var payload []byte
	if isBytecode {
		payload = content
	}
	if err := r.markVM(mod, irep, payload); err != nil {
		return err
	}

	r.visited[absPath] = mod
	*list = append(*list, mod)

	// Discover dependencies from bytecode instructions (and source regex if source text)
	reqs := extractUnitRequires(unit)
	if !isBytecode {
		matches := reqRegex.FindAllStringSubmatch(string(content), -1)
		for _, m := range matches {
			reqs = append(reqs, requireRef{kind: m[1], target: m[2]})
		}
		if dynamicRequireRe.Match(content) {
			r.Dynamic = true
		}
	} else {
		r.Dynamic = true
	}
	currentDir := filepath.Dir(absPath)
	seenReqs := make(map[requireRef]bool, len(reqs))

	for _, req := range reqs {
		if seenReqs[req] {
			continue
		}
		seenReqs[req] = true
		if req.kind != "require_relative" {
			r.Features[req.target] = true
			if strings.Contains(req.target, "#{") {
				r.Dynamic = true
			}
		}

		resolvedFile := ""
		if req.kind == "require_relative" {
			resolvedFile = r.findRelative(currentDir, req.target)
		} else {
			resolvedFile = r.findInLoadPaths(currentDir, req.target)
		}

		if resolvedFile != "" {
			if err := r.resolveRecursive(resolvedFile, rootDir, list, counter); err != nil {
				return err
			}
		}
	}

	return nil
}

func (r *DependencyResolver) resolveOrbBytes(absOrbPath, rootDir string, content []byte, list *[]*ModuleUnit, counter *int) error {
	orb, err := oruby.ParseOrb(absOrbPath, content)
	if err != nil {
		return fmt.Errorf("parsing orb archive %s: %w", absOrbPath, err)
	}

	orbLoadPaths := append([]string{}, r.loadPaths...)
	orbLoadPaths = append(orbLoadPaths, oruby.OrbVirtualRoot+"/0", oruby.OrbVirtualRoot+"/0/lib")
	for i := range orb.Entries {
		e := &orb.Entries[i]
		if e.Flags&oruby.OrbFlagLoadPath != 0 && e.Kind == oruby.OrbKindDir {
			orbLoadPaths = append(orbLoadPaths, oruby.OrbVirtualRoot+"/0/"+filepath.ToSlash(e.Path))
		}
	}

	// Order entries so the designated entrypoint comes first (modules[0])
	order := make([]int, 0, len(orb.Entries))
	epIdx := int(orb.Header.EntrypointIdx)
	if epIdx >= 0 && epIdx < len(orb.Entries) {
		order = append(order, epIdx)
	}
	for i := range orb.Entries {
		if i != epIdx {
			order = append(order, i)
		}
	}

	vmFiles := make(map[string]bool, len(r.orbVMFiles))
	for _, name := range r.orbVMFiles {
		entry, ok := orb.Lookup(name)
		if !ok || (entry.Kind != oruby.OrbKindMrb && entry.Kind != oruby.OrbKindRuby) {
			return fmt.Errorf("AOT VM file %q is not a Ruby entry in %s", name, absOrbPath)
		}
		if epIdx >= 0 && entry.Path == orb.Entries[epIdx].Path {
			return fmt.Errorf("AOT VM file %q is the archive entrypoint", name)
		}
		vmFiles[entry.Path] = true
	}

	gemFiles := make(map[string]bool, len(r.orbGemFiles))
	for _, name := range r.orbGemFiles {
		entry, ok := orb.Lookup(name)
		if !ok || !strings.HasPrefix(entry.Path, "gems/") || (entry.Kind != oruby.OrbKindMrb && entry.Kind != oruby.OrbKindRuby) {
			return fmt.Errorf("AOT gem file %q is not a Ruby gem entry in %s", name, absOrbPath)
		}
		if vmFiles[entry.Path] {
			return fmt.Errorf("AOT gem file %q is also selected for the VM", name)
		}
		gemFiles[entry.Path] = true
	}

	// ORUBY_AOT_NONE=1 compiles only the entrypoint: everything else runs as
	// bytecode, so a profile (pure_rbprof) sees every Ruby frame
	aotNone := os.Getenv("ORUBY_AOT_NONE") == "1"
	decoder := &Decoder{mrb: r.mrb, pureRuntime: r.pureRuntime}
	for _, i := range order {
		e := &orb.Entries[i]
		if e.Kind != oruby.OrbKindMrb && e.Kind != oruby.OrbKindRuby {
			continue
		}
		if i != epIdx && (aotNone || vmFiles[e.Path] || (r.orbProjectOnly && strings.HasPrefix(e.Path, "gems/") && !gemFiles[e.Path])) {
			continue
		}
		virtualPath := oruby.OrbVirtualRoot + "/0/" + filepath.ToSlash(e.Path)
		vfile := filepath.Join(rootDir, filepath.FromSlash(e.Path))
		if _, ok := r.visited[vfile]; ok {
			continue
		}

		payload := orb.EntryData(e)
		if r.boundedOrbAOT && len(payload) > orbAOTMaxPayloadBytes {
			if i == epIdx {
				return fmt.Errorf("Ibis archive entrypoint %q exceeds the AOT size budget", e.Path)
			}
			r.Progress.report("vm", 0, 0, e.Path)
			continue
		}
		var irep oruby.MrbIrep
		if e.Kind == oruby.OrbKindMrb || IsRiteBinary(payload) {
			irep, err = r.mrb.ReadIrep(payload)
			if err != nil {
				return fmt.Errorf("reading bytecode for %s in %s: %w", e.Path, absOrbPath, err)
			}
		} else {
			irep, err = r.compileSource(string(payload), virtualPath, 0)
			if err != nil {
				return fmt.Errorf("%s in %s: %w", e.Path, absOrbPath, err)
			}
		}

		if r.boundedOrbAOT && orbAOTCodeBytes(irep, orbAOTMaxCodeBytes) > orbAOTMaxCodeBytes {
			if i == epIdx {
				return fmt.Errorf("Ibis archive entrypoint %q exceeds the AOT size budget", e.Path)
			}
			r.Progress.report("vm", 0, 0, e.Path)
			continue
		}

		unit, err := decoder.Decode(irep)
		if err != nil {
			return fmt.Errorf("decoding irep for %s in %s: %w", e.Path, absOrbPath, err)
		}
		if r.pureRuntime {
			relocateOrbFileLiterals(unit, e.Path, virtualPath)
		}

		idx := *counter
		*counter++
		mod := &ModuleUnit{
			FilePath:  virtualPath,
			RelPath:   filepath.FromSlash(e.Path),
			FuncName:  fmt.Sprintf("FileModule_%d", idx),
			Root:      unit,
			LoadPaths: orbLoadPaths,
			Hash32:    e.Hash32,
			SourceOrb: orb,
		}
		var vmPayload []byte
		if e.Kind == oruby.OrbKindMrb || IsRiteBinary(payload) {
			vmPayload = payload
		}
		if err := r.markVM(mod, irep, vmPayload); err != nil {
			return err
		}
		r.visited[vfile] = mod
		*list = append(*list, mod)
	}
	r.visited[absOrbPath] = &ModuleUnit{FilePath: absOrbPath}
	return nil
}

// Mirror the pure ORB loader's relocation of __FILE__ literals when the
// file executes as generated Go.
func relocateOrbFileLiterals(unit *IRepUnit, from, to string) {
	for i, value := range unit.Pool {
		if path, ok := value.(string); ok && path == from {
			unit.Pool[i] = to
		}
	}
	for _, child := range unit.Children {
		relocateOrbFileLiterals(child, from, to)
	}
}

// Bound the whole tree: one generated Ruby file can contain thousands of
// small methods or one huge generated method. Payload size also covers pools.
const (
	orbAOTMaxCodeBytes    = 24 << 10
	orbAOTMaxPayloadBytes = 256 << 10
	orbAOTGroupBytes      = 2 << 20
)

func orbAOTCodeBytes(irep oruby.MrbIrep, budget int) int {
	size := irep.ILen()
	for i := 0; size <= budget && i < irep.RLen(); i++ {
		size += orbAOTCodeBytes(irep.Reps(i), budget-size)
	}
	return size
}

type requireRef struct {
	kind   string
	target string
}

// extractUnitRequires scans decoded bytecode instructions across an IRepUnit tree
// to find static require and require_relative calls, enabling dependency resolution
// directly from precompiled .mrb files without needing Ruby source text.
func extractUnitRequires(u *IRepUnit) []requireRef {
	if u == nil {
		return nil
	}
	var out []requireRef
	jumpTargets := make(map[int]bool)
	for _, ins := range u.Instructions {
		if ins.IsJump() && ins.Target >= 0 {
			jumpTargets[ins.Target] = true
		}
	}

	regStr := make(map[uint32]string)
	for _, ins := range u.Instructions {
		if jumpTargets[ins.Offset] {
			clear(regStr)
		}
		switch ins.Op {
		case OpSTRING, OpLOADL:
			if int(ins.B) < len(u.Pool) {
				if s, ok := u.Pool[ins.B].(string); ok {
					regStr[ins.A] = s
					continue
				}
			}
			delete(regStr, ins.A)
		case OpMOVE:
			if s, ok := regStr[uint32(ins.B)]; ok {
				regStr[ins.A] = s
			} else {
				delete(regStr, ins.A)
			}
		case OpDEBUG:
			// chilled string debug hint leaves register unchanged
		case OpSEND0, OpSSEND0:
			sym := ""
			if int(ins.B) < len(u.Syms) {
				sym = u.Syms[ins.B]
			}
			// frozen string literal unary -@ or .freeze preserves the string value
			if sym != "-@" && sym != "freeze" {
				delete(regStr, ins.A)
			}
		case OpSSEND, OpSEND:
			sym := ""
			if int(ins.B) < len(u.Syms) {
				sym = u.Syms[ins.B]
			}
			n := int(ins.C & 0xf)
			nk := int((ins.C >> 4) & 0xf)
			if sym == "__oruby_debug_fstring" && n == 2 && nk == 0 {
				if s, ok := regStr[ins.A+1]; ok {
					regStr[ins.A] = s
					continue
				}
			}
			if (sym == "require" || sym == "require_relative") && n == 1 && nk == 0 {
				if target, ok := regStr[ins.A+1]; ok && target != "" {
					out = append(out, requireRef{kind: sym, target: target})
				}
			}
			delete(regStr, ins.A)
		default:
			delete(regStr, ins.A)
		}
	}

	for _, child := range u.Children {
		out = append(out, extractUnitRequires(child)...)
	}
	return out
}

func candidateFiles(dir, target string) []string {
	base := filepath.Join(dir, target)
	candidates := []string{
		base,
		base + ".rb",
		base + ".mrb",
	}
	if strings.HasSuffix(target, ".rb") {
		candidates = append(candidates, strings.TrimSuffix(base, ".rb")+".mrb")
	} else if strings.HasSuffix(target, ".mrb") {
		candidates = append(candidates, strings.TrimSuffix(base, ".mrb")+".rb")
	}
	return candidates
}

func (r *DependencyResolver) findRelative(currentDir, target string) string {
	if filepath.IsAbs(target) {
		currentDir = ""
	}
	for _, c := range candidateFiles(currentDir, target) {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	return ""
}

func (r *DependencyResolver) findInLoadPaths(currentDir, target string) string {
	// First check relative to current dir
	if found := r.findRelative(currentDir, target); found != "" {
		return found
	}

	// Search load paths
	paths := append([]string{currentDir, "lib"}, r.loadPaths...)
	for _, lp := range paths {
		for _, c := range candidateFiles(lp, target) {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				abs, _ := filepath.Abs(c)
				return abs
			}
		}
	}
	return ""
}

func addPathVariants(keys *[]string, p string) {
	if p == "" {
		return
	}
	*keys = append(*keys, p)
	ext := filepath.Ext(p)
	if ext == ".rb" || ext == ".mrb" {
		noExt := strings.TrimSuffix(p, ext)
		*keys = append(*keys, noExt, noExt+".rb", noExt+".mrb")
	}
}

// CanonicalKeys generates lookup keys for the module in the require registry:
// the path keys first, then the bare-basename aliases (see KeyGroups).
func (m *ModuleUnit) CanonicalKeys() []string {
	strong, weak := m.KeyGroups()
	return append(strong, weak...)
}

// KeyGroups splits a module's registry keys into the ones that name its path
// (relative, absolute, load-path relative) and the bare-basename aliases
// ("mspec.rb" for lib/mspec/runner/mspec.rb). A registry must take every
// module's path keys before any alias: an alias that lands first would
// otherwise hide the file a `require "mspec"` really names.
func (m *ModuleUnit) KeyGroups() (strong, weak []string) {
	var keys []string
	relSlash := filepath.ToSlash(m.RelPath)
	addPathVariants(&keys, m.RelPath)
	addPathVariants(&keys, relSlash)
	addPathVariants(&keys, oruby.OrbVirtualRoot+"/0/"+relSlash)
	addPathVariants(&keys, m.FilePath)
	if strings.HasPrefix(relSlash, "lib/") {
		addPathVariants(&keys, strings.TrimPrefix(relSlash, "lib/"))
	}

	// If the file is inside any load path, add relative path to that load path!
	for _, lp := range m.LoadPaths {
		lpSlash := filepath.ToSlash(lp)
		if strings.HasPrefix(lpSlash, oruby.OrbVirtualRoot+"/") {
			if strings.HasPrefix(m.FilePath, lpSlash+"/") {
				addPathVariants(&keys, strings.TrimPrefix(m.FilePath, lpSlash+"/"))
			}
			continue
		}
		absLP, err := filepath.Abs(lp)
		if err == nil {
			if rel, err := filepath.Rel(absLP, m.FilePath); err == nil && !strings.HasPrefix(rel, "..") {
				addPathVariants(&keys, rel)
				addPathVariants(&keys, filepath.ToSlash(rel))
			}
		}
	}

	// Base name: "bar.rb", "bar.mrb", and "bar"
	var aliases []string
	base := filepath.Base(m.RelPath)
	if base != m.RelPath {
		addPathVariants(&aliases, base)
	}

	return keys, aliases
}

// featureList is the names the program requires, sorted.
func (r *DependencyResolver) featureList() []string {
	out := make([]string, 0, len(r.Features))
	for f := range r.Features {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}
