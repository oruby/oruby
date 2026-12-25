package marshal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"math/big"
	"strconv"
	"strings"

	rt "github.com/oruby/oruby/rt"
)

type byteSource interface {
	Read([]byte) (int, error)
}

// rubyReader reads from a Ruby IO (or anything with read)
type rubyReader struct {
	mrb    *rt.MrbState
	object rt.Value
}

func (r *rubyReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	value, err := rt.Funcall(r.mrb, r.object, "read", len(p))
	if err != nil {
		return 0, err
	}
	if value.IsNil() {
		return 0, io.EOF
	}
	if value.Type() != rt.MrbTTString {
		return 0, rt.ETypeError("IO#read must return String or nil")
	}
	if rubyByteLen(value) > len(p) {
		return 0, rt.EArgumentError("IO#read returned more bytes than requested")
	}
	data := rubyBytes(value)
	if len(data) == 0 {
		return 0, io.EOF
	}
	return copy(p, data), nil
}

// reader follows MRI's marshal.c (r_object0 & co.). An object is "partial"
// while its contents are read: a link to it then gets it as it is, and the
// load proc and freeze: run once it is complete (r_leave).
type reader struct {
	mrb     *rt.MrbState
	source  byteSource
	buf     []byte
	pos     int
	fromIO  bool
	objects []rt.Value
	partial map[uintptr]bool
	symbols []rt.MrbSym
	nodes   int
	depth   int
	read    int64
	scratch [8]byte  // reused by header, tag, and integer reads
	proc    rt.Value // Marshal.load(src, proc)
	freeze  bool     // Marshal.load(src, freeze: true)
	feSym   rt.MrbSym
	encs    map[string]rt.Value
}

func loadValue(mrb *rt.MrbState, source byteSource) (rt.Value, error) {
	return loadValueWith(mrb, source, rt.Nil, false, false)
}

func loadBytesWith(mrb *rt.MrbState, data []byte, proc rt.Value, freeze bool) (rt.Value, error) {
	if !mrb.GCDisabled() {
		mrb.GCDisable()
		defer mrb.GCEnable()
	}
	r := &reader{mrb: mrb, buf: data, proc: proc, freeze: freeze}
	if len(data) < 2 {
		r.read = int64(len(data))
		return rt.Nil, r.short()
	}
	r.pos = 2
	r.read = 2
	if data[0] != 4 || data[1] > 8 {
		return rt.Nil, rt.ETypeError("incompatible marshal file format (can't be read)\n\tformat version 4.8 required; %d.%d given", data[0], data[1])
	}
	return r.object()
}

func loadValueWith(mrb *rt.MrbState, source byteSource, proc rt.Value, freeze, fromIO bool) (rt.Value, error) {
	if !mrb.GCDisabled() {
		mrb.GCDisable()
		defer mrb.GCEnable()
	}
	r := &reader{mrb: mrb, source: source, fromIO: fromIO, proc: proc, freeze: freeze}
	header := r.scratch[:2]
	if err := r.full(header); err != nil {
		return rt.Nil, err
	}
	if header[0] != 4 || header[1] > 8 {
		return rt.Nil, rt.ETypeError("incompatible marshal file format (can't be read)\n\tformat version 4.8 required; %d.%d given", header[0], header[1])
	}
	return r.object()
}

func (r *reader) short() error {
	if r.fromIO {
		return rt.EError("EOFError", "end of file reached")
	}
	return rt.EArgumentError("marshal data too short")
}

func (r *reader) full(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if int64(len(data)) > int64(maxInputBytes)-r.read {
		return rt.ERangeError("Marshal input exceeds size limit")
	}
	if r.buf != nil {
		avail := len(r.buf) - r.pos
		if avail < len(data) {
			copy(data[:avail], r.buf[r.pos:])
			r.pos = len(r.buf)
			r.read += int64(avail)
			return r.short()
		}
		copy(data, r.buf[r.pos:r.pos+len(data)])
		r.pos += len(data)
		r.read += int64(len(data))
		return nil
	}
	n, err := io.ReadFull(r.source, data)
	r.read += int64(n)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return r.short()
		}
		return err
	}
	return nil
}

func (r *reader) byte1() (byte, error) {
	if r.buf != nil {
		if r.pos >= len(r.buf) {
			return 0, r.short()
		}
		if 1 > int64(maxInputBytes)-r.read {
			return 0, rt.ERangeError("Marshal input exceeds size limit")
		}
		b := r.buf[r.pos]
		r.pos++
		r.read++
		return b, nil
	}
	err := r.full(r.scratch[:1])
	return r.scratch[0], err
}

