package pure

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// EvalCompiler compiles Ruby source code into RITE bytecode (.mrb bytes).
// Plugging a custom implementation (for example, SubprocessEvalCompiler backed
// by `orubyc --eval-server` or a future pure-Go Prism+codegen backend) enables
// Kernel#eval, Module#class_eval/#module_eval, and BasicObject#instance_eval
// with string arguments in pure-Go ORuby runtimes.
type EvalCompiler interface {
	Compile(src, filename string, line int) ([]byte, error)
}

var (
	defaultEvalMu       sync.RWMutex
	defaultEvalCompiler EvalCompiler
	envEvalOnce         sync.Once
	envEvalCompiler     EvalCompiler
)

// SetDefaultEvalCompiler sets the process-wide fallback EvalCompiler used by
// MrbStates that do not have a per-state compiler configured.
func SetDefaultEvalCompiler(c EvalCompiler) {
	defaultEvalMu.Lock()
	defaultEvalCompiler = c
	defaultEvalMu.Unlock()
}

// DefaultEvalCompiler returns the process-wide EvalCompiler, lazily
// constructing a SubprocessEvalCompiler if ORUBY_EVAL_COMPILER is set.
func DefaultEvalCompiler() EvalCompiler {
	defaultEvalMu.RLock()
	c := defaultEvalCompiler
	defaultEvalMu.RUnlock()
	if c != nil {
		return c
	}
	envEvalOnce.Do(func() {
		if bin := os.Getenv("ORUBY_EVAL_COMPILER"); bin != "" {
			envEvalCompiler = NewSubprocessEvalCompiler(bin)
		}
	})
	return envEvalCompiler
}

// SetEvalCompiler sets the EvalCompiler for this MrbState.
func (mrb *MrbState) SetEvalCompiler(c EvalCompiler) {
	mrb.evalCompiler = c
}

// EvalCompiler returns this MrbState's EvalCompiler, falling back to
// DefaultEvalCompiler().
func (mrb *MrbState) EvalCompiler() EvalCompiler {
	if mrb.evalCompiler != nil {
		return mrb.evalCompiler
	}
	return DefaultEvalCompiler()
}

type evalCacheKey struct {
	filename string
	line     int
	sum      [sha256.Size]byte
	scope    string
}

// SubprocessEvalCompiler compiles Ruby source strings by talking to a persistent
// `orubyc --eval-server` child process over stdin/stdout and caching compiled
// RITE bytecode across all MrbState workers.
type SubprocessEvalCompiler struct {
	binPath string
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
	closed  atomic.Bool
	cache   sync.Map // evalCacheKey -> []byte
}

// NewSubprocessEvalCompiler creates an EvalCompiler backed by `<binPath> --eval-server`.
// The subprocess is started lazily on first Compile call.
func NewSubprocessEvalCompiler(binPath string) *SubprocessEvalCompiler {
	return &SubprocessEvalCompiler{binPath: binPath}
}

// Compile compiles src at filename:line into RITE bytecode, returning cached
// bytes on repeated identical inputs.
func (s *SubprocessEvalCompiler) Compile(src, filename string, line int) ([]byte, error) {
	return s.compile(src, filename, line, "")
}

// CompileWithLocals compiles against the caller's lexical scopes, ordered
// from innermost to outermost. Each entry keeps the original register index.
func (s *SubprocessEvalCompiler) CompileWithLocals(src, filename string, line int, scopes [][]string) ([]byte, error) {
	scope, err := json.Marshal(scopes)
	if err != nil {
		return nil, err
	}
	return s.compile(src, filename, line, string(scope))
}

func (s *SubprocessEvalCompiler) compile(src, filename string, line int, scope string) ([]byte, error) {
	if s.closed.Load() {
		return nil, errors.New("eval compiler is closed")
	}
	key := makeEvalCacheKey(src, filename, line, scope)
	if cached, ok := s.cache.Load(key); ok {
		return cached.([]byte), nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.cache.Load(key); ok {
		return cached.([]byte), nil
	}

	bin, err := s.compileLocked(src, key.filename, key.line, scope)
	if err != nil {
		// Retry once if the coprocess died unexpectedly.
		if s.cmd == nil {
			bin, err = s.compileLocked(src, key.filename, key.line, scope)
		}
	}
	if err != nil {
		return nil, err
	}
	s.cache.Store(key, bin)
	return bin, nil
}

func (s *SubprocessEvalCompiler) ensureStartedLocked() error {
	if s.cmd != nil {
		return nil
	}
	cmd := exec.Command(s.binPath, "--eval-server")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("orubyc --eval-server stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("orubyc --eval-server stdout: %w", err)
	}
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = evalServerAttr()
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return fmt.Errorf("start %s --eval-server: %w", s.binPath, err)
	}
	s.cmd = cmd
	s.stdin = stdin
	s.stdout = bufio.NewReader(stdout)
	return nil
}

