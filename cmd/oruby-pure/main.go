//go:build oruby_pure

// Command oruby-pure runs Ruby programs on the pure-Go ORuby runtime (pure/),
// compiling Ruby source via a sibling oruby-evalc subprocess (or
// ORUBY_EVAL_COMPILER).
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"

	_ "github.com/oruby/oruby/gem/base64"
	_ "github.com/oruby/oruby/gem/bigdecimal"
	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/env"
	_ "github.com/oruby/oruby/gem/erubi"
	_ "github.com/oruby/oruby/gem/http"
	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	_ "github.com/oruby/oruby/gem/json"
	_ "github.com/oruby/oruby/gem/marshal"
	_ "github.com/oruby/oruby/gem/nethttp"
	_ "github.com/oruby/oruby/gem/process"
	_ "github.com/oruby/oruby/gem/racc"
	_ "github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	_ "github.com/oruby/oruby/gem/signal"
	_ "github.com/oruby/oruby/gem/socket"
	_ "github.com/oruby/oruby/gem/stdlib"
	_ "github.com/oruby/oruby/gem/strscan"
	_ "github.com/oruby/oruby/gem/time"
	_ "github.com/oruby/oruby/gem/uri"
	_ "github.com/oruby/oruby/gem/yaml"
	_ "github.com/oruby/oruby/gem/zlibgo"

	"github.com/oruby/oruby/pure"
)

type options struct {
	script     string
	eLines     []string
	scriptArgs []string

	checkSyntax bool
	debug       bool
	mrbfile     bool
	version     bool
	showVersion bool
	verbose     int // -1 unset (defaults to 1/false), 0 nil, 1 false, 2 true
	libs        []string
	incs        []string
	dashN       bool
	dashP       bool
	dashA       bool
	dashL       bool
	xflag       bool
	xdir        string
	chdirs      []string
	warnCats    [][2]string // -W:category and -W:no-category: name, "true" or ""
}

// warnCategory takes the argument of a -W that names a category
func (o *options) warnCategory(s string) bool {
	cat, ok := strings.CutPrefix(s, ":")
	if !ok {
		return false
	}
	on := "true"
	if name, no := strings.CutPrefix(cat, "no-"); no {
		cat, on = name, ""
	}
	o.warnCats = append(o.warnCats, [2]string{cat, on})
	return true
}

func newOptions() *options {
	return &options{verbose: -1}
}

func progName() string {
	if len(os.Args) > 0 {
		return os.Args[0]
	}
	return "oruby-pure"
}

func fatal(class, format string, a ...any) {
	fmt.Fprintf(os.Stderr, "%s: %s (%s)\n", progName(), fmt.Sprintf(format, a...), class)
	os.Exit(1)
}

func (o *options) parse(args []string) ([]string, error) {
	i := 0
	next := func(rest string) (string, bool) {
		if rest != "" {
			return rest, true
		}
		if i+1 < len(args) {
			i++
			return args[i], true
		}
		return "", false
	}
	for ; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			i++
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			break
		}
		if arg[1] == '-' {
			if err := o.parseLong(arg); err != nil {
				return nil, err
			}
			continue
		}
		s := arg[1:]
	cluster:
		for len(s) > 0 {
			c := s[0]
			s = s[1:]
			switch c {
			case 'a':
				o.dashA = true
			case 'b':
				o.mrbfile = true
			case 'c':
				o.checkSyntax = true
			case 'd':
				o.debug = true
				o.verbose = 2
			case 'l':
				o.dashL = true
			case 'n':
				o.dashN = true
			case 'p':
				o.dashP = true
			case 'v':
				o.showVersion = true
				o.verbose = 2
			case 'w':
				o.verbose = 2
			case 'W':
				switch s {
				case "":
					o.verbose = 2
				case "0":
					o.verbose = 0
				case "1":
					o.verbose = 1
				case "2":
					o.verbose = 2
				default:
					if !o.warnCategory(s) {
						return nil, fmt.Errorf("invalid option -W%s", s)
					}
				}
				break cluster
			case 'e':
				v, ok := next(s)
				if !ok {
					return nil, fmt.Errorf("no code specified for -e")
				}
				o.eLines = append(o.eLines, v)
				break cluster
			case 'r':
				if v, ok := next(s); ok {
					o.libs = append(o.libs, v)
				}
				break cluster
			case 'I':
				if v, ok := next(s); ok {
					wd, wdErr := os.Getwd()
					for _, entry := range filepath.SplitList(v) {
						if entry == "" {
							continue
						}
						if !filepath.IsAbs(entry) && wdErr == nil {
							entry = filepath.Join(wd, entry)
						}
						o.incs = append(o.incs, filepath.ToSlash(entry))
					}
				}
				break cluster
			case 'C':
				v, ok := next(s)
				if !ok {
					return nil, fmt.Errorf("Can't chdir")
				}
				o.chdirs = append(o.chdirs, v)
				break cluster
			case 'x':
				o.xflag = true
				o.xdir = s
				break cluster
			default:
				return nil, fmt.Errorf("invalid option -%c", c)
			}
		}
	}
	return args[i:], nil
}