// long is MRI's r_long
func (r *reader) long() (int64, error) {
	b, err := r.byte1()
	if err != nil {
		return 0, err
	}
	n := int8(b)
	switch {
	case n == 0:
		return 0, nil
	case n > 4:
		return int64(n) - 5, nil
	case n < -4:
		return int64(n) + 5, nil
	}
	length := int(n)
	negative := length < 0
	if negative {
		length = -length
	}
	data := r.scratch[:]
	fill := byte(0)
	if negative {
		fill = 0xff
	}
	for i := range data {
		data[i] = fill
	}
	if err := r.full(data[:length]); err != nil {
		return 0, err
	}
	return int64(binary.LittleEndian.Uint64(data)), nil
}

// forceEncoding applies String#force_encoding to v. Encoding name strings are
// cached per load (the ASCII-8BIT case runs for every decoded String and
// ivar); forceEncodingCall runs the builtin without ordinary dispatch when
// the backend can guard it.
func (r *reader) forceEncoding(v rt.Value, name string) error {
	if r.feSym == 0 {
		r.feSym = r.mrb.Intern("force_encoding")
	}
	enc, ok := r.encs[name]
	if !ok {
		enc = r.mrb.StrNew(name)
		if r.encs == nil {
			r.encs = map[string]rt.Value{}
		}
		r.encs[name] = enc
	}
	return forceEncodingCall(r.mrb, v, r.feSym, enc)
}

func (r *reader) count() (int, error) {
	n, err := r.long()
	if err != nil {
		return 0, err
	}
	if n < 0 || n > maxNodes {
		return 0, rt.ERangeError("Marshal item count exceeds size limit")
	}
	return int(n), nil
}

// bytes is MRI's r_bytes
func (r *reader) bytes() ([]byte, error) {
	n, err := r.long()
	if err != nil {
		return nil, err
	}
	if n < 0 || n > maxInputBytes {
		return nil, rt.ERangeError("Marshal length exceeds size limit")
	}
	data := make([]byte, n)
	if err := r.full(data); err != nil {
		return nil, err
	}
	return data, nil
}

// symbol is MRI's r_symbol: a Symbol or a link to one
func (r *reader) symbol() (rt.MrbSym, error) {
	tag, err := r.byte1()
	if err != nil {
		return 0, err
	}
	ivar := false
	if tag == 'I' {
		ivar = true
		if tag, err = r.byte1(); err != nil {
			return 0, err
		}
	}
	switch tag {
	case ':':
		return r.symreal(ivar)
	case ';':
		if ivar {
			return 0, rt.EArgumentError("dump format error (symlink with encoding)")
		}
		return r.symlink()
	}
	return 0, rt.EArgumentError("dump format error for symbol(0x%x)", tag)
}

func (r *reader) symlink() (rt.MrbSym, error) {
	id, err := r.long()
	if err != nil {
		return 0, err
	}
	if id < 0 || id >= int64(len(r.symbols)) {
		return 0, rt.EArgumentError("bad symbol")
	}
	return r.symbols[id], nil
}

// symreal reads a Symbol's name, and its encoding when ivar: a name in
// another encoding than UTF-8 is another Symbol (String#__oruby_intern_enc),
// and one dumped without an encoding is BINARY unless it is ASCII
func (r *reader) symreal(ivar bool) (rt.MrbSym, error) {
	name, err := r.bytes()
	if err != nil {
		return 0, err
	}
	idx := len(r.symbols)
	r.symbols = append(r.symbols, 0) // the ivars below may add symbols
	enc := ""
	if !ivar {
		for _, b := range name {
			if b >= 0x80 {
				enc = "ASCII-8BIT"
				break
			}
		}
	} else {
		n, err := r.count()
		if err != nil {
			return 0, err
		}
		for i := 0; i < n; i++ {
			key, err := r.symbol()
			if err != nil {
				return 0, err
			}
			v, err := r.object()
			if err != nil {
				return 0, err
			}
			switch r.mrb.SymName(key) {
			case "E":
			case "encoding":
				if v.Type() == rt.MrbTTString {
					enc = r.mrb.String(v)
				}
			default:
				return 0, rt.EArgumentError("invalid symbol ivar")
			}
		}
	}
	sym := r.mrb.Intern(string(name))
	if enc != "" && !rt.Pure { // pure has one Symbol for a name
		v, err := rt.Funcall(r.mrb, r.mrb.StringValue(string(name)).Value(), "__oruby_intern_enc", enc)
		if err != nil {
			return 0, err
		}
		sym = v.Symbol()
	}
	r.symbols[idx] = sym
	return sym, nil
}

