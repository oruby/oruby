// MrbSym and the symbol table.
// Port of: src/symbol.c, include/mruby/presym.h (not needed: ids are per state)

package pure

import (
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/oruby/oruby/internal/ucd"
)

// MrbSym is an interned symbol (mrb_sym). 0 is the null symbol. Symbol ids
// are private to a State (or shared across States in a SharedRuntime): a .mrb
// file stores symbols by name, so nothing in the bytecode depends on the
// numbering (presym ids only matter to C code).
type MrbSym uint32

// SymbolTable interns names (symbol.c). Unshared instances are not
// goroutine-safe; shared instances (newSharedSymbolTable) are safe for
// concurrent Intern/Name/Check/Len across multiple MrbState workers.
type SymbolTable struct {
	shared   bool
	mu       sync.RWMutex
	namesPtr atomic.Pointer[[]string]
	names    []string // index = sym; names[0] = "" (null symbol)
	ids      map[string]MrbSym
}

func newSymbolTable() *SymbolTable {
	return &SymbolTable{names: []string{""}, ids: make(map[string]MrbSym, 1024)}
}

func newSharedSymbolTable() *SymbolTable {
	t := &SymbolTable{
		shared: true,
		names:  []string{""},
		ids:    make(map[string]MrbSym, 4096),
	}
	ns := t.names
	t.namesPtr.Store(&ns)
	return t
}

// Intern returns the symbol for name, creating it on first use.
func (t *SymbolTable) Intern(name string) MrbSym {
	if !t.shared {
		if s, ok := t.ids[name]; ok {
			return s
		}
		s := MrbSym(len(t.names))
		t.names = append(t.names, name)
		t.ids[name] = s
		return s
	}
	t.mu.RLock()
	s, ok := t.ids[name]
	t.mu.RUnlock()
	if ok {
		return s
	}
	t.mu.Lock()
	if s, ok = t.ids[name]; ok {
		t.mu.Unlock()
		return s
	}
	s = MrbSym(len(t.names))
	t.names = append(t.names, name)
	t.ids[name] = s
	ns := t.names
	t.namesPtr.Store(&ns)
	t.mu.Unlock()
	return s
}

// SymString returns the name of sym.
func (mrb *MrbState) SymString(sym MrbSym) string {
	return mrb.Name(sym)
}

// SymName returns the name of sym.
func (mrb *MrbState) SymName(sym MrbSym) string {
	return mrb.Name(sym)
}

// InternBytes interns a byte slice; the bytes are copied.
func (t *SymbolTable) InternBytes(b []byte) MrbSym {
	if !t.shared {
		if s, ok := t.ids[string(b)]; ok { // no allocation for the lookup
			return s
		}
		return t.Intern(string(b))
	}
	t.mu.RLock()
	s, ok := t.ids[string(b)]
	t.mu.RUnlock()
	if ok {
		return s
	}
	return t.Intern(string(b))
}

// Check returns the symbol for name if it exists (mrb_intern_check).
func (t *SymbolTable) Check(name string) (MrbSym, bool) {
	if !t.shared {
		s, ok := t.ids[name]
		return s, ok
	}
	t.mu.RLock()
	s, ok := t.ids[name]
	t.mu.RUnlock()
	return s, ok
}

// Name returns the name of sym ("" for the null symbol or an unknown id).
func (t *SymbolTable) Name(sym MrbSym) string {
	if !t.shared {
		if int(sym) < len(t.names) {
			return t.names[sym]
		}
		return ""
	}
	names := *t.namesPtr.Load()
	if int(sym) < len(names) {
		return names[sym]
	}
	return ""
}

// Len is the number of symbols, the null one included.
func (t *SymbolTable) Len() int {
	if !t.shared {
		return len(t.names)
	}
	return len(*t.namesPtr.Load())
}

func Sym_aref(mrb *MrbState) MrbSym { return mrb.sym.aref }

func Sym_aset(mrb *MrbState) MrbSym { return mrb.sym.aset }

// knownSyms are names the interpreter looks up while running, interned
// once at Open (mruby's presym, MRB_SYM): a string-keyed map lookup per use
// would show in the profile.
type knownSyms struct {
	initialize, initializeCopy, respondToMissing, methodMissing MrbSym
	respondTo                                                   MrbSym
	aref, aset, add, sub, mul, div, eq, neq, lt, le, gt, ge     MrbSym
	eqq, cmp, orubyCaseEqual                                    MrbSym
	hash, eqlP, toA, coerce, inherited, exception, new, errinfo MrbSym
	uminus, lastMatch, toS, stdout, defout, stdoutConst         MrbSym
	definedIvar                                                 MrbSym
	anonKwrest, anonRest                                        MrbSym
	methodAdded, singletonMethodAdded                           MrbSym
	constMissing                                                MrbSym
}