func (o *options) parseLong(arg string) error {
	switch arg {
	case "--version":
		o.version = true
		return nil
	case "--disable-gems", "--disable=gems":
		return nil
	default:
		return fmt.Errorf("invalid option %s", arg)
	}
}

// parseShebang reads Ruby switches from a #!...ruby line, matching MRI's
// moreswitches behaviour (e.g. `#!ruby -w`, `#!/usr/bin/env ruby -w`, and
// after `-x`).
func (o *options) parseShebang(line []byte) error {
	line = bytes.TrimRight(line, "\r\n")
	if !bytes.HasPrefix(line, []byte("#!")) {
		return nil
	}
	idx := bytes.Index(line[2:], []byte("ruby"))
	if idx < 0 {
		return nil
	}
	rest := string(line[2+idx+4:])
	// Skip the remainder of the token containing "ruby" (e.g. oruby-pure, ruby4.1).
	j := 0
	for j < len(rest) && rest[j] != ' ' && rest[j] != '\t' {
		j++
	}
	tokens := strings.Fields(rest[j:])
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "--" || len(tok) < 2 || tok[0] != '-' {
			break
		}
		if tok[1] == '-' {
			switch tok {
			case "--disable-gems", "--disable=gems":
				continue
			default:
				return fmt.Errorf("invalid option %s", tok)
			}
		}
		s := tok[1:]
		next := func(rem string) (string, bool) {
			if rem != "" {
				return rem, true
			}
			if i+1 < len(tokens) {
				i++
				return tokens[i], true
			}
			return "", false
		}
	cluster:
		for len(s) > 0 {
			c := s[0]
			s = s[1:]
			switch c {
			case 'a':
				o.dashA = true
			case 'b':
				o.mrbfile = true
			case 'c':
				o.checkSyntax = true
			case 'd':
				o.debug = true
				o.verbose = 2
			case 'l':
				o.dashL = true
			case 'n':
				o.dashN = true
			case 'p':
				o.dashP = true
			case 'v':
				o.verbose = 2
			case 'w':
				o.verbose = 2
			case 'W':
				switch s {
				case "", "2":
					o.verbose = 2
				case "0":
					o.verbose = 0
				case "1":
					o.verbose = 1
				default:
					if !o.warnCategory(s) {
						return fmt.Errorf("invalid option -W%s", s)
					}
				}
				break cluster
			case 'I':
				if v, ok := next(s); ok {
					wd, wdErr := os.Getwd()
					for _, entry := range filepath.SplitList(v) {
						if entry == "" {
							continue
						}
						if !filepath.IsAbs(entry) && wdErr == nil {
							entry = filepath.Join(wd, entry)
						}
						o.incs = append(o.incs, filepath.ToSlash(entry))
					}
				}
				break cluster
			case 'e', 'r', 'C', 'x':
				// MRI ignores these on the #! line (script is already chosen).
				break cluster
			default:
				return fmt.Errorf("invalid option -%c", c)
			}
		}
	}
	return nil
}