func (r *reader) entry(v rt.Value) rt.Value {
	r.objects = append(r.objects, v)
	if rt.HasBasic(v) {
		if r.partial == nil {
			r.partial = make(map[uintptr]bool)
		}
		r.partial[v.Pointer()] = true
	}
	return v
}

// prepare reserves an object-table slot for an object made later (r_prepare)
func (r *reader) prepare() int {
	r.objects = append(r.objects, rt.Nil)
	return len(r.objects) - 1
}

func (r *reader) entry0(v rt.Value, idx int) rt.Value {
	r.objects[idx] = v
	if rt.HasBasic(v) {
		if r.partial == nil {
			r.partial = make(map[uintptr]bool)
		}
		r.partial[v.Pointer()] = true
	}
	return v
}

// leave is MRI's r_leave: a complete object is frozen for freeze: (Strings
// deduplicated, modules left alone, no freeze method called) and given to
// the load proc
func (r *reader) leave(v rt.Value, partial bool) (rt.Value, error) {
	if partial {
		return v, nil
	}
	if rt.HasBasic(v) {
		delete(r.partial, v.Pointer())
	}
	if r.freeze {
		switch v.Type() {
		case rt.MrbTTClass, rt.MrbTTModule:
		case rt.MrbTTString:
			// a plain String is deduplicated; one with instance variables
			// or of a subclass is the object itself, frozen
			if r.mrb.ClassName(r.mrb.ObjClass(v)) != "String" || r.hasIvars(v) {
				v.Freeze()
				break
			}
			d, err := rt.Funcall(r.mrb, v, "-@")
			if err != nil {
				return v, err
			}
			v = d
		default:
			v.Freeze()
		}
	}
	return r.postProc(v)
}

func (r *reader) hasIvars(v rt.Value) bool {
	found := false
	r.mrb.IVForEach(v, func(name rt.MrbSym, _ rt.Value) bool {
		found = !strings.HasPrefix(r.mrb.SymName(name), "__")
		return !found
	})
	return found
}

func (r *reader) postProc(v rt.Value) (rt.Value, error) {
	if r.proc.IsNil() {
		return v, nil
	}
	return rt.Funcall(r.mrb, r.proc, "call", v)
}

// object is MRI's r_object: a complete value
func (r *reader) object() (rt.Value, error) {
	return r.object0(false, nil, nil)
}

// object0 is MRI's r_object0: ivp, when given, is set false by a value that
// takes the 'I' instance variables itself (a _dump String's, a Regexp's);
// extmod are the modules of an 'e' prefix still to be applied
func (r *reader) object0(partial bool, ivp *bool, extmod *[]rt.Value) (rt.Value, error) {
	r.nodes++
	if r.nodes > maxNodes {
		return rt.Nil, rt.ERangeError("Marshal object graph exceeds size limit")
	}
	r.depth++
	defer func() { r.depth-- }()
	if r.depth > maxDepth {
		return rt.Nil, rt.EArgumentError("Marshal data nests too deep")
	}
	tag, err := r.byte1()
	if err != nil {
		return rt.Nil, err
	}
	return r.objectFor(partial, ivp, extmod, tag)
}