func (k *knownSyms) intern(t *SymbolTable) {
	*k = knownSyms{
		initialize: t.Intern("initialize"), initializeCopy: t.Intern("initialize_copy"),
		respondTo: t.Intern("respond_to?"), respondToMissing: t.Intern("respond_to_missing?"), methodMissing: t.Intern("method_missing"),
		methodAdded: t.Intern("method_added"), singletonMethodAdded: t.Intern("singleton_method_added"),
		constMissing: t.Intern("const_missing"),
		aref:         t.Intern("[]"), aset: t.Intern("[]="), add: t.Intern("+"), sub: t.Intern("-"),
		mul: t.Intern("*"), div: t.Intern("/"), eq: t.Intern("=="), neq: t.Intern("!="), lt: t.Intern("<"),
		le: t.Intern("<="), gt: t.Intern(">"), ge: t.Intern(">="),
		eqq: t.Intern("==="), cmp: t.Intern("<=>"), orubyCaseEqual: t.Intern("__oruby_case_equal"),
		hash: t.Intern("hash"), eqlP: t.Intern("eql?"), toA: t.Intern("to_a"), coerce: t.Intern("coerce"),
		inherited: t.Intern("inherited"), exception: t.Intern("exception"), new: t.Intern("new"),
		errinfo: t.Intern("$!"), uminus: t.Intern("-@"), lastMatch: t.Intern("$~"), stdout: t.Intern("$stdout"), defout: t.Intern("$>"), stdoutConst: t.Intern("STDOUT"), toS: t.Intern("to_s"),
		definedIvar: t.Intern("__defined_ivar?"), anonKwrest: t.Intern("**"), anonRest: t.Intern("*"),
	}
}

// symInspect renders :name, quoting when the name is not a plain symbol.
func symInspect(name string) string {
	if symbolSimple(name) {
		return ":" + name
	}
	return ":" + StrInspect([]byte(name))
}

// symbolLabel reports whether Hash#inspect writes the key s: as s and a
// colon: not a "=" name, an operator or a variable, which `{s: 1}` cannot say.
func symbolLabel(s string) bool {
	if !symbolSimple(s) || s[len(s)-1] == '=' {
		return false
	}
	c := s[0]
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func symbolSimple(s string) bool {
	switch s {
	case "+", "-", "*", "/", "%", "**", "==", "===", "!=", "<", "<=", ">", ">=", "<=>",
		"<<", ">>", "!", "~", "+@", "-@", "[]", "[]=", "=~", "!~", "&", "|", "^", "`":
		return true
	}
	if s == "" {
		return false
	}
	for i, r := range s {
		if r >= utf8.RuneSelf && !ucd.Printable(r) || r == utf8.RuneError && s[i] != 0xef {
			return false
		}
	}
	i := 0
	if s[0] == '@' {
		i = 1
		if len(s) > 1 && s[1] == '@' {
			i = 2
		}
	} else if s[0] == '$' {
		if len(s) == 2 {
			switch s[1] {
			case '!', '@', '&', '`', '\'', '+', '~', '=', '/', '\\', ',', ';', '.', '<', '>', '_', '*', '$', '?', ':', '"', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
				return true
			}
		}
		if len(s) == 3 && s[1] == '-' {
			c := s[2]
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' {
				return true
			}
		}
		i = 1
	}
	if i >= len(s) {
		return false
	}
	if c := s[i]; !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80) {
		return false
	}
	for j := i; j < len(s); j++ {
		c := s[j]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80 {
			continue
		}
		if j == len(s)-1 && i == 0 && (c == '?' || c == '!' || c == '=') {
			continue
		}
		return false
	}
	return true
}

func (mrb *MrbState) symArg(v Value) MrbSym {
	if v.IsSym() {
		return v.Sym()
	}
	return mrb.InternBytes(v.Bytes())
}

// nameArg is a method's name argument v, a Symbol, a String or an object with
// #to_str (rb_check_id); false after raising for anything else.
func (mrb *MrbState) nameArg(v Value) (MrbSym, bool) {
	if v.IsSym() {
		return v.Sym(), true
	}
	return mrb.nameArgStr(v)
}

func (mrb *MrbState) nameArgStr(v Value) (MrbSym, bool) {
	if v.Type() != MrbTTString {
		s := mrb.tryConvert(v, MrbTTString, "String", "to_str")
		if mrb.exc != nil {
			return 0, false
		}
		if s.IsNil() {
			mrb.Raisef(mrb.typeError, "%s is not a symbol nor a string", mrb.inspectString(v))
			return 0, false
		}
		v = s
	}
	return mrb.InternBytes(v.Bytes()), true
}