func findEvalCompiler() (string, error) {
	if p := os.Getenv("ORUBY_EVAL_COMPILER"); p != "" {
		if !strings.ContainsRune(p, filepath.Separator) {
			if lp, err := exec.LookPath(p); err == nil {
				if abs, aerr := filepath.Abs(lp); aerr == nil {
					return abs, nil
				}
				return lp, nil
			}
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if abs, aerr := filepath.Abs(p); aerr == nil {
				return abs, nil
			}
			return p, nil
		}
		return "", fmt.Errorf("ORUBY_EVAL_COMPILER %q not found", p)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot locate executable to find oruby-evalc: %v (set ORUBY_EVAL_COMPILER)", err)
	}
	candidates := []string{filepath.Join(filepath.Dir(exe), "oruby-evalc")}
	if realExe, rerr := filepath.EvalSymlinks(exe); rerr == nil && realExe != exe {
		candidates = append(candidates, filepath.Join(filepath.Dir(realExe), "oruby-evalc"))
	}
	for _, cand := range candidates {
		if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
			return cand, nil
		}
	}
	return "", fmt.Errorf("cannot find eval compiler: place oruby-evalc beside %s or set ORUBY_EVAL_COMPILER", exe)
}

var rubyShebang = regexp.MustCompile(`^#!.*ruby`)

// stripToRubyLine drops text before the first #!...ruby line (-x); dropped
// lines become empty lines so line numbers match the original file. It also
// returns the byte offset in src where the #!...ruby line starts.
func stripToRubyLine(src []byte) (stripped []byte, startOff int, ok bool) {
	lines := bytes.SplitAfter(src, []byte("\n"))
	off := 0
	for i, l := range lines {
		if rubyShebang.Match(l) {
			var b bytes.Buffer
			for j := 0; j < i; j++ {
				b.WriteByte('\n')
			}
			for _, rest := range lines[i:] {
				b.Write(rest)
			}
			return b.Bytes(), off, true
		}
		off += len(l)
	}
	return nil, 0, false
}

func firstLine(src []byte) []byte {
	if i := bytes.IndexByte(src, '\n'); i >= 0 {
		return src[:i]
	}
	return src
}

// dataOffset returns the byte offset in src where DATA starts (immediately
// after a line containing __END__), and the byte offset of the __END__ line
// itself, or (-1, -1) if src has no __END__ marker.
func dataOffset(src []byte) (dataStart, endLineStart int) {
	pos := 0
	inDoc := false
	for pos < len(src) {
		nl := bytes.IndexByte(src[pos:], '\n')
		var line []byte
		var nextPos int
		if nl >= 0 {
			line = src[pos : pos+nl]
			nextPos = pos + nl + 1
		} else {
			line = src[pos:]
			nextPos = len(src)
		}
		trimmedCR := bytes.TrimSuffix(line, []byte("\r"))
		if inDoc {
			if bytes.Equal(trimmedCR, []byte("=end")) ||
				(bytes.HasPrefix(trimmedCR, []byte("=end")) && len(trimmedCR) > 4 && (trimmedCR[4] == ' ' || trimmedCR[4] == '\t')) {
				inDoc = false
			}
		} else {
			if bytes.Equal(trimmedCR, []byte("=begin")) ||
				(bytes.HasPrefix(trimmedCR, []byte("=begin")) && len(trimmedCR) > 6 && (trimmedCR[6] == ' ' || trimmedCR[6] == '\t')) {
				inDoc = true
			} else if bytes.Equal(trimmedCR, []byte("__END__")) {
				return nextPos, pos
			}
		}
		pos = nextPos
	}
	return -1, -1
}