func (r *reader) objectFor(partial bool, ivp *bool, extmod *[]rt.Value, tag byte) (rt.Value, error) {
	mrb := r.mrb
	switch tag {
	case '@':
		id, err := r.long()
		if err != nil {
			return rt.Nil, err
		}
		if id < 0 || id >= int64(len(r.objects)) {
			return rt.Nil, rt.EArgumentError("dump format error (unlinked)")
		}
		// a complete object goes to the proc again; one still being read, or
		// one _load / marshal_load made (MRI never takes those off the
		// partial list), does not
		v := r.objects[id]
		if rt.HasBasic(v) && r.partial[v.Pointer()] {
			return v, nil
		}
		return r.postProc(v)

	case 'I':
		ivar := true
		v, err := r.object0(true, &ivar, extmod)
		if err != nil {
			return rt.Nil, err
		}
		if ivar {
			if err := r.ivars(v); err != nil {
				return rt.Nil, err
			}
		}
		return r.leave(v, partial)

	case 'e':
		path, err := r.symbol()
		if err != nil {
			return rt.Nil, err
		}
		m, err := r.pathToClass(mrb.SymName(path))
		if err != nil {
			return rt.Nil, err
		}
		if m.Type() != rt.MrbTTModule {
			return rt.Nil, rt.EArgumentError("%s does not refer to module", mrb.SymName(path))
		}
		mods := []rt.Value{m}
		if extmod != nil {
			mods = append(*extmod, m)
		}
		v, err := r.object0(true, nil, &mods)
		if err != nil {
			return rt.Nil, err
		}
		for i := len(mods) - 1; i >= 0; i-- {
			if _, err := rt.Funcall(mrb, v, "extend", mods[i]); err != nil {
				return rt.Nil, err
			}
		}
		if extmod != nil {
			*extmod = (*extmod)[:0]
		}
		return r.leave(v, partial)

	case 'C':
		return r.uclass(partial, extmod)

	case '0':
		return r.leave(rt.Nil, false)
	case 'T':
		return r.leave(rt.True, false)
	case 'F':
		return r.leave(rt.False, false)
	case 'i':
		n, err := r.long()
		if err != nil {
			return rt.Nil, err
		}
		return r.leave(mrb.Value(n), false)

	case 'f':
		data, err := r.bytes()
		if err != nil {
			return rt.Nil, err
		}
		f, err := parseFloat(data)
		if err != nil {
			return rt.Nil, err
		}
		return r.leave(r.entry(mrb.FloatValue(f)), false)

	case 'l':
		z, err := r.bignum()
		if err != nil {
			return rt.Nil, err
		}
		return r.leave(r.entry(mrb.BigIntValue(z)), false)

	case '"':
		data, err := r.bytes()
		if err != nil {
			return rt.Nil, err
		}
		// bytes returned a private buffer that the loaded String can own.
		s := loadedString(mrb, data)
		if err := r.forceEncoding(s, "ASCII-8BIT"); err != nil {
			return rt.Nil, err
		}
		return r.leave(r.entry(s), partial)

	case '/':
		return r.regexp(partial, ivp, rt.Nil)

	case '[':
		n, err := r.count()
		if err != nil {
			return rt.Nil, err
		}
		a := mrb.AryNewCapa(n)
		r.entry(a.Value())
		for i := 0; i < n; i++ {
			item, err := r.object()
			if err != nil {
				return rt.Nil, err
			}
			rt.AryPush(r.mrb, a.Value(), item)
		}
		return r.leave(a.Value(), partial)

	case '{', '}':
		return r.hash(partial, tag == '}', false)

	case ':':
		var sym rt.MrbSym
		var err error
		if ivp != nil {
			sym, err = r.symreal(*ivp)
			*ivp = false
		} else {
			sym, err = r.symreal(false)
		}
		if err != nil {
			return rt.Nil, err
		}
		return r.leave(mrb.SymbolValue(sym), partial)
	case ';':
		sym, err := r.symlink()
		if err != nil {
			return rt.Nil, err
		}
		return mrb.SymbolValue(sym), nil

	case 'S':
		return r.structure(partial)
	case 'u':
		return r.userLoad(partial, ivp)
	case 'U':
		return r.marshalLoad(extmod)
	case 'o':
		return r.objectRecord(partial)
	case 'd':
		return r.dataRecord(partial, extmod)

	case 'c', 'm', 'M':
		data, err := r.bytes()
		if err != nil {
			return rt.Nil, err
		}
		name := string(data)
		v, err := r.pathToClass(name)
		if err != nil {
			return rt.Nil, err
		}
		switch {
		case tag == 'c' && v.Type() != rt.MrbTTClass:
			return rt.Nil, rt.EArgumentError("%s does not refer to class", name)
		case tag == 'm' && v.Type() != rt.MrbTTModule:
			return rt.Nil, rt.EArgumentError("%s does not refer to module", name)
		}
		return r.leave(r.entry(v), partial)
	}
	return rt.Nil, rt.EArgumentError("dump format error(0x%x)", tag)
}