func (s *SubprocessEvalCompiler) stopLocked() {
	if s.stdin != nil {
		_ = s.stdin.Close()
		s.stdin = nil
	}
	if s.cmd != nil {
		_ = s.cmd.Wait()
		s.cmd = nil
	}
	s.stdout = nil
}

func (s *SubprocessEvalCompiler) compileLocked(src, filename string, line int, scope string) ([]byte, error) {
	if err := s.ensureStartedLocked(); err != nil {
		return nil, err
	}

	var hdr [4]byte
	writeChunk := func(b []byte, flags uint32) error {
		binary.BigEndian.PutUint32(hdr[:], uint32(len(b))|flags)
		if _, err := s.stdin.Write(hdr[:]); err != nil {
			return err
		}
		if len(b) > 0 {
			if _, err := s.stdin.Write(b); err != nil {
				return err
			}
		}
		return nil
	}

	flags := uint32(0)
	if scope != "" {
		flags = 1 << 31
	}
	if err := writeChunk([]byte(src), flags); err != nil {
		s.stopLocked()
		return nil, err
	}
	if err := writeChunk([]byte(filename), 0); err != nil {
		s.stopLocked()
		return nil, err
	}
	binary.BigEndian.PutUint32(hdr[:], uint32(line))
	if _, err := s.stdin.Write(hdr[:]); err != nil {
		s.stopLocked()
		return nil, err
	}

	if scope != "" {
		if err := writeChunk([]byte(scope), 0); err != nil {
			s.stopLocked()
			return nil, err
		}
	}

	return s.readResponseLocked()
}

// Prism runs the Prism parser in the child process (PrismParser): the
// request internal/evalserver describes. Unlike eval code, its results are
// not cached.
func (s *SubprocessEvalCompiler) Prism(op, arg int, src, opts []byte) ([]byte, error) {
	if s.closed.Load() {
		return nil, errors.New("eval compiler is closed")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.prismLocked(op, arg, src, opts)
	if err != nil && s.cmd == nil {
		out, err = s.prismLocked(op, arg, src, opts) // the process died: once more
		if err != nil && s.cmd == nil {
			// an eval compiler older than Prism requests ends at one
			return nil, fmt.Errorf("%w (%s ended: is it older than this runtime? Ripper needs a matching oruby-evalc)", err, s.binPath)
		}
	}
	return out, err
}

func (s *SubprocessEvalCompiler) prismLocked(op, arg int, src, opts []byte) ([]byte, error) {
	if err := s.ensureStartedLocked(); err != nil {
		return nil, err
	}
	buf := make([]byte, 0, 16+len(src)+len(opts))
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(src))|1<<30)
	buf = append(buf, src...)
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(opts)))
	buf = append(buf, opts...)
	buf = binary.BigEndian.AppendUint32(buf, uint32(op))
	buf = binary.BigEndian.AppendUint32(buf, uint32(int32(arg)))
	if _, err := s.stdin.Write(buf); err != nil {
		s.stopLocked()
		return nil, err
	}
	return s.readResponseLocked()
}

// readResponseLocked reads a response frame: the payload, or the error the
// server reported.
func (s *SubprocessEvalCompiler) readResponseLocked() ([]byte, error) {
	var hdr [4]byte
	status, err := s.stdout.ReadByte()
	if err != nil {
		s.stopLocked()
		return nil, fmt.Errorf("eval-server read status: %w", err)
	}
	if _, err := io.ReadFull(s.stdout, hdr[:]); err != nil {
		s.stopLocked()
		return nil, fmt.Errorf("eval-server read length: %w", err)
	}
	plen := binary.BigEndian.Uint32(hdr[:])
	payload := make([]byte, plen)
	if plen > 0 {
		if _, err := io.ReadFull(s.stdout, payload); err != nil {
			s.stopLocked()
			return nil, fmt.Errorf("eval-server read payload: %w", err)
		}
	}
	if status != 0 {
		return nil, errors.New(string(payload))
	}
	return payload, nil
}

