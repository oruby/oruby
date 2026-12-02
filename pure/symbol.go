// MrbSym and the symbol table.
// Port of: src/symbol.c, include/mruby/presym.h (not needed: ids are per state)

package pure

// MrbSym is an interned symbol (mrb_sym). 0 is the null symbol. Symbol ids
// are private to a State: a .mrb file stores symbols by name, so nothing in
// the bytecode depends on the numbering (presym ids only matter to C code).
type MrbSym uint32

// SymbolTable interns names (symbol.c). It is not goroutine-safe, as the
// State that owns it.
type SymbolTable struct {
	names []string // index = sym; names[0] = "" (null symbol)
	ids   map[string]MrbSym
}

func newSymbolTable() *SymbolTable {
	return &SymbolTable{names: []string{""}, ids: make(map[string]MrbSym, 1024)}
}

// Intern returns the symbol for name, creating it on first use.
func (t *SymbolTable) Intern(name string) MrbSym {
	if s, ok := t.ids[name]; ok {
		return s
	}
	s := MrbSym(len(t.names))
	t.names = append(t.names, name)
	t.ids[name] = s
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
	if s, ok := t.ids[string(b)]; ok { // no allocation for the lookup
		return s
	}
	return t.Intern(string(b))
}

// Check returns the symbol for name if it exists (mrb_intern_check).
func (t *SymbolTable) Check(name string) (MrbSym, bool) {
	s, ok := t.ids[name]
	return s, ok
}

// Name returns the name of sym ("" for the null symbol or an unknown id).
func (t *SymbolTable) Name(sym MrbSym) string {
	if int(sym) < len(t.names) {
		return t.names[sym]
	}
	return ""
}

// Len is the number of symbols, the null one included.
func (t *SymbolTable) Len() int { return len(t.names) }

func Sym_aref(mrb *MrbState) MrbSym { return mrb.sym.aref }

func Sym_aset(mrb *MrbState) MrbSym { return mrb.sym.aset }

// knownSyms are names the interpreter looks up while running, interned
// once at Open (mruby's presym, MRB_SYM): a string-keyed map lookup per use
// would show in the profile.
type knownSyms struct {
	initialize, initializeCopy, respondToMissing, methodMissing MrbSym
	aref, aset, add, sub, mul, div, eq, lt, le, gt, ge          MrbSym
	hash, eqlP, toA, coerce, inherited, exception, new, errinfo MrbSym
	uminus, lastMatch                                           MrbSym
}

func (k *knownSyms) intern(t *SymbolTable) {
	*k = knownSyms{
		initialize: t.Intern("initialize"), initializeCopy: t.Intern("initialize_copy"),
		respondToMissing: t.Intern("respond_to_missing?"), methodMissing: t.Intern("method_missing"),
		aref: t.Intern("[]"), aset: t.Intern("[]="), add: t.Intern("+"), sub: t.Intern("-"),
		mul: t.Intern("*"), div: t.Intern("/"), eq: t.Intern("=="), lt: t.Intern("<"),
		le: t.Intern("<="), gt: t.Intern(">"), ge: t.Intern(">="),
		hash: t.Intern("hash"), eqlP: t.Intern("eql?"), toA: t.Intern("to_a"), coerce: t.Intern("coerce"),
		inherited: t.Intern("inherited"), exception: t.Intern("exception"), new: t.Intern("new"),
		errinfo: t.Intern("$!"), uminus: t.Intern("-@"), lastMatch: t.Intern("$~"),
	}
}

// symInspect renders :name, quoting when the name is not a plain symbol.
func symInspect(name string) string {
	if symbolSimple(name) {
		return ":" + name
	}
	return ":" + StrInspect([]byte(name))
}

func symbolSimple(s string) bool {
	switch s {
	case "+", "-", "*", "/", "%", "**", "==", "===", "!=", "<", "<=", ">", ">=", "<=>",
		"<<", ">>", "!", "~", "+@", "-@", "[]", "[]=", "=~", "!~", "&", "|", "^":
		return true
	}
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '@' {
		i = 1
		if len(s) > 1 && s[1] == '@' {
			i = 2
		}
	} else if s[0] == '$' {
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