// ivars is MRI's r_ivar: E and encoding set the encoding, the others are
// instance variables
func (r *reader) ivars(v rt.Value) error {
	n, err := r.count()
	if err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		key, err := r.symbol()
		if err != nil {
			return err
		}
		val, err := r.object()
		if err != nil {
			return err
		}
		if enc, ok := r.encodingOf(key, val); ok {
			if v.Type() == rt.MrbTTString || r.mrb.RespondTo(v, r.mrb.Intern("force_encoding")) {
				if err := r.forceEncoding(v, enc); err != nil {
					return err
				}
			}
			continue
		}
		if err := r.setIvar(v, key, val); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) setIvar(v rt.Value, key rt.MrbSym, val rt.Value) error {
	if v.Type() == rt.MrbTTModule {
		return rt.EArgumentError("module %s can't have instance variables", r.mrb.String(rt.Inspect(r.mrb, v)))
	}
	if rt.IsFrozen(v) {
		return rt.EFrozenError("can't modify frozen %s: %s", r.mrb.ClassName(r.mrb.ObjClass(v)), r.mrb.String(rt.Inspect(r.mrb, v)))
	}
	return r.mrb.IVSet(v, key, val)
}

// encodingOf: the encoding an E / encoding instance variable names
func (r *reader) encodingOf(key rt.MrbSym, val rt.Value) (string, bool) {
	switch r.mrb.SymName(key) {
	case "E":
		if val.Type() == rt.MrbTTTrue {
			return "UTF-8", true
		}
		return "US-ASCII", true
	case "encoding":
		return r.mrb.String(val), true
	}
	return "", false
}

func (r *reader) bignum() (*big.Int, error) {
	sign, err := r.byte1()
	if err != nil {
		return nil, err
	}
	if sign != '+' && sign != '-' {
		return nil, rt.EArgumentError("dump format error (bignum sign)")
	}
	words, err := r.long()
	if err != nil {
		return nil, err
	}
	if words < 0 || words > maxInputBytes/2 {
		return nil, rt.ERangeError("Marshal bignum exceeds size limit")
	}
	data := make([]byte, words*2)
	if err := r.full(data); err != nil {
		return nil, err
	}
	for i, j := 0, len(data)-1; i < j; i, j = i+1, j-1 {
		data[i], data[j] = data[j], data[i]
	}
	z := new(big.Int).SetBytes(data)
	if sign == '-' {
		z.Neg(z)
	}
	return z, nil
}

// parseFloat: MRI's r_object TYPE_FLOAT; old dumps add the mantissa bytes
// after a NUL, which are ignored
func parseFloat(data []byte) (float64, error) {
	if i := bytes.IndexByte(data, 0); i >= 0 {
		data = data[:i]
	}
	switch string(data) {
	case "nan":
		return math.NaN(), nil
	case "inf":
		return math.Inf(1), nil
	case "-inf":
		return math.Inf(-1), nil
	}
	f, err := strconv.ParseFloat(string(data), 64)
	if err != nil {
		var ne *strconv.NumError
		if errors.As(err, &ne) && ne.Err == strconv.ErrRange {
			return f, nil
		}
		return 0, rt.EArgumentError("invalid value for Float(): %q", data)
	}
	return f, nil
}

func (r *reader) hash(partial, hasDefault, identity bool) (rt.Value, error) {
	n, err := r.count()
	if err != nil {
		return rt.Nil, err
	}
	h := r.mrb.HashNewCapa(n)
	if identity {
		if _, err := rt.Funcall(r.mrb, h.Value(), "compare_by_identity"); err != nil {
			return rt.Nil, err
		}
	}
	r.entry(h.Value())
	for i := 0; i < n; i++ {
		key, err := r.object()
		if err != nil {
			return rt.Nil, err
		}
		val, err := r.object()
		if err != nil {
			return rt.Nil, err
		}
		hashSet(r.mrb, h.Value(), key, val)
	}
	if hasDefault {
		def, err := r.object()
		if err != nil {
			return rt.Nil, err
		}
		if _, err := rt.Funcall(r.mrb, h.Value(), "default=", def); err != nil {
			return rt.Nil, err
		}
	}
	return r.leave(h.Value(), partial)
}