// Close shuts down the underlying --eval-server subprocess, if running.
func (s *SubprocessEvalCompiler) Close() error {
	s.closed.Store(true)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	return nil
}

// EvalString compiles src via the configured EvalCompiler and executes it with
// self as the receiver and targetClass as the definee (defaults to Object).
func (mrb *MrbState) EvalString(src, filename string, line int, self Value, targetClass *RClass) (Value, error) {
	return mrb.evalStringWithUpper(src, filename, line, self, targetClass, nil, false)
}

// EvalRecorder, when set, receives the source, filename and line of every
// string eval (to compile them ahead of time: oruby-compiler -evals).
var EvalRecorder func(src, filename string, line int)

// EvalRecorderLocals, when set, receives the class_eval strings evaluated
// in a frame with locals that do not depend on that frame, with the frame's
// local names (scope, for AotEvalKeyScoped).
var EvalRecorderLocals func(src, filename string, line int, scope string)

// evalSyntaxError is the SyntaxError for err, the eval compiler's.
func (mrb *MrbState) evalSyntaxError(err error) error {
	return mrb.rubyError(mrb.newExc(mrb.syntaxError, strings.TrimSuffix(err.Error(), " (SyntaxError)")).basic())
}

func (mrb *MrbState) evalStringWithUpper(src, filename string, line int, self Value, targetClass *RClass, upper *RProc, addNesting bool) (Value, error) {
	if EvalRecorder != nil {
		EvalRecorder(src, filename, line)
	}
	if filename == "" {
		filename = "(eval)"
	}
	if fn, ok := mrb.compiledEvals[AotEvalKey(src, filename, max(line, 1))]; ok {
		return mrb.runCompiledEval(fn, self, targetClass, upper, 0)
	}
	comp := mrb.EvalCompiler()
	if comp == nil {
		return nilValue, errors.New("eval with string requires an EvalCompiler (set ORUBY_EVAL_COMPILER or call SetEvalCompiler)")
	}
	bin, err := comp.Compile(src, filename, line)
	if err != nil {
		return nilValue, mrb.evalSyntaxError(err)
	}
	ir, err := mrb.loadSharedOrPrivateIrep("eval", bin)
	if err != nil {
		return nilValue, err
	}
	if targetClass == nil {
		targetClass = mrb.objectClass
	}
	p := mrb.procAlloc(ir)
	p.tc = targetClass
	p.upper = upper
	if upper != nil {
		escapeProc(upper)
	}
	p.flags |= procScope
	if addNesting {
		p.flags |= procNesting
	}
	return mrb.CallProcUnder(p, self, targetClass, nil)
}

// evalFromRubyCaller makes existing caller locals available as upvars.
func (mrb *MrbState) evalFromRubyCaller(src, file string, line int, self Value) (Value, error) {
	return mrb.evalWithCallerLocals(src, file, line, self, nil, nil)
}