// splitBeginBlocks moves top-level BEGIN { ... } blocks out of src for -n/-p
// loops, blanking them in body (keeping newlines so line numbers stay intact).
func splitBeginBlocks(src []byte) (begins, body []byte) {
	if !bytes.Contains(src, []byte("BEGIN")) {
		return nil, src
	}
	body = append([]byte(nil), src...)
	var b bytes.Buffer
	i := 0
	n := len(src)
	for i < n {
		switch src[i] {
		case '#':
			for i < n && src[i] != '\n' {
				i++
			}
		case '\'':
			i++
			for i < n && src[i] != '\'' {
				if src[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
		case '"':
			i++
			for i < n && src[i] != '"' {
				if src[i] == '\\' && i+1 < n {
					i++
				}
				i++
			}
			if i < n {
				i++
			}
		default:
			if i+5 <= n && string(src[i:i+5]) == "BEGIN" &&
				(i == 0 || !isIdentChar(src[i-1])) &&
				(i+5 == n || !isIdentChar(src[i+5])) {
				j := i + 5
				for j < n && (src[j] == ' ' || src[j] == '\t') {
					j++
				}
				if j < n && src[j] == '{' {
					start := i
					depth := 0
					k := j
					for k < n {
						switch src[k] {
						case '#':
							for k < n && src[k] != '\n' {
								k++
							}
						case '\'':
							k++
							for k < n && src[k] != '\'' {
								if src[k] == '\\' && k+1 < n {
									k++
								}
								k++
							}
							if k < n {
								k++
							}
						case '"':
							k++
							for k < n && src[k] != '"' {
								if src[k] == '\\' && k+1 < n {
									k++
								}
								k++
							}
							if k < n {
								k++
							}
						case '{':
							depth++
							k++
						case '}':
							depth--
							k++
							if depth == 0 {
								b.Write(src[start:k])
								b.WriteString("; ")
								for m := start; m < k; m++ {
									if body[m] != '\n' {
										body[m] = ' '
									}
								}
								i = k
								goto nextChar
							}
						default:
							k++
						}
					}
				}
			}
			i++
		}
	nextChar:
	}
	return b.Bytes(), body
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

const dashLMethods = `module Kernel
  def print(*args) = $stdout.print(*args)
  module_function :print
end
`

const dashNMethods = `module Kernel
  def chomp(*args) = ($_ = args.empty? ? $_.chomp($/) : $_.chomp(*args))
  def chop = ($_ = $_.chop)
  def sub(*args, &blk) = ($_ = $_.sub(*args, &blk))
  def gsub(*args, &blk) = ($_ = $_.gsub(*args, &blk))
  module_function :chomp, :chop, :sub, :gsub
end
`

func loopWrap(src []byte, o *options) []byte {
	if _, endLine := dataOffset(src); endLine >= 0 {
		src = src[:endLine]
	}
	begins, body := splitBeginBlocks(src)
	var b bytes.Buffer
	b.Write(begins)
	b.WriteString("while gets;")
	if o.dashL {
		b.WriteString("$_.chomp!($/);")
	}
	if o.dashA {
		b.WriteString("$F = $; ? $_.split($;) : $_.split;")
	}
	b.Write(body)
	b.WriteString("\n")
	if o.dashP {
		b.WriteString("$stdout.print($_)\n")
	}
	b.WriteString("end\n")
	return b.Bytes()
}

func main() {
	exitCode := 0
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "%s: panic: %v\n%s", progName(), r, debug.Stack())
			os.Exit(2)
		}
		pure.ExitProcess(exitCode)
	}()
	exitCode = run()
}

