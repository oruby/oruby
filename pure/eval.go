package pure

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	if s.closed.Load() {
		return nil, errors.New("eval compiler is closed")
	}
	if filename == "" {
		filename = "(eval)"
	}
	if line <= 0 {
		line = 1
	}
	key := evalCacheKey{
		filename: filename,
		line:     line,
		sum:      sha256.Sum256([]byte(src)),
	}
	if cached, ok := s.cache.Load(key); ok {
		return cached.([]byte), nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.cache.Load(key); ok {
		return cached.([]byte), nil
	}

	bin, err := s.compileLocked(src, filename, line)
	if err != nil {
		// Retry once if the coprocess died unexpectedly.
		if s.cmd == nil {
			bin, err = s.compileLocked(src, filename, line)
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

func (s *SubprocessEvalCompiler) compileLocked(src, filename string, line int) ([]byte, error) {
	if err := s.ensureStartedLocked(); err != nil {
		return nil, err
	}

	var hdr [4]byte
	writeChunk := func(b []byte) error {
		binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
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

	if err := writeChunk([]byte(src)); err != nil {
		s.stopLocked()
		return nil, err
	}
	if err := writeChunk([]byte(filename)); err != nil {
		s.stopLocked()
		return nil, err
	}
	binary.BigEndian.PutUint32(hdr[:], uint32(line))
	if _, err := s.stdin.Write(hdr[:]); err != nil {
		s.stopLocked()
		return nil, err
	}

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
	return mrb.evalStringWithUpper(src, filename, line, self, targetClass, nil)
}

func (mrb *MrbState) evalStringWithUpper(src, filename string, line int, self Value, targetClass *RClass, upper *RProc) (Value, error) {
	comp := mrb.EvalCompiler()
	if comp == nil {
		return nilValue, errors.New("eval with string requires an EvalCompiler (set ORUBY_EVAL_COMPILER or call SetEvalCompiler)")
	}
	if filename == "" {
		filename = "(eval)"
	}
	if line <= 0 {
		line = 1
	}
	bin, err := comp.Compile(src, filename, line)
	if err != nil {
		return nilValue, &RubyError{
			mrb: mrb,
			exc: mrb.newExc(mrb.scriptError, err.Error()).basic(),
		}
	}
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		return nilValue, err
	}
	if targetClass == nil {
		targetClass = mrb.objectClass
	}
	p := mrb.procAlloc(lb.Irep)
	p.tc = targetClass
	p.upper = upper
	p.flags |= procScope
	return mrb.CallProcUnder(p, self, targetClass, nil)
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