// evalWithCallerLocals evaluates src with the calling Ruby frame's local
// variables visible and assignable, as MRI's eval, class_eval and
// instance_eval of a string do. targetClass nil is Kernel#eval (the caller's
// scope); otherwise def and constants go to targetClass and self is self
// (class_eval, instance_eval), with the caller's lexical scopes after it. A
// string compiled into the program (compiledEvals), or a caller without
// locals, takes evalStringWithUpper with upper.
func (mrb *MrbState) evalWithCallerLocals(src, file string, line int, self Value, targetClass *RClass, upper *RProc) (Value, error) {
	c := mrb.c
	idx := c.ci
	if !mrb.frameless() {
		idx--
	}
	if targetClass != nil && len(mrb.compiledERB) != 0 &&
		(upper == nil || len(upper.refinements) == 0) && (idx < 0 || len(c.cis[idx].refinementScope()) == 0) {
		if canonical, name, ok := AotNormalizeERB(src, file); ok {
			if fn := mrb.compiledERB[AotERBKey(canonical, file, line)]; fn != nil {
				if os.Getenv("IBIS_TRACE_COMPILED_ERB") == "1" {
					fmt.Fprintln(os.Stderr, "Ibis compiled ERB:", file)
				}
				if callProfEnabled {
					callProfNote("compiled ERB: " + file)
				}
				return mrb.runCompiledEval(fn, self, targetClass, upper, mrb.Intern(name))
			}
		}
	}
	var callerProc *RProc
	for i := idx; i >= 0; i-- {
		if c.cis[i].proc != nil && c.cis[i].proc.irep != nil {
			callerProc = c.cis[i].proc
			break
		}
	}
	fallback := func() (Value, error) {
		if targetClass == nil {
			return mrb.evalStringWithUpper(src, file, line, self, mrb.objectClass, callerProc, false)
		}
		return mrb.evalStringWithUpper(src, file, line, self, targetClass, upper, true)
	}
	// without an eval compiler, a compiled entry is still looked up with
	// the caller's locals below
	comp, haveComp := mrb.EvalCompiler().(interface {
		CompileWithLocals(string, string, int, [][]string) ([]byte, error)
	})
	for ; idx >= 0; idx-- {
		ci := c.cis[idx]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		var scopes [][]string
		hasLocal := false
		for p := ci.proc; p != nil && p.irep != nil; p = p.upper {
			if p.irep.Nlocals < 1 {
				break
			}
			names := make([]string, int(p.irep.Nlocals)-1)
			for i, sym := range p.irep.Lv {
				names[i] = mrb.Name(sym)
				hasLocal = hasLocal || names[i] != ""
			}
			scopes = append(scopes, names)
			if p.isScope() && p.env == nil {
				break
			}
		}
		// Kernel#eval compiles against the caller's frame even without
		// locals: its $~ is the caller's (procBindingEval below)
		if !hasLocal && targetClass != nil {
			break
		}
		if !hasLocal {
			// a string compiled into the program runs compiled, as before
			if _, ok := mrb.compiledEvals[AotEvalKey(src, cmp.Or(file, "(eval)"), max(line, 1))]; ok {
				return fallback()
			}
		}
		var scopeKey string
		if targetClass != nil {
			// a class_eval string recorded in a frame with the same locals,
			// checked not to depend on that frame (evalUsesOuterLocals)
			b, _ := json.Marshal(scopes)
			scopeKey = string(b)
			if fn, ok := mrb.compiledEvals[AotEvalKeyScoped(src, cmp.Or(file, "(eval)"), max(line, 1), scopeKey)]; ok {
				return mrb.runCompiledEval(fn, self, targetClass, upper, 0)
			}
		}
		// Method definitions in Action View templates cannot capture the
		// caller's locals. The compiler verifies the recorded root before
		// admitting it to the template table.
		if EvalRecorder != nil && targetClass != nil {
			if _, _, ok := AotNormalizeERB(src, file); ok {
				EvalRecorder(src, file, line)
			}
		}
		if !haveComp {
			return fallback()
		}
		bin, err := comp.CompileWithLocals(src, file, line, scopes)
		if err != nil {
			return nilValue, mrb.evalSyntaxError(err)
		}
		ir, err := mrb.loadSharedOrPrivateIrep("eval", bin)
		if err != nil {
			return nilValue, err
		}
		if EvalRecorderLocals != nil && targetClass != nil && !mrb.evalUsesOuterLocals(ir, 0) {
			if _, _, erb := AotNormalizeERB(src, file); !erb {
				// it runs the same compiled without the caller's frame
				EvalRecorderLocals(src, file, line, scopeKey)
			}
		}
		p := mrb.procAlloc(ir)
		if targetClass == nil {
			mrb.defTargetFor(ci)
		}
		p.upper, p.env, p.tc = ci.proc, mrb.ciEnv(ci), ci.tc
		if ci.proc != nil {
			escapeProc(ci.proc)
		}
		p.flags |= procScope
		if targetClass == nil {
			p.flags |= procBindingEval // $~ is the caller's, as MRI's eval
		}
		escapeEnv(p.env)
		for outer := p.upper; outer != nil; outer = outer.upper {
			escapeEnv(outer.env)
		}
		if targetClass != nil {
			p.tc = targetClass
			p.flags |= procNesting
			return mrb.CallProcUnder(p, self, targetClass, nil)
		}
		return mrb.CallProc(p, self, nil, nil)
	}
	return fallback()
}