func run() int {
	o := newOptions()
	rest, err := o.parse(os.Args[1:])
	if err != nil {
		fatal("RuntimeError", "%s", err.Error())
	}

	mrb := pure.Open()
	defer mrb.Close()
	mrb.SignalDefaults()

	if o.showVersion || o.version {
		desc, derr := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("RUBY_DESCRIPTION"))
		if derr == nil && desc.IsString() {
			fmt.Fprintln(os.Stdout, desc.String())
		}
		if o.version {
			return 0
		}
	}

	if len(o.eLines) == 0 {
		if len(rest) == 0 {
			if o.showVersion {
				return 0
			}
			o.script = "-"
		} else {
			o.script, rest = rest[0], rest[1:]
		}
	}
	o.script = filepath.ToSlash(o.script)
	o.scriptArgs = rest

	// Resolve eval compiler before -C / -xdir changes the working directory.
	compPath, compErr := findEvalCompiler()

	for _, dir := range append(o.chdirs, o.xdir) {
		if dir != "" {
			if err := os.Chdir(dir); err != nil {
				fatal("Errno::ENOENT", "Can't chdir to %s", dir)
			}
		}
	}

	var src []byte
	var origSrc []byte
	cmdline := "-e"
	switch {
	case len(o.eLines) > 0:
		src = []byte(strings.Join(o.eLines, "\n"))
	case o.script == "-":
		cmdline = "-"
		src, err = io.ReadAll(os.Stdin)
		if err != nil {
			fatal("LoadError", "%v", err)
		}
	default:
		cmdline = o.script
		src, err = os.ReadFile(o.script)
		if err != nil {
			if os.IsNotExist(err) {
				fatal("LoadError", "No such file or directory -- %s", o.script)
			}
			fatal("LoadError", "%v -- %s", err, o.script)
		}
	}
	origSrc = src
	isOrb := len(o.eLines) == 0 && pure.IsOrbBinary(src)
	isBytecode := len(o.eLines) == 0 && !isOrb && (o.mrbfile || pure.IsRiteBinary(src))
	strippedStart := 0
	if len(o.eLines) == 0 && !isOrb && !isBytecode {
		if o.xflag || (bytes.HasPrefix(src, []byte("#!")) && !rubyShebang.Match(firstLine(src))) {
			stripped, startOff, ok := stripToRubyLine(src)
			if !ok {
				fatal("LoadError", "no Ruby script found in input")
			}
			src = stripped
			strippedStart = startOff
		}
		if err := o.parseShebang(firstLine(origSrc[strippedStart:])); err != nil {
			fatal("RuntimeError", "%s", err.Error())
		}
	}

	var comp *pure.SubprocessEvalCompiler
	if compErr == nil {
		comp = pure.NewSubprocessEvalCompiler(compPath)
		defer comp.Close()
		mrb.SetEvalCompiler(comp)
	} else if !isOrb && !isBytecode {
		fatal("RuntimeError", "%s", compErr.Error())
	}

	// Syntax check only (-c): compile via eval-compiler and exit without executing.
	if o.checkSyntax {
		if isOrb || isBytecode {
			fmt.Fprintln(os.Stdout, "Syntax OK")
			return 0
		}
		checkSrc := src
		if o.dashL {
			if _, err := mrb.EvalString(dashLMethods, "<internal:dash_l>", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
				code, _ := mrb.ReportException(cmdline, err)
				return code
			}
		}

		if o.dashN || o.dashP {
			checkSrc = loopWrap(checkSrc, o)
		}
		if len(bytes.TrimSpace(checkSrc)) > 0 {
			if _, cerr := comp.Compile(string(checkSrc), cmdline, 1); cerr != nil {
				fmt.Fprintf(os.Stderr, "%s: %s (SyntaxError)\n", progName(), strings.TrimSuffix(cerr.Error(), " (SyntaxError)"))
				return 1
			}
		}
		fmt.Fprintln(os.Stdout, "Syntax OK")
		return 0
	}

	// Globals and constants.
	argv := mrb.Value(o.scriptArgs)
	mrb.DefineGlobalConst("ARGV", argv)
	mrb.GVSet(mrb.Intern("$*"), argv)

	progVal := mrb.StrNew(cmdline)
	mrb.GVSet(mrb.Intern("$0"), progVal)
	mrb.GVSet(mrb.Intern("$PROGRAM_NAME"), progVal)

	mrb.SetGV("$DEBUG", o.debug)
	mrb.SetGV("$-d", o.debug)
	var verboseVal pure.Value
	switch o.verbose {
	case 0:
		verboseVal = pure.NilValue()
	case 2:
		verboseVal = pure.BoolValue(true)
	default:
		verboseVal = pure.FalseValue()
	}
	mrb.GVSet(mrb.Intern("$VERBOSE"), verboseVal)
	mrb.GVSet(mrb.Intern("$-v"), verboseVal)
	mrb.GVSet(mrb.Intern("$-w"), verboseVal)
	for _, c := range o.warnCats {
		// one this Ruby does not know is no error, as in MRI
		_, _ = mrb.Funcall(mrb.ModuleGet("Warning").Value(), "[]=", mrb.SymbolValue(mrb.Intern(c[0])), mrb.BoolValue(c[1] != ""))
	}

	mrb.SetGV("$-a", o.dashA)
	mrb.SetGV("$-l", o.dashL)
	mrb.SetGV("$-p", o.dashP)
	if o.dashL {
		rs := mrb.GetGV("$/")
		mrb.GVSet(mrb.Intern("$\\"), rs)
	}

	if len(o.incs) > 0 {
		lp := mrb.GetGV("$LOAD_PATH")
		incVals := make([]pure.Value, len(o.incs))
		for i, inc := range o.incs {
			incVals[i] = mrb.StrNew(inc)
		}
		if _, err := mrb.FuncallArgv(lp, mrb.Intern("unshift"), incVals, nil); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			return code
		}
	}

	for _, lib := range o.libs {
		if _, err := mrb.Funcall(mrb.TopSelf(), "require", mrb.StrNew(lib)); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			return code
		}
	}

	if o.dashL {
		if _, err := mrb.EvalString(dashLMethods, "<internal:dash_l>", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			return code
		}
	}

	if o.dashN || o.dashP {
		if _, err := mrb.EvalString(dashNMethods, "<internal:dash_n>", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			return code
		}
	}

	// DATA: opened just past the __END__ line (for files and stdin, not -e).
	var stdinDataFile *os.File
	defer func() {
		if stdinDataFile != nil {
			_ = stdinDataFile.Close()
		}
	}()
	if len(o.eLines) == 0 && !isOrb && !isBytecode {
		if relOff, _ := dataOffset(origSrc[strippedStart:]); relOff >= 0 {
			fileOff := strippedStart + relOff
			if o.script == "-" {
				tmpf, terr := os.CreateTemp("", "oruby-pure-data-*")
				if terr != nil {
					fatal("RuntimeError", "cannot create DATA stream: %v", terr)
				}
				_ = os.Remove(tmpf.Name())
				if _, werr := tmpf.Write(origSrc[fileOff:]); werr != nil {
					_ = tmpf.Close()
					fatal("RuntimeError", "cannot write DATA stream: %v", werr)
				}
				if _, serr := tmpf.Seek(0, io.SeekStart); serr != nil {
					_ = tmpf.Close()
					fatal("RuntimeError", "cannot seek DATA stream: %v", serr)
				}
				stdinDataFile = tmpf
				dataIO, derr := mrb.Funcall(mrb.ClassGet("IO").Value(), "for_fd", pure.IntValue(int64(tmpf.Fd())), mrb.StrNew("r"))
				if derr != nil {
					code, _ := mrb.ReportException(cmdline, derr)
					return code
				}
				mrb.DefineGlobalConst("DATA", dataIO)
			} else {
				f, ferr := mrb.Funcall(mrb.ClassGet("File").Value(), "open", mrb.StrNew(o.script), mrb.StrNew("r"))
				if ferr != nil {
					code, _ := mrb.ReportException(cmdline, ferr)
					return code
				}
				if _, serr := mrb.Funcall(f, "seek", pure.IntValue(int64(fileOff))); serr != nil {
					code, _ := mrb.ReportException(cmdline, serr)
					return code
				}
				mrb.DefineGlobalConst("DATA", f)
			}
		}
	}

	if o.dashL {
		if _, err := mrb.EvalString(dashLMethods, "<internal:dash_l>", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			return code
		}
	}

	switch {
	case isOrb:
		orb, oerr := mrb.MountOrbBytes(cmdline, src)
		if oerr != nil {
			code, _ := mrb.ReportException(cmdline, oerr)
			mrb.FlushOutput()
			return code
		}
		if ep, ok := orb.ResolveEntrypoint(cmdline); ok {
			if _, err = mrb.ExecuteOrbEntry(orb, ep); err != nil {
				code, _ := mrb.ReportException(cmdline, err)
				mrb.FlushOutput()
				return code
			}
		}
	case isBytecode:
		if _, err = mrb.LoadIrepBytes(src); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			mrb.FlushOutput()
			return code
		}
	default:
		if o.dashN || o.dashP {
			src = loopWrap(src, o)
		} else if len(o.eLines) > 0 && len(bytes.TrimSpace(src)) == 0 {
			return mrb.FinishProgram(cmdline)
		}
		if len(src) == 0 {
			src = []byte("nil")
		}
		if _, err = mrb.EvalString(string(src), cmdline, 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
			code, _ := mrb.ReportException(cmdline, err)
			mrb.FlushOutput()
			return code
		}
	}
	code := mrb.FinishProgram(cmdline)
	mrb.FlushOutput()
	return code
}