// uclass is MRI's TYPE_UCLASS: a core object (String, Array, Hash, Regexp)
// made an instance of a user subclass in place
func (r *reader) uclass(partial bool, extmod *[]rt.Value) (rt.Value, error) {
	mrb := r.mrb
	path, err := r.symbol()
	if err != nil {
		return rt.Nil, err
	}
	c, err := r.pathToClass(mrb.SymName(path))
	if err != nil {
		return rt.Nil, err
	}
	if c.Type() != rt.MrbTTClass {
		return rt.Nil, rt.EArgumentError("%s does not refer to class", mrb.SymName(path))
	}
	tag, err := r.byte1()
	if err != nil {
		return rt.Nil, err
	}
	if mrb.ClassName(mrb.ClassPtr(c)) == "Hash" && (tag == '{' || tag == '}') {
		return r.hash(partial, tag == '}', true)
	}
	if tag == '/' {
		// a Regexp subclass: made as one, not frozen like a Regexp is
		return r.regexp(partial, nil, c)
	}
	v, err := r.objectFor(partial, nil, extmod, tag)
	if err != nil {
		return rt.Nil, err
	}
	switch v.Type() {
	case rt.MrbTTString, rt.MrbTTArray, rt.MrbTTHash, rt.MrbTTCData:
	default:
		return rt.Nil, rt.EArgumentError("dump format error (user class)")
	}
	klass := mrb.ClassPtr(c)
	inherits, err := rt.Funcall(mrb, c, "<=", mrb.ObjClass(v))
	if err != nil || !inherits.Bool() {
		return rt.Nil, rt.EArgumentError("dump format error (user class)")
	}
	mrb.ObjSetClass(v, klass)
	return v, nil
}

// regexp: '/' source options; the encoding instance variables go to the
// source. A Regexp is frozen (MRI 4.1), so other instance variables raise
func (r *reader) regexp(partial bool, ivp *bool, subclass rt.Value) (rt.Value, error) {
	mrb := r.mrb
	src, err := r.bytes()
	if err != nil {
		return rt.Nil, err
	}
	options, err := r.byte1()
	if err != nil {
		return rt.Nil, err
	}
	idx := r.prepare()
	source := mrb.BytesValue(src)
	var extra []ivar
	if ivp != nil && *ivp {
		*ivp = false
		n, err := r.count()
		if err != nil {
			return rt.Nil, err
		}
		for i := 0; i < n; i++ {
			key, err := r.symbol()
			if err != nil {
				return rt.Nil, err
			}
			val, err := r.object()
			if err != nil {
				return rt.Nil, err
			}
			if enc, ok := r.encodingOf(key, val); ok {
				if err := r.forceEncoding(source, enc); err != nil {
					return rt.Nil, err
				}
				continue
			}
			extra = append(extra, ivar{key, val})
		}
	}
	opts := int(options) & 0x0f
	var v rt.Value
	if subclass.IsNil() {
		v, err = rt.Funcall(mrb, mrb.ClassGet("Regexp").Value(), "new", source, opts)
		if err == nil {
			v.Freeze()
		}
	} else {
		v, err = rt.Funcall(mrb, mrb.ModuleGet("Marshal").Value(), "__oruby_new_regexp", subclass, source, opts)
	}
	if err != nil {
		return rt.Nil, err
	}
	r.entry0(v, idx)
	for _, iv := range extra {
		if err := r.setIvar(v, iv.name, iv.val); err != nil {
			return rt.Nil, err
		}
	}
	return r.leave(v, partial)
}

// classOf reads a class name and finds the class
func (r *reader) classOf() (rt.Value, string, error) {
	path, err := r.symbol()
	if err != nil {
		return rt.Nil, "", err
	}
	name := r.mrb.SymName(path)
	c, err := r.pathToClass(name)
	if err != nil {
		return rt.Nil, name, err
	}
	if c.Type() != rt.MrbTTClass {
		return rt.Nil, name, rt.EArgumentError("%s does not refer to class", name)
	}
	return c, name, nil
}

// structure: 'S', a Struct or a Data, filled without its initialize (MRI's
// rb_struct_initialize)
func (r *reader) structure(partial bool) (rt.Value, error) {
	mrb := r.mrb
	idx := r.prepare()
	c, name, err := r.classOf()
	if err != nil {
		return rt.Nil, err
	}
	n, err := r.count()
	if err != nil {
		return rt.Nil, err
	}
	v, err := rt.Funcall(mrb, c, "allocate")
	if err != nil {
		return rt.Nil, err
	}
	if !isStructObject(mrb, v) {
		return rt.Nil, rt.ETypeError("class %s not a struct", name)
	}
	members, err := rt.Funcall(mrb, c, "members")
	if err != nil {
		return rt.Nil, err
	}
	names := append([]rt.Value(nil), rt.RArraySlice(members)...)
	if len(names) != n {
		return rt.Nil, rt.ETypeError("struct %s not compatible (struct size differs)", name)
	}
	r.entry0(v, idx)
	values := mrb.AryNewCapa(n)
	for i := 0; i < n; i++ {
		slot, err := r.symbol()
		if err != nil {
			return rt.Nil, err
		}
		if slot != names[i].Symbol() {
			return rt.Nil, rt.ETypeError("struct %s not compatible (:%s for :%s)", name, mrb.SymName(slot), mrb.SymName(names[i].Symbol()))
		}
		val, err := r.object()
		if err != nil {
			return rt.Nil, err
		}
		rt.AryPush(r.mrb, values.Value(), val)
	}
	if _, err := rt.Funcall(mrb, mrb.ModuleGet("Marshal").Value(), "__oruby_init_struct", v, values); err != nil {
		return rt.Nil, err
	}
	return r.leave(v, partial)
}