// evalUsesOuterLocals reports whether eval'd code ir, at block depth depth
// in the eval, may depend on the frame it was evaluated in: its locals,
// block, method (super, __method__), $~ or binding. Method and class bodies
// have no outer locals.
func (mrb *MrbState) evalUsesOuterLocals(ir *Irep, depth int) bool {
	ins, ok := rawInsns(ir)
	if !ok {
		return true
	}
	nested := make([]bool, len(ir.Reps)) // children with a scope of their own
	for _, in := range ins {
		switch in.Op {
		case OpGETUPVAR, OpSETUPVAR:
			if int(in.C) >= depth {
				return true
			}
		case OpTDEF, OpSDEF:
			if int(in.C) < len(nested) {
				nested[in.C] = true
			}
		case OpMETHOD, OpEXEC:
			if int(in.B) < len(nested) {
				nested[in.B] = true
			}
		case OpSUPER, OpARGARY, OpBLKPUSH, OpGETSV, OpSETSV:
			// the caller's method, block or $~/$_
			return true
		}
	}
	// a name that reaches the frame, called or passed as a Symbol
	// (send(:binding), method(:local_variables)), or a send by name
	for _, sym := range ir.Syms {
		name := mrb.Name(sym)
		if len(name) >= 2 && name[0] == '$' && strings.ContainsRune("~_&`'+123456789", rune(name[1])) {
			return true // frame-local $~ and $_, and the match variables
		}
		switch name {
		case "binding", "eval", "local_variables", "local_variable_get", "local_variable_set", "local_variable_defined?",
			"block_given?", "iterator?", "__method__", "__callee__", "class_eval", "module_eval", "instance_eval",
			"send", "__send__", "public_send", "method", "instance_method":
			return true
		}
	}
	for i, ch := range ir.Reps {
		if !nested[i] && mrb.evalUsesOuterLocals(ch, depth+1) {
			return true
		}
	}
	return false
}

type bindingData struct {
	self   Value
	proc   *RProc
	env    *REnv
	tc     *RClass
	scopes [][]string
}

// addLocals gives the binding new local variables, nil at first. They are in
// a scope of their own inside the frame's, as in MRI: the frame and the
// other bindings of it do not see them.
func (mrb *MrbState) addLocals(b *bindingData, names []MrbSym) {
	ir := &Irep{Nlocals: uint16(len(names) + 1), Nregs: uint16(len(names) + 1), Lv: names}
	p := mrb.procAlloc(ir)
	p.upper, p.env, p.tc = b.proc, b.env, b.tc
	p.flags |= procScope | procBindingEval | procBindingScope
	e := &REnv{n: len(names) + 1, tc: b.tc}
	e.tt = MrbTTEnv
	if b.env != nil {
		e.cxt, e.mid = b.env.cxt, b.env.mid
	}
	e.heap = make([]Value, e.n)
	for i := range e.heap {
		e.heap[i] = nilValue
	}
	e.heap[0] = b.self
	mrb.registerObj(&e.RBasic)
	escapeEnv(e)
	scope := make([]string, len(names))
	for i, n := range names {
		scope[i] = mrb.Name(n)
	}
	b.proc, b.env, b.scopes = p, e, append([][]string{scope}, b.scopes...)
}

func localVariableName(n string) bool {
	return n != "" && (n[0] == '_' || n[0] >= 'a' && n[0] <= 'z' || n[0] >= 0x80)
}

func (b *bindingData) gcMark(mark func(Value)) {
	mark(b.self)
	if b.proc != nil {
		mark(b.proc.val)
	}
	if b.env != nil {
		mark(b.env.val)
	}
	if b.tc != nil {
		mark(b.tc.val)
	}
}

// slot finds local name in the binding's scopes: scope 0 is proc's locals in
// env, scope k the locals of proc.upper^k, kept in proc.upper^(k-1)'s env.
func (b *bindingData) slot(name string) (*REnv, int, bool) {
	env, q := b.env, b.proc
	for _, names := range b.scopes {
		if env == nil {
			break
		}
		for i, n := range names {
			if n == name {
				return env, i + 1, true
			}
		}
		if q == nil {
			break
		}
		env, q = q.env, q.upper
	}
	return nil, 0, false
}