func isStructObject(mrb *rt.MrbState, v rt.Value) bool {
	if v.Type() == rt.MrbTTStruct {
		return true
	}
	if v.Type() == rt.MrbTTObject {
		if sc := mrb.ClassGet("Struct"); !sc.IsNil() && mrb.ObjIsKindOf(v, sc) {
			return true
		}
	}
	return false
}

// userLoad: 'u' class bytes, given to class._load; the 'I' instance
// variables belong to the bytes
func (r *reader) userLoad(partial bool, ivp *bool) (rt.Value, error) {
	mrb := r.mrb
	path, err := r.symbol()
	if err != nil {
		return rt.Nil, err
	}
	name := mrb.SymName(path)
	c, err := r.pathToClass(name)
	if err != nil {
		return rt.Nil, err
	}
	if !mrb.RespondTo(c, r.mrb.Intern("_load")) {
		return rt.Nil, rt.ETypeError("class %s needs to have method '_load'", name)
	}
	raw, err := r.bytes()
	if err != nil {
		return rt.Nil, err
	}
	data := mrb.BytesValue(raw)
	if err := r.forceEncoding(data, "ASCII-8BIT"); err != nil {
		return rt.Nil, err
	}
	if ivp != nil && *ivp {
		if err := r.ivars(data); err != nil {
			return rt.Nil, err
		}
		*ivp = false
	}
	v, err := rt.Funcall(mrb, c, "_load", data)
	if err != nil {
		return rt.Nil, err
	}
	r.entry(v) // stays partial, as in MRI: links to it skip the proc
	if partial {
		return v, nil
	}
	if r.freeze {
		v.Freeze()
	}
	return r.postProc(v)
}

// marshalLoad: 'U' class payload: allocate, extend, marshal_load(payload)
func (r *reader) marshalLoad(extmod *[]rt.Value) (rt.Value, error) {
	mrb := r.mrb
	c, name, err := r.classOf()
	if err != nil {
		return rt.Nil, err
	}
	if name == "Rational" || name == "Complex" {
		return r.numeric(name)
	}
	v, err := rt.Funcall(mrb, c, "allocate")
	if err != nil {
		return rt.Nil, err
	}
	if extmod != nil {
		for i := len(*extmod) - 1; i >= 0; i-- {
			if _, err := rt.Funcall(mrb, v, "extend", (*extmod)[i]); err != nil {
				return rt.Nil, err
			}
		}
		*extmod = (*extmod)[:0]
	}
	if !mrb.RespondTo(v, r.mrb.Intern("marshal_load")) {
		return rt.Nil, rt.ETypeError("instance of %s needs to have method 'marshal_load'", name)
	}
	r.entry(v)
	data, err := r.object()
	if err != nil {
		return rt.Nil, err
	}
	if _, err := rt.Funcall(mrb, v, "marshal_load", data); err != nil {
		return rt.Nil, err
	}
	if r.freeze {
		v.Freeze()
	}
	return r.postProc(v)
}

// numeric: a Rational or Complex from its [a, b] marshal_dump
func (r *reader) numeric(name string) (rt.Value, error) {
	idx := r.prepare()
	data, err := r.object()
	if err != nil {
		return rt.Nil, err
	}
	if data.Type() != rt.MrbTTArray || rt.RArrayLen(data) != 2 {
		return rt.Nil, rt.EArgumentError("marshaled %s must have an array whose length is 2 but %s",
			strings.ToLower(name), r.mrb.String(rt.Inspect(r.mrb, data)))
	}
	pair := rt.RArraySlice(data)
	v, err := rt.Funcall(r.mrb, r.mrb.KernelModule().Value(), name, pair[0], pair[1])
	if err != nil {
		return rt.Nil, err
	}
	r.objects[idx] = v
	return r.postProc(v)
}