// localNames lists the binding's local variables, innermost scope first,
// each once (Binding#local_variables).
func (b *bindingData) localNames() []string {
	var out []string
	seen := map[string]bool{}
	for _, names := range b.scopes {
		for _, n := range names {
			if seen[n] || !localVariableName(n) {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// procBinding is Proc#binding: the frame p was made in, its locals (the
// outer procs' scopes, in p.env) and the self p runs with. A proc with no
// bytecode (a Go or compiled one) gives a binding of its self only.
func (mrb *MrbState) procBinding(p *RProc) *bindingData {
	self := procSelf(p)
	up := p.upper
	if p.irep == nil || up == nil || up.irep == nil || p.env == nil {
		tc := p.tc
		if tc == nil {
			tc = mrb.objectClass
		}
		return &bindingData{self: self, tc: tc}
	}
	var scopes [][]string
	for q := up; q != nil && q.irep != nil; q = q.upper {
		if q.irep.Nlocals < 1 {
			break
		}
		names := make([]string, int(q.irep.Nlocals)-1)
		for i, sym := range q.irep.Lv {
			names[i] = mrb.Name(sym)
		}
		scopes = append(scopes, names)
		if q.isScope() && q.env == nil {
			break
		}
	}
	escapeEnv(p.env)
	for outer := up.upper; outer != nil; outer = outer.upper {
		escapeEnv(outer.env)
	}
	tc := p.env.tc
	if tc == nil {
		tc = p.tc
	}
	return &bindingData{self: self, proc: up, env: p.env, tc: tc, scopes: scopes}
}

func (mrb *MrbState) captureBinding(self Value) *bindingData {
	c := mrb.c
	idx := c.ci
	if !mrb.frameless() {
		idx--
	}
	for ; idx >= 0; idx-- {
		ci := c.cis[idx]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		mrb.defTargetFor(ci)
		var scopes [][]string
		for p := ci.proc; p != nil && p.irep != nil; p = p.upper {
			if p.irep.Nlocals < 1 {
				break
			}
			names := make([]string, int(p.irep.Nlocals)-1)
			for i, sym := range p.irep.Lv {
				names[i] = mrb.Name(sym)
			}
			scopes = append(scopes, names)
			if p.isScope() && p.env == nil {
				break
			}
		}
		env := mrb.ciEnv(ci)
		escapeEnv(env)
		for outer := ci.proc.upper; outer != nil; outer = outer.upper {
			escapeEnv(outer.env)
		}
		if ci.proc != nil {
			escapeProc(ci.proc)
		}
		return &bindingData{
			self:   self,
			proc:   ci.proc,
			env:    env,
			tc:     ci.tc,
			scopes: scopes,
		}
	}
	return &bindingData{self: self, tc: mrb.objectClass}
}

func (mrb *MrbState) evalInBinding(bd *bindingData, src, file string, line int) (Value, error) {
	// a string compiled into the program runs compiled; such an entry,
	// recorded without locals, serves only a frame without any
	if !scopesHaveLocals(bd.scopes) {
		if _, ok := mrb.compiledEvals[AotEvalKey(src, cmp.Or(file, "(eval)"), max(line, 1))]; ok {
			return mrb.EvalString(src, file, line, bd.self, bd.tc)
		}
	}
	comp, ok := mrb.EvalCompiler().(interface {
		CompileWithLocals(string, string, int, [][]string) ([]byte, error)
	})
	if !ok {
		return mrb.EvalString(src, file, line, bd.self, bd.tc)
	}
	// compiled against the binding's frame even without locals, so that $~
	// is the frame's (procBindingEval)
	compile := func() (*Irep, error) {
		bin, err := comp.CompileWithLocals(src, file, line, bd.scopes)
		if err != nil {
			return nil, mrb.evalSyntaxError(err)
		}
		return mrb.loadSharedOrPrivateIrep("eval", bin)
	}
	ir, err := compile()
	if err != nil {
		return nilValue, err
	}
	// variables the code makes stay in the binding: they become its own and
	// the code is compiled to use those
	var made []MrbSym
	for _, sym := range ir.Lv {
		if sym != 0 && localVariableName(mrb.Name(sym)) {
			made = append(made, sym)
		}
	}
	if len(made) > 0 {
		mrb.addLocals(bd, made)
		if ir, err = compile(); err != nil {
			return nilValue, err
		}
	}
	if bd.proc == nil || bd.env == nil || len(bd.scopes) == 0 {
		return mrb.EvalString(src, file, line, bd.self, bd.tc)
	}
	p := mrb.procAlloc(ir)
	p.upper, p.env, p.tc = bd.proc, bd.env, bd.tc
	p.flags |= procScope | procBindingEval
	return mrb.CallProc(p, bd.self, nil, nil)
}

// AotEvalKey identifies a string eval compiled ahead of time: FNV-1a 64 of
// file, source and, for a source that says __LINE__, the line (as the
// compiler's EvalKey). Any other source compiles the same at every line, and
// the line may differ from the recorded one: a caller that takes it from
// caller_locations (class_attribute, delegate) gets the method's or block's
// line from a compiled frame.
func AotEvalKey(src, file string, line int) uint64 {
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

func scopesHaveLocals(scopes [][]string) bool {
	for _, sc := range scopes {
		for _, n := range sc {
			if n != "" {
				return true
			}
		}
	}
	return false
}

// AotEvalKeyScoped is AotEvalKey of an eval made in a frame with the local
// names scope (JSON, innermost first): the same source parses differently
// with other locals.
func AotEvalKeyScoped(src, file string, line int, scope string) uint64 {
	if scope == "" {
		return AotEvalKey(src, file, line)
	}
	return AotEvalKey(src+"\x00\x01"+scope, file, line)
}

// AotSetCompiledEvals installs the string evals a compiled bundle carries
// (oruby-compiler -evals): an eval of the same source, file and line runs
// compiled instead of being compiled to bytecode.
func (mrb *MrbState) AotSetCompiledEvals(m map[uint64]AotFunc) {
	if mrb.compiledEvals == nil {
		mrb.compiledEvals = make(map[uint64]AotFunc, len(m))
	}
	for k, fn := range m {
		mrb.compiledEvals[k] = fn
	}
}

// runCompiledEval runs a compiled string eval as the bytecode would run:
// self, defs into targetClass (public by default), and constants looked up
// from targetClass and then the lexical scopes of upper.
func (mrb *MrbState) runCompiledEval(fn AotFunc, self Value, targetClass *RClass, upper *RProc, mid MrbSym) (Value, error) {
	mrb.AotInit()
	if targetClass == nil {
		targetClass = mrb.objectClass
	}
	cref := &AotCref{Class: targetClass.Value()}
	tail := cref
	// the caller's lexical scopes, as vmConstGet walks them
	for p := upper; p != nil; p = p.upper {
		if !p.isScope() || p.flags&procEvalTarget != 0 {
			continue
		}
		tc := p.targetClass()
		if tc == nil {
			continue
		}
		if tc == mrb.objectClass {
			break
		}
		tail.Up = &AotCref{Class: tc.Value()}
		tail = tail.Up
	}
	cx := &AotCtx{Cref: cref, DefTarget: targetClass.Value(), Mid: mid}
	sc := mrb.AotScopePush(targetClass.Value(), false)
	res, err := fn(mrb, self, nil, nilValue, cx, nil)
	mrb.AotScopePop(sc)
	if err != nil {
		mrb.AotLocalJumpCheck()
		return res, mrb.AotBoundaryErr()
	}
	return res, nil
}

func parseEvalArgs(mrb *MrbState, args []Value) (src, filename string, line int, err error) {
	v, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
	if err != nil {
		return "", "", 0, err
	}
	src = v.String()
	filename = "(eval)"
	line = 1
	if len(args) >= 2 && !args[1].IsNil() {
		fv, err := mrb.convertType(args[1], MrbTTString, "String", "to_str")
		if err != nil {
			return "", "", 0, err
		}
		filename = fv.String()
	}
	if len(args) >= 3 && !args[2].IsNil() {
		iv, err := mrb.convertType(args[2], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return "", "", 0, err
		}
		line = int(iv.Int())
	}
	return src, filename, line, nil
}