// objectRecord: 'o' class ivars; Exception and Range are records too
func (r *reader) objectRecord(partial bool) (rt.Value, error) {
	mrb := r.mrb
	idx := r.prepare()
	c, _, err := r.classOf()
	if err != nil {
		return rt.Nil, err
	}
	if isSubclass(mrb, c, "Range") {
		return r.rangeRecord(c, idx, partial)
	}
	v, err := rt.Funcall(mrb, c, "allocate")
	if err != nil {
		return rt.Nil, err
	}
	switch v.Type() {
	case rt.MrbTTObject, rt.MrbTTException:
	default:
		return rt.Nil, rt.EArgumentError("dump format error")
	}
	r.entry0(v, idx)
	n, err := r.count()
	if err != nil {
		return rt.Nil, err
	}
	for i := 0; i < n; i++ {
		key, err := r.symbol()
		if err != nil {
			return rt.Nil, err
		}
		val, err := r.object()
		if err != nil {
			return rt.Nil, err
		}
		if v.Type() == rt.MrbTTException {
			switch mrb.SymName(key) {
			case "mesg":
				if err := mrb.SetExcMessage(v, val); err != nil {
					return rt.Nil, err
				}
				if val.IsNil() {
					// core_ext's mark of an exception without a message
					_ = mrb.IVSet(v, mrb.Intern("@__nil_mesg"), rt.True)
				}
				continue
			case "bt":
				if err := mrb.SetExcBacktrace(v, val); err != nil {
					return rt.Nil, err
				}
				continue
			}
		}
		if err := r.setIvar(v, key, val); err != nil {
			return rt.Nil, err
		}
	}
	return r.leave(v, partial)
}

func isSubclass(mrb *rt.MrbState, c rt.Value, base string) bool {
	if !mrb.ClassDefined(base) {
		return false
	}
	le, err := rt.Funcall(mrb, c, "<=", mrb.ClassGet(base))
	return err == nil && le.Bool()
}

func (r *reader) rangeRecord(c rt.Value, idx int, partial bool) (rt.Value, error) {
	mrb := r.mrb
	// made first, so an endpoint that refers to the Range links to it
	v, err := rt.Funcall(mrb, c, "allocate")
	if err != nil {
		return rt.Nil, err
	}
	r.entry0(v, idx)
	n, err := r.count()
	if err != nil {
		return rt.Nil, err
	}
	var begin, end rt.Value
	excl := false
	for i := 0; i < n; i++ {
		key, err := r.symbol()
		if err != nil {
			return rt.Nil, err
		}
		val, err := r.object()
		if err != nil {
			return rt.Nil, err
		}
		switch mrb.SymName(key) {
		case "begin":
			begin = val
		case "end":
			end = val
		case "excl":
			excl = val.Bool()
		}
	}
	if _, err := rt.Funcall(mrb, v, "initialize", begin, end, excl); err != nil {
		return rt.Nil, err
	}
	return r.leave(v, partial)
}

// dataRecord: 'd' class data, given to _load_data
func (r *reader) dataRecord(partial bool, extmod *[]rt.Value) (rt.Value, error) {
	mrb := r.mrb
	c, name, err := r.classOf()
	if err != nil {
		return rt.Nil, err
	}
	v, err := rt.Funcall(mrb, c, "allocate")
	if err != nil {
		return rt.Nil, err
	}
	if v.Type() != rt.MrbTTCData {
		return rt.Nil, rt.EArgumentError("dump format error")
	}
	r.entry(v)
	if !mrb.RespondTo(v, mrb.Intern("_load_data")) {
		return rt.Nil, rt.ETypeError("class %s needs to have instance method '_load_data'", name)
	}
	data, err := r.object0(partial, nil, extmod)
	if err != nil {
		return rt.Nil, err
	}
	if _, err := rt.Funcall(mrb, v, "_load_data", data); err != nil {
		return rt.Nil, err
	}
	return r.leave(v, partial)
}

// pathToClass is MRI's rb_path_to_class
func (r *reader) pathToClass(name string) (rt.Value, error) {
	current := r.mrb.ObjectClass()
	var v rt.Value
	for _, part := range strings.Split(name, "::") {
		if part == "" {
			return rt.Nil, rt.EArgumentError("undefined class/module %s", name)
		}
		sym := r.mrb.Intern(part)
		if !rt.ConstDefined(r.mrb, current, sym) {
			return rt.Nil, rt.EArgumentError("undefined class/module %s", name)
		}
		v = rt.ConstGet(r.mrb, current, sym)
		if v.Type() != rt.MrbTTClass && v.Type() != rt.MrbTTModule {
			return rt.Nil, rt.ETypeError("%s does not refer to class/module", name)
		}
		current = r.mrb.ClassPtr(v)
	}
	return v, nil
}
