// Go fast paths for Enumerable methods that mruby implements in Ruby
// (mrblib/enum.rb, mruby-enum-ext, mruby-hash-ext, mruby-array-ext).
//
// The Ruby versions walk #each with a Ruby block that yields to the caller's
// block: two block calls per element, and on a Hash, a Range or an Array the
// #each itself is Go, so the VM is entered again for every element. These
// are what the Ruby code does, in Go, for the common forms of each call
// (a block and no extra arguments, mostly): the block gets the values #each
// yielded as the Ruby code passed them (`yield(*val)`), and what is kept is
// val.__svalue (enumSvalue). Every other form (no block, a pattern, an
// `ifnone`, an `n`) goes to the Ruby method the Go one replaced, so what it
// answered and raised stays as it was.
//
// A plain Array, Hash or Integer Range whose #each is still the builtin one
// is walked here directly (enumEachFast); anything else through its #each.
//
// Port of: (none; oruby optimization of mrblib/enum.rb,
// mrbgems/mruby-enum-ext/mrblib/enum.rb, mrbgems/mruby-hash-ext/mrblib/hash.rb
// (select, reject), mrbgems/mruby-array-ext/mrblib/array.rb (find))

package pure

import (
	"bytes"
	"cmp"
	"math"
	"math/big"
)

// aryExtremeFast computes min/max of a plain Array of homogeneous Integers,
// non-NaN Floats, or same-encoding Strings without allocating or running Ruby.
func (mrb *MrbState) aryExtremeFast(elems []Value, wantMin bool) (Value, bool) {
	n := len(elems)
	if n == 0 {
		return nilValue, true
	}
	if n == 1 {
		return elems[0], true
	}
	switch e0 := elems[0]; {
	case e0.IsInt() && (!mrb.bopIntBits || mrb.builtinCmp(mrb.integerClass)):
		best := e0.Int()
		for i := 1; i < n; i++ {
			ei := elems[i]
			if !ei.IsInt() {
				return nilValue, false
			}
			x := ei.Int()
			if (wantMin && x < best) || (!wantMin && x > best) {
				best = x
			}
		}
		return IntValue(best), true
	case e0.IsFloat() && e0.Float() == e0.Float() && mrb.builtinCmp(mrb.floatClass):
		best := e0.Float()
		for i := 1; i < n; i++ {
			ei := elems[i]
			if !ei.IsFloat() {
				return nilValue, false
			}
			x := ei.Float()
			if x != x { // NaN
				return nilValue, false
			}
			if (wantMin && x < best) || (!wantMin && x > best) {
				best = x
			}
		}
		return FloatValue(best), true
	case e0.Type() == MrbTTString && mrb.builtinCmp(mrb.stringClass):
		bestVal := e0
		bestStr := e0.str()
		firstEnc := bestStr.flags & strEncodingMask
		for i := 1; i < n; i++ {
			ei := elems[i]
			if ei.Type() != MrbTTString {
				return nilValue, false
			}
			si := ei.str()
			if si.flags&strEncodingMask != firstEnc {
				return nilValue, false
			}
			cmp := bytes.Compare(si.bytes(), bestStr.bytes())
			if (wantMin && cmp < 0) || (!wantMin && cmp > 0) {
				bestVal = ei
				bestStr = si
			}
		}
		return bestVal, true
	}
	return nilValue, false
}

// enumSvalue is `val.__svalue` of the values one #each step yielded: nil,
// the value, or an Array of them (a copy: ea is the callee's frame).
func (mrb *MrbState) enumSvalue(ea []Value) Value {
	switch len(ea) {
	case 0:
		return nilValue
	case 1:
		return ea[0]
	}
	return mrb.aryValue(append([]Value(nil), ea...))
}

// enumKeeper keeps what a fast path holds between the steps of a walk
// reachable: an #each of a class other than the builtin ones may drop what
// it yielded from the GC arena (a Go #each restoring it per element, a Ruby
// one at its next instruction), and a Go slice or variable is no GC root.
// The values go to the context's enumRoots, which the method running the
// fast path truncates when it returns.
type enumKeeper struct{ c *Context }

func (mrb *MrbState) enumKeeper() enumKeeper { return enumKeeper{mrb.c} }

// enumRootsMark returns the height of the context's enumRoots, for a Go
// method using enumKeepers to release them with when it is done.
func (mrb *MrbState) enumRootsMark() enumRootsMark {
	return enumRootsMark{mrb.c, len(mrb.c.enumRoots)}
}

type enumRootsMark struct {
	c *Context
	n int
}

func (m enumRootsMark) release() {
	clear(m.c.enumRoots[m.n:])
	m.c.enumRoots = m.c.enumRoots[:m.n]
}

// keep roots v and returns it.
func (k enumKeeper) keep(v Value) Value {
	if v != 0 && v&7 == 0 {
		k.c.enumRoots = append(k.c.enumRoots, v)
	}
	return v
}

// slot reserves a root for what one variable holds and replaces (inject's
// memo): set stores v there and returns it.
func (k enumKeeper) slot() int {
	k.c.enumRoots = append(k.c.enumRoots, nilValue)
	return len(k.c.enumRoots) - 1
}

func (k enumKeeper) set(i int, v Value) Value {
	k.c.enumRoots[i] = v
	return v
}

// enumSvalueTruthy is enumSvalue(ea).Truthy() without the Array.
func enumSvalueTruthy(ea []Value) bool {
	switch len(ea) {
	case 0:
		return false
	case 1:
		return ea[0].Truthy()
	}
	return true
}

// enumEach calls self.each with a block that passes what each step yielded
// to fn; fn answers false to stop the walk (as the Ruby code's `return` or
// `break` does). The stop unwinds #each with an exception of a class no
// `rescue` names (as Kernel#throw does), so its ensure clauses run.
func (mrb *MrbState) enumEach(self Value, fn func(ea []Value) (bool, error)) error {
	if mrb.enumStop == nil {
		mrb.enumStop = mrb.newClass(nil)
		mrb.GCRegister(mrb.enumStop.Value()) // only this field refers to it
		mrb.enumEachSym = mrb.Intern("each")
	}
	var stop *RBasic
	cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
		more, err := fn(mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !more {
			exc := mrb.newExc(mrb.enumStop, "")
			exc.exc().noBacktrace = true
			stop = exc.basic()
			mrb.exc = stop
		}
		return nilValue
	})
	_, err := mrb.FuncallArgv(self, mrb.enumEachSym, nil, cb)
	if err != nil {
		if re, ok := err.(*RubyError); ok && stop != nil && re.exc == stop {
			return nil
		}
		return err
	}
	return nil
}

// builtinEach reports whether v's class answers #each with c's own Go
// method (not one redefined in Ruby or by a subclass).
func (mrb *MrbState) builtinEach(v Value, c *RClass) bool {
	if mrb.enumEachSym == 0 {
		mrb.enumEachSym = mrb.Intern("each")
	}
	m, owner := mrb.FindMethod(mrb.ClassOf(v), mrb.enumEachSym)
	return owner == c && m.Func != nil && m.Proc == nil
}

// enumEachFast is enumEach, with a plain Array, Hash or Integer Range whose
// #each is the builtin one walked here: each step yields what that #each
// would (an element; a [key, value] Array; an Integer). For a block blk
// that takes a Hash's pair apart (|k, v|), a step yields k and v as two
// values, as Hash#each does: what blk gets is the same, and enumSvalue
// makes the [key, value] Array of them where one is kept.
func (mrb *MrbState) enumEachFast(self, blk Value, fn func(ea []Value) (bool, error)) error {
	return mrb.enumEachFastSpread(self, blk, false, fn)
}

// enumEachFastSpread is enumEachFast; with spread, a Hash's steps yield key
// and value as two values whatever blk takes (Hash#map and #find for a
// lambda: hashLambdaSpreadsPair).
func (mrb *MrbState) enumEachFastSpread(self, blk Value, spread bool, fn func(ea []Value) (bool, error)) error {
	var one [1]Value
	switch self.Type() {
	case MrbTTArray:
		if !mrb.builtinEach(self, mrb.arrayClass) {
			break
		}
		a := self.ary()
		// a.a is read again each step: the block may change the Array, as
		// Array#each lets it
		for i := 0; i < len(a.slice()); i++ {
			one[0] = a.slice()[i]
			if more, err := fn(one[:]); err != nil || !more {
				return err
			}
		}
		return nil
	case MrbTTHash:
		if !mrb.builtinEach(self, mrb.hashClass) {
			break
		}
		var err error
		if spread || hashBlockDestructuresPair(blk) {
			var two [2]Value
			self.hash().each(func(k, v Value) bool {
				two[0], two[1] = k, v
				var more bool
				more, err = fn(two[:])
				return err == nil && more
			})
			return err
		}
		self.hash().each(func(k, v Value) bool {
			one[0] = mrb.AryNewFromValues(k, v)
			var more bool
			more, err = fn(one[:])
			return err == nil && more
		})
		return err
	case MrbTTRange:
		r := self.rng()
		if !r.beg.IsInt() || !r.end.IsInt() || !mrb.builtinEach(self, mrb.rangeClass) {
			break
		}
		end := r.end.Int()
		if r.excl {
			end--
		}
		for i := r.beg.Int(); i <= end; i++ {
			one[0] = IntValue(i)
			if more, err := fn(one[:]); err != nil || !more {
				return err
			}
			if i == end {
				break // end may be the largest Integer
			}
		}
		return nil
	case MrbTTCData:
		d, ok := mrb.DataGetInterface(self).(*enumeratorData)
		if !ok || d == nil || d.gen != nil || !d.kw.IsNil() || len(d.args) != 1 || !d.args[0].IsInt() || d.args[0].Int() <= 0 {
			break
		}
		cons := d.mid == mrb.Intern("each_cons")
		if !cons && d.mid != mrb.Intern("each_slice") {
			break
		}
		// Only fast-path when Enumerator's receiver uses the builtin each_slice / each_cons.
		if !mrb.builtinEach(self, mrb.ClassGet("Enumerator")) {
			break
		}
		n := d.args[0].Int()
		var buf []Value
		k := mrb.enumKeeper()
		err := mrb.enumEachFast(d.obj, blk, func(ea []Value) (bool, error) {
			if cons && int64(len(buf)) == n {
				buf = buf[1:]
			}
			buf = append(buf, k.keep(mrb.enumSvalue(ea)))
			if int64(len(buf)) != n {
				return true, nil
			}
			if cons {
				one[0] = mrb.aryValue(append([]Value(nil), buf...))
			} else {
				one[0] = mrb.aryValue(buf)
				buf = nil
			}
			return fn(one[:])
		})
		if err == nil && !cons && len(buf) > 0 {
			one[0] = mrb.aryValue(buf)
			_, err = fn(one[:])
		}
		return err
	}
	return mrb.enumEach(self, fn)
}

// enumCompare is `a <=> b`: Integers, Floats (not NaN) and plain Strings
// compared here while their <=> is the builtin one, anything else sent <=>.
type enumCmp struct {
	mrb                 *MrbState
	intOK, fltOK, strOK bool
}

func (mrb *MrbState) newEnumCmp() enumCmp {
	return enumCmp{mrb: mrb,
		intOK: mrb.builtinCmp(mrb.integerClass),
		fltOK: mrb.builtinCmp(mrb.floatClass),
		strOK: mrb.builtinCmp(mrb.stringClass)}
}

func (c *enumCmp) cmp(a, b Value) (Value, error) {
	mrb := c.mrb
	switch {
	case a.IsInt() && b.IsInt() && c.intOK:
		x, y := a.Int(), b.Int()
		if x < y {
			return IntValue(-1), nil
		} else if x > y {
			return IntValue(1), nil
		}
		return IntValue(0), nil
	case a.IsFloat() && b.IsFloat() && c.fltOK && a.Float() == a.Float() && b.Float() == b.Float():
		x, y := a.Float(), b.Float()
		if x < y {
			return IntValue(-1), nil
		} else if x > y {
			return IntValue(1), nil
		}
		return IntValue(0), nil
	case a.Type() == MrbTTString && b.Type() == MrbTTString && c.strOK &&
		a.str().classID == classIDOf(mrb.stringClass) && b.str().classID == classIDOf(mrb.stringClass):
		return IntValue(int64(strCompare(a.str(), b.str()))), nil
	}
	return mrb.FuncallArgv(a, mrb.sym.cmp, []Value{b}, nil)
}

// cmpFailed is the Ruby code's
// `raise ArgumentError, "comparison of #{a.class} with #{b.class} failed"`.
func (mrb *MrbState) enumCmpFailed(a, b Value) error {
	return mrb.errorf(mrb.argumentError, "comparison of %s with %s failed: comparator returned nil",
		mrb.ClassName(mrb.ObjClass(a)), mrb.cmpErrDesc(b))
}

// cmpSign is MRI's rb_cmpint: the sign of r, what a <=> or a block answered
// for a and b. An answer other than an Integer is compared with 0.
func (mrb *MrbState) cmpSign(r, a, b Value) (int, error) {
	switch {
	case r.IsInt():
		return cmp.Compare(r.Int(), 0), nil
	case r.IsNil():
		return 0, mrb.enumCmpFailed(a, b)
	}
	if yes, err := mrb.enumSign(r, OpGT); yes || err != nil {
		return boolInt(yes), err
	}
	yes, err := mrb.enumSign(r, OpLT)
	return -boolInt(yes), err
}

// enumSign is `cmp > 0` (op OpGT) or `cmp < 0` (op OpLT), as the VM runs it.
func (mrb *MrbState) enumSign(cmp Value, op Opcode) (bool, error) {
	if cmp.IsInt() {
		if op == OpGT {
			return cmp.Int() > 0, nil
		}
		return cmp.Int() < 0, nil
	}
	if v, ok := mrb.fastCompare(op, cmp, IntValue(0)); ok {
		return v.Truthy(), nil
	}
	v, err := mrb.FuncallArgv(cmp, arithSym(mrb, op), []Value{IntValue(0)}, nil)
	return v.Truthy(), err
}

// sumAcc is the running total of Enumerable#sum: numbers and a Float are
// added with Kahan-Babuska compensation (enum.c sum_iter), all else by #+.
type sumAcc struct {
	v       Value
	f, c    float64
	isF     bool // the total is f+c, not v
	generic bool // something other than a number was added
}

func (s *sumAcc) add(mrb *MrbState, e Value) error {
	num := false
	switch e.Type() {
	case MrbTTFloat, MrbTTInteger, MrbTTBigInt, MrbTTRational:
		num = true
	}
	if !s.isF && num && e.IsFloat() && !s.generic {
		switch s.v.Type() {
		case MrbTTInteger, MrbTTBigInt:
			s.isF, s.f = true, numToF(s.v)
		case MrbTTRational:
			s.isF, s.f = true, mrb.ratFloat(s.v)
		}
	}
	if s.isF && num {
		x := 0.0
		if e.Type() == MrbTTRational {
			x = mrb.ratFloat(e)
		} else {
			x = numToF(e)
		}
		switch {
		case math.IsNaN(s.f):
		case math.IsNaN(x):
			s.f = x
		case math.IsInf(x, 0):
			if math.IsInf(s.f, 0) && math.Signbit(x) != math.Signbit(s.f) {
				s.f = math.NaN()
			} else {
				s.f = x
			}
		case math.IsInf(s.f, 0):
		default:
			t := s.f + x
			if math.Abs(s.f) >= math.Abs(x) {
				s.c += (s.f - t) + x
			} else {
				s.c += (x - t) + s.f
			}
			s.f = t
		}
		return nil
	}
	if s.isF {
		s.isF, s.v = false, FloatValue(s.f) // as MRI: without the compensation
	}
	s.generic = s.generic || !num
	v, err := mrb.enumAdd(s.v, e)
	s.v = v
	return err
}

func (s *sumAcc) value() Value {
	if s.isF {
		return FloatValue(s.f + s.c)
	}
	return s.v
}

// enumAdd is `x += y` as the VM runs it (OP_ADD).
func (mrb *MrbState) enumAdd(x, y Value) (Value, error) {
	if v, ok := mrb.fastArith(OpADD, x, y); ok {
		return v, nil
	}
	return mrb.FuncallArgv(x, mrb.sym.add, []Value{y}, nil)
}

// enumEq is `val.__svalue_eq(obj)`, then `val.__svalue == obj` where that
// answers :send (Enumerable#include?).
func (mrb *MrbState) enumEq(v, other Value) (bool, error) {
	if v.Identical(other) {
		return true, nil
	}
	switch v.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTSymbol:
		return false, nil
	case MrbTTInteger, MrbTTFloat:
		if other.IsInt() || other.IsFloat() {
			if r, ok := mrb.numCompare(OpEQ, v, other); ok {
				return r.Truthy(), nil
			}
		}
	case MrbTTString:
		if other.Type() == MrbTTString {
			if m, _ := mrb.FindMethod(mrb.ClassOf(v), mrb.sym.eq); !m.rubyCode() {
				return strEqual(v.str(), other.str()), nil
			}
		}
	}
	r, err := mrb.FuncallArgv(v, mrb.sym.eq, []Value{other}, nil)
	return r.Truthy(), err
}

// enumFast is one Go fast path: it answers (result, true), or false for a
// call it leaves to the Ruby method it replaced.
type enumFast func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool)

type enumFastDef struct {
	c     *RClass
	names []string
	fn    enumFast
}

// raised is the (result, handled) of a fast path that raised err.
func (mrb *MrbState) raised(err error) (Value, bool) { return mrb.RaiseError(err), true }

func (mrb *MrbState) initEnumFast() {
	en, ac, hc, rc := mrb.enumerableModule, mrb.arrayClass, mrb.hashClass, mrb.rangeClass
	isBlk := func(blk Value) bool { return blk.Type() == MrbTTProc }

	// collect / filter: what the block answers, or the elements it answers
	// true (keep) or false (!keep) for
	collect := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if !isBlk(blk) || len(args) > 0 {
			return nilValue, false
		}
		k := mrb.enumKeeper()
		if self.Type() == MrbTTArray && mrb.builtinEach(self, mrb.arrayClass) {
			a := self.ary()
			out := mrb.aryBuf(len(a.slice()))
			var one [1]Value
			for i := 0; i < len(a.slice()); i++ {
				one[0] = a.slice()[i]
				v, err := mrb.YieldArgv(blk, one[:])
				if err != nil {
					return mrb.raised(err)
				}
				out = append(out, k.keep(v))
			}
			return mrb.aryValue(out), true
		}
		if self.Type() == MrbTTHash && mrb.builtinEach(self, mrb.hashClass) {
			h := self.hash()
			out := mrb.aryBuf(h.size())
			if hashLambdaSpreadsPair(blk) || hashBlockDestructuresPair(blk) {
				var two [2]Value
				hents := mrb.hashEntries(h)
				for i := int(h.head); i < len(hents); i++ {
					e := hents[i]
					if e.k.IsUndef() {
						continue
					}
					two[0], two[1] = e.k, e.v
					v, err := mrb.YieldArgv(blk, two[:])
					if err != nil {
						return mrb.raised(err)
					}
					out = append(out, k.keep(v))
				}
			} else {
				var one [1]Value
				hents := mrb.hashEntries(h)
				for i := int(h.head); i < len(hents); i++ {
					e := hents[i]
					if e.k.IsUndef() {
						continue
					}
					one[0] = mrb.AryNewFromValues(e.k, e.v)
					v, err := mrb.YieldArgv(blk, one[:])
					if err != nil {
						return mrb.raised(err)
					}
					out = append(out, k.keep(v))
				}
			}
			return mrb.aryValue(out), true
		}
		var out []Value
		spread := self.Type() == MrbTTHash && hashLambdaSpreadsPair(blk)
		err := mrb.enumEachFastSpread(self, blk, spread, func(ea []Value) (bool, error) {
			v, err := mrb.Yield(blk, ea...)
			out = append(out, k.keep(v))
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return mrb.aryValue(out), true
	}
	filter := func(keep bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if !isBlk(blk) || len(args) > 0 {
				return nilValue, false
			}
			k := mrb.enumKeeper()
			if self.Type() == MrbTTArray && mrb.builtinEach(self, mrb.arrayClass) {
				a := self.ary()
				out := []Value{}
				var one [1]Value
				for i := 0; i < len(a.slice()); i++ {
					el := a.slice()[i]
					one[0] = el
					v, err := mrb.YieldArgv(blk, one[:])
					if err != nil {
						return mrb.raised(err)
					}
					if v.Truthy() == keep {
						out = append(out, k.keep(el))
					}
				}
				return mrb.aryValue(out), true
			}
			if self.Type() == MrbTTHash && mrb.builtinEach(self, mrb.hashClass) {
				h := self.hash()
				out := []Value{}
				if hashBlockDestructuresPair(blk) {
					var two [2]Value
					hents := mrb.hashEntries(h)
					for i := int(h.head); i < len(hents); i++ {
						e := hents[i]
						if e.k.IsUndef() {
							continue
						}
						two[0], two[1] = e.k, e.v
						v, err := mrb.YieldArgv(blk, two[:])
						if err != nil {
							return mrb.raised(err)
						}
						if v.Truthy() == keep {
							out = append(out, k.keep(mrb.AryNewFromValues(e.k, e.v)))
						}
					}
				} else {
					var one [1]Value
					hents := mrb.hashEntries(h)
					for i := int(h.head); i < len(hents); i++ {
						e := hents[i]
						if e.k.IsUndef() {
							continue
						}
						pair := mrb.AryNewFromValues(e.k, e.v)
						one[0] = pair
						v, err := mrb.YieldArgv(blk, one[:])
						if err != nil {
							return mrb.raised(err)
						}
						if v.Truthy() == keep {
							out = append(out, k.keep(pair))
						}
					}
				}
				return mrb.aryValue(out), true
			}
			out := []Value{}
			err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
				v, err := mrb.enumYield(blk, ea)
				if err == nil && v.Truthy() == keep {
					out = append(out, k.keep(mrb.enumSvalue(ea)))
				}
				return true, err
			})
			if err != nil {
				return mrb.raised(err)
			}
			return mrb.aryValue(out), true
		}
	}
	// grep, grep_v: `pattern === v` (Regexp#===: $~) in Go, so its match is
	// the caller's $~ when the block runs, as MRI's C grep (the Ruby one
	// left it in its own frame: `grep(/\Aon_/) { $' }` got nil)
	grep := func(keep bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if len(args) != 1 || (!blk.IsNil() && !isBlk(blk)) {
				return nilValue, false
			}
			pat, eqq := args[0], mrb.Intern("===")
			target := mrb.svarFrame() // the caller's
			if blk.IsNil() {
				// nothing sees the matches' $~: it stays as it was
				if l := target.svar.lazy; l != nil {
					target.svar = svarSlot{v: l.Materialize(mrb)}
				}
				old := target.svar
				mrb.enumKeeper().keep(old.v)
				defer func() { target.svar = old }()
			}
			out := []Value{}
			k := mrb.enumKeeper()
			err := mrb.enumEachFast(self, nilValue, func(ea []Value) (bool, error) {
				sv := k.keep(mrb.enumSvalue(ea))
				m, err := mrb.FuncallArgv(pat, eqq, []Value{sv}, nil)
				if err != nil {
					return false, err
				}
				if cur := mrb.svarFrame(); cur != target {
					target.svar = cur.svar // matched in a Ruby #each's frame
				}
				if m.Truthy() != keep {
					return true, nil
				}
				if blk.IsNil() {
					out = append(out, sv)
					return true, nil
				}
				v, err := mrb.enumYield(blk, ea)
				if err == nil {
					out = append(out, k.keep(v))
				}
				return true, err
			})
			if err != nil {
				return mrb.raised(err)
			}
			return mrb.aryValue(out), true
		}
	}
	detect := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if !isBlk(blk) || len(args) > 0 {
			return nilValue, false
		}
		if self.Type() == MrbTTArray && mrb.builtinEach(self, mrb.arrayClass) {
			a := self.ary()
			var one [1]Value
			for i := 0; i < len(a.slice()); i++ {
				el := a.slice()[i]
				one[0] = el
				v, err := mrb.YieldArgv(blk, one[:])
				if err != nil {
					return mrb.raised(err)
				}
				if v.Truthy() {
					return mrb.enumKeeper().keep(el), true
				}
			}
			return nilValue, true
		}
		found := nilValue
		spread := self.Type() == MrbTTHash && hashLambdaSpreadsPair(blk)
		err := mrb.enumEachFastSpread(self, blk, spread, func(ea []Value) (bool, error) {
			v, err := mrb.enumYield(blk, ea)
			if err == nil && v.Truthy() {
				found = mrb.enumKeeper().keep(mrb.enumSvalue(ea))
				return false, nil
			}
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return found, true
	}
	// any? (want true), all? (want false, answer flips), none?
	quantifier := func(stopOn, onStop bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if len(args) > 0 {
				return nilValue, false
			}
			if self.Type() == MrbTTArray && mrb.builtinEach(self, mrb.arrayClass) {
				a := self.ary()
				if isBlk(blk) {
					if br, ok := mrb.newBlockRunner(blk); ok {
						res := !onStop
						if err := br.run(func() error {
							for i := 0; i < len(a.slice()); i++ {
								v, err := br.call1(a.slice()[i])
								if err != nil {
									return err
								}
								if v.Truthy() == stopOn {
									res = onStop
									return nil
								}
							}
							return nil
						}); err != nil {
							return mrb.raised(err)
						}
						return BoolValue(res), true
					}
					var one [1]Value
					for i := 0; i < len(a.slice()); i++ {
						one[0] = a.slice()[i]
						v, err := mrb.YieldArgv(blk, one[:])
						if err != nil {
							return mrb.raised(err)
						}
						if v.Truthy() == stopOn {
							return BoolValue(onStop), true
						}
					}
				} else {
					for i := 0; i < len(a.slice()); i++ {
						if a.slice()[i].Truthy() == stopOn {
							return BoolValue(onStop), true
						}
					}
				}
				return BoolValue(!onStop), true
			}
			if self.Type() == MrbTTHash && isBlk(blk) && mrb.builtinEach(self, mrb.hashClass) {
				h := self.hash()
				if br, ok := mrb.newBlockRunner(blk); ok && br.symMid == 0 && br.m1 == 2 && !br.strict {
					res := !onStop
					h.iter++
					defer func() { h.iter-- }()
					if err := br.run(func() error {
						hents := mrb.hashEntries(h)
						for i := int(h.head); i < len(hents); i++ {
							e := hents[i]
							if e.k.IsUndef() {
								continue
							}
							v, err := br.call2(e.k, e.v)
							if err != nil {
								return err
							}
							if v.Truthy() == stopOn {
								res = onStop
								return nil
							}
						}
						return nil
					}); err != nil {
						return mrb.raised(err)
					}
					return BoolValue(res), true
				}
			}
			res := !onStop
			err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
				var t bool
				if isBlk(blk) {
					v, err := mrb.Yield(blk, ea...)
					if err != nil {
						return false, err
					}
					t = v.Truthy()
				} else {
					t = enumSvalueTruthy(ea)
				}
				if t == stopOn {
					res = onStop
					return false, nil
				}
				return true, nil
			})
			if err != nil {
				return mrb.raised(err)
			}
			return BoolValue(res), true
		}
	}
	inject := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if len(args) > 2 {
			return nilValue, false
		}
		args = mrb.injectOp(args, blk)
		var op MrbSym
		if len(args) > 0 && args[len(args)-1].IsSym() {
			op = args[len(args)-1].Sym()
			args = args[:len(args)-1]
		}
		if (op == 0 && !isBlk(blk)) || len(args) > 1 {
			return nilValue, false
		}
		first := len(args) == 0
		result := nilValue
		if !first {
			result = args[0]
		}
		k := mrb.enumKeeper()
		memo := k.slot()
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			val := mrb.enumSvalue(ea)
			if first {
				first = false
				result = k.set(memo, val)
				return true, nil
			}
			var err error
			switch {
			case op == mrb.sym.add:
				result, err = mrb.enumAdd(result, val)
			case op != 0:
				result, err = mrb.injectSend(result, op, val)
			default:
				result, err = mrb.Yield(blk, result, val)
			}
			k.set(memo, result)
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return result, true
	}
	sum := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if len(args) > 1 {
			return nilValue, false
		}
		result := IntValue(0)
		if len(args) == 1 {
			result = args[0]
		}
		k := mrb.enumKeeper()
		memo := k.slot()
		acc := sumAcc{v: result}
		if result.IsFloat() {
			acc.isF, acc.f = true, result.Float()
		}
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			var x Value
			if isBlk(blk) {
				var err error
				if x, err = mrb.Yield(blk, mrb.enumSvalue(ea)); err != nil {
					return false, err
				}
			} else {
				x = mrb.enumSvalue(ea)
			}
			err := acc.add(mrb, x)
			if !acc.isF {
				k.set(memo, acc.v)
			}
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return acc.value(), true
	}
	// min (op OpLT) / max (OpGT) without a block
	extreme := func(op Opcode) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if isBlk(blk) || len(args) > 0 {
				return nilValue, false
			}
			if self.Type() == MrbTTArray && mrb.ClassOf(self) == mrb.arrayClass {
				a := self.ary().slice()
				if v, ok := mrb.aryExtremeFast(a, op == OpLT); ok {
					return v, true
				}
				if len(a) > 1 {
					if cr, ok := mrb.newCmpRunner(a[0]); ok {
						best := a[0]
						if err := cr.run(func() error {
							for i := 1; i < self.ary().len(); i++ {
								e := self.ary().slice()[i]
								r, err := cr.cmp(e, best)
								if err != nil {
									return err
								}
								if r.IsNil() {
									return mrb.enumCmpFailed(e, best)
								}
								if r.IsInt() {
									n := r.Int()
									if (op == OpLT && n < 0) || (op == OpGT && n > 0) {
										best = e
									}
								} else if better, err := mrb.enumSign(r, op); err != nil {
									return err
								} else if better {
									best = e
								}
							}
							return nil
						}); err != nil {
							return mrb.raised(err)
						}
						return best, true
					}
				}
			}
			c := mrb.newEnumCmp()
			first := true
			result := nilValue
			k := mrb.enumKeeper()
			best := k.slot()
			err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
				val := mrb.enumSvalue(ea)
				if first {
					first = false
					result = k.set(best, val)
					return true, nil
				}
				r, err := c.cmp(val, result)
				if err != nil {
					return false, err
				}
				if r.IsNil() {
					return false, mrb.enumCmpFailed(val, result)
				}
				better, err := mrb.enumSign(r, op)
				if better {
					result = k.set(best, val)
				}
				return true, err
			})
			if err != nil {
				return mrb.raised(err)
			}
			return result, true
		}
	}
	minmax := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if isBlk(blk) || len(args) > 0 {
			return nilValue, false
		}
		c := mrb.newEnumCmp()
		first := true
		lo, hi := nilValue, nilValue
		k := mrb.enumKeeper()
		loSlot, hiSlot := k.slot(), k.slot()
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			val := mrb.enumSvalue(ea)
			if first {
				first = false
				lo, hi = k.set(loSlot, val), k.set(hiSlot, val)
				return true, nil
			}
			r, err := c.cmp(val, hi)
			if err != nil {
				return false, err
			}
			if r.IsNil() {
				return false, mrb.enumCmpFailed(val, hi)
			}
			if gt, err := mrb.enumSign(r, OpGT); err != nil {
				return false, err
			} else if gt {
				hi = k.set(hiSlot, val)
			}
			if r, err = c.cmp(val, lo); err != nil {
				return false, err
			}
			if r.IsNil() {
				return false, mrb.enumCmpFailed(val, lo)
			}
			lt, err := mrb.enumSign(r, OpLT)
			if lt {
				lo = k.set(loSlot, val)
			}
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return mrb.aryValue([]Value{lo, hi}), true
	}
	// min_by (OpLT) / max_by (OpGT)
	extremeBy := func(op Opcode) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if !isBlk(blk) || len(args) > 0 {
				return nilValue, false
			}
			c := mrb.newEnumCmp()
			first := true
			best, bestKey := nilValue, nilValue
			k := mrb.enumKeeper()
			bestSlot, keySlot := k.slot(), k.slot()
			err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
				key, err := mrb.enumYield(blk, ea)
				if err != nil {
					return false, err
				}
				if first {
					first = false
					best, bestKey = k.set(bestSlot, mrb.enumSvalue(ea)), k.set(keySlot, key)
					return true, nil
				}
				r, err := c.cmp(key, bestKey)
				if err != nil {
					return false, err
				}
				if r.IsNil() {
					return false, mrb.enumCmpFailed(key, bestKey)
				}
				better, err := mrb.enumSign(r, op)
				if better {
					best, bestKey = k.set(bestSlot, mrb.enumSvalue(ea)), k.set(keySlot, key)
				}
				return true, err
			})
			if err != nil {
				return mrb.raised(err)
			}
			return best, true
		}
	}
	partition := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if !isBlk(blk) || len(args) > 0 {
			return nilValue, false
		}
		yes, no := []Value{}, []Value{}
		k := mrb.enumKeeper()
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			v, err := mrb.enumYield(blk, ea)
			if err != nil {
				return false, err
			}
			if v.Truthy() {
				yes = append(yes, k.keep(mrb.enumSvalue(ea)))
			} else {
				no = append(no, k.keep(mrb.enumSvalue(ea)))
			}
			return true, nil
		})
		if err != nil {
			return mrb.raised(err)
		}
		return mrb.aryValue([]Value{mrb.aryValue(yes), mrb.aryValue(no)}), true
	}
	tally := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if len(args) > 0 {
			return nilValue, false
		}
		h := mrb.HashNew()
		rh := h.hash()
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			x := mrb.enumSvalue(ea)
			n := int64(1)
			// the counts are the Integers set here: `(hash[x]||0)+1`
			if v, ok := rh.get(mrb, x); ok && v.IsInt() {
				n = v.Int() + 1
			}
			rh.set(mrb, x, IntValue(n))
			return true, mrb.takeError()
		})
		if err != nil {
			return mrb.raised(err)
		}
		return h, true
	}
	// each_slice (cons false) / each_cons (cons true)
	chunks := func(cons bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if len(args) != 1 {
				return nilValue, false
			}
			nv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.raised(err)
			}
			n := nv.Int()
			if n <= 0 {
				if cons {
					return mrb.Raise(mrb.argumentError, "invalid size"), true
				}
				return mrb.Raise(mrb.argumentError, "invalid slice size"), true
			}
			if !isBlk(blk) {
				mid := mrb.Intern("each_slice")
				if cons {
					mid = mrb.Intern("each_cons")
				}
				obj := mrb.allocObject(mrb.ClassGet("Enumerator"))
				mrb.DataSetInterface(obj, &enumeratorData{
					obj:  self,
					mid:  mid,
					args: []Value{IntValue(n)},
				})
				return obj, true
			}
			var buf []Value
			k := mrb.enumKeeper()
			err = mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
				if cons && int64(len(buf)) == n {
					buf = buf[1:]
				}
				buf = append(buf, k.keep(mrb.enumSvalue(ea)))
				if int64(len(buf)) != n {
					return true, nil
				}
				if cons {
					_, err := mrb.Yield(blk, mrb.aryValue(append([]Value(nil), buf...)))
					return true, err
				}
				_, err := mrb.Yield(blk, mrb.aryValue(buf))
				buf = nil
				return true, err
			})
			if err == nil && !cons && len(buf) > 0 {
				_, err = mrb.Yield(blk, mrb.aryValue(buf))
			}
			if err != nil {
				return mrb.raised(err)
			}
			return self, true
		}
	}
	eachWithIndex := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if !isBlk(blk) || len(args) > 0 {
			return nilValue, false
		}
		i := int64(0)
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			_, err := mrb.Yield(blk, mrb.enumSvalue(ea), IntValue(i))
			i++
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return self, true
	}
	toA := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if len(args) > 0 {
			return nilValue, false
		}
		out := []Value{}
		k := mrb.enumKeeper()
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			out = append(out, k.keep(mrb.enumSvalue(ea)))
			return true, nil
		})
		if err != nil {
			return mrb.raised(err)
		}
		return mrb.aryValue(out), true
	}
	include := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if len(args) != 1 {
			return nilValue, false
		}
		found := false
		err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
			eq, err := mrb.enumEq(mrb.enumSvalue(ea), args[0])
			if eq {
				found = true
				return false, nil
			}
			return true, err
		})
		if err != nil {
			return mrb.raised(err)
		}
		return BoolValue(found), true
	}

	// Array#find (mruby-array-ext): the length read once, a later index of a
	// shrunk Array read as nil, as `self[idx]` reads it
	aryFind := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if !isBlk(blk) || len(args) > 0 {
			return nilValue, false
		}
		a := self.ary()
		n := len(a.slice())
		if br, ok := mrb.newBlockRunner(blk); ok {
			res := nilValue
			if err := br.run(func() error {
				for i := 0; i < n; i++ {
					e := nilValue
					if i < len(a.slice()) {
						e = a.slice()[i]
					}
					v, err := br.call1(e)
					if err != nil {
						return err
					}
					if v.Truthy() {
						res = e
						return nil
					}
				}
				return nil
			}); err != nil {
				return mrb.raised(err)
			}
			return res, true
		}
		for i := 0; i < n; i++ {
			e := nilValue
			if i < len(a.slice()) {
				e = a.slice()[i]
			}
			v, err := mrb.Yield(blk, e)
			if err != nil {
				return mrb.raised(err)
			}
			if v.Truthy() {
				return e, true
			}
		}
		return nilValue, true
	}
	// Hash#select / Hash#reject (mrblib/hash.rb): a new Hash of the pairs the
	// block answers true (keep) or false (!keep) for, given [key, value]
	hashFilter := func(keep bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if !isBlk(blk) || len(args) > 0 || !mrb.builtinEach(self, mrb.hashClass) {
				return nilValue, false
			}
			h := self.hash()
			out := mrb.HashNew()
			if h.kind == hashIdent {
				out.hash().kind = hashIdent
			}
			oh := out.hash()
			if br, ok := mrb.newBlockRunner(blk); ok {
				h.iter++
				defer func() { h.iter-- }()
				if err := br.run(func() error {
					hents := mrb.hashEntries(h)
					for i := int(h.head); i < len(hents); i++ {
						e := hents[i]
						if e.k.IsUndef() {
							continue
						}
						r, err := br.call2(e.k, e.v)
						if err != nil {
							return err
						}
						if r.Truthy() == keep {
							oh.set(mrb, e.k, e.v)
						}
					}
					return nil
				}); err != nil {
					return mrb.raised(err)
				}
				return out, true
			}
			var err error
			// key and value as two values, whatever the block takes (a
			// |pair| block gets the key), as rb_yield_values(2)
			h.each(func(k, v Value) bool {
				var r Value
				if r, err = mrb.Yield(blk, k, v); err != nil {
					return false
				}
				if r.Truthy() == keep {
					oh.set(mrb, k, v)
				}
				return true
			})
			if err != nil {
				return mrb.raised(err)
			}
			return out, true
		}
	}
	// Range#sum of Integers without a block: the arithmetic series, while
	// Integer#+ is the builtin one (Enumerable#sum adds with `+=`)
	rangeSum := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		r := self.rng()
		if isBlk(blk) || len(args) > 1 || mrb.bopRedefined || !r.beg.IsInt() || !r.end.IsInt() ||
			!mrb.builtinEach(self, mrb.rangeClass) {
			return sum(mrb, self, args, blk)
		}
		init := IntValue(0)
		if len(args) == 1 {
			init = args[0]
		}
		if !init.IsInt() && init.Type() != MrbTTBigInt {
			return sum(mrb, self, args, blk)
		}
		lo, hi := r.beg.Int(), r.end.Int()
		if r.excl {
			if hi == lo {
				return init, true
			}
			hi--
		}
		if hi < lo {
			return init, true
		}
		if init.IsInt() {
			// Fast int64 Gauss sum when operands stay well within int64.
			const safe = int64(1) << 30
			if lo >= -safe && lo <= safe && hi >= -safe && hi <= safe {
				n := hi - lo + 1
				var sum int64
				if n&1 == 0 {
					sum = (n / 2) * (lo + hi)
				} else {
					sum = n * ((lo + hi) / 2)
				}
				z := init.Int() + sum
				if fitsFixnum(z) {
					return IntValue(z), true
				}
			}
		}
		n := new(big.Int).Sub(big.NewInt(hi), big.NewInt(lo))
		n.Add(n, big.NewInt(1))
		s := new(big.Int).Add(big.NewInt(lo), big.NewInt(hi))
		s.Mul(s, n)
		s.Rsh(s, 1)
		return mrb.bigArith(OpADD, toBig(init), s), true
	}

	builtin := func(v Value, c *RClass, mid MrbSym) bool {
		m, owner := mrb.FindMethod(mrb.ClassOf(v), mid)
		return owner == c && m.Func != nil && m.Proc == nil
	}
	symKeys, symValues := mrb.Intern("keys"), mrb.Intern("values")
	symAref, symAset := mrb.Intern("[]"), mrb.Intern("[]=")

	// Hash#each_key / #each_value: `self.keys.each {|k| yield(k)}; self`
	hashEachPart := func(values bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			mid := symKeys
			if values {
				mid = symValues
			}
			if !isBlk(blk) || len(args) > 0 || self.Type() != MrbTTHash || !builtin(self, mrb.hashClass, mid) {
				return nilValue, false
			}
			var out []Value
			self.hash().each(func(k, v Value) bool {
				if values {
					out = append(out, v)
				} else {
					out = append(out, k)
				}
				return true
			})
			snap := mrb.enumKeeper().keep(mrb.aryValue(out))
			a := snap.ary()
			if br, ok := mrb.newBlockRunner(blk); ok {
				if err := br.run(func() error {
					for i := 0; i < len(a.slice()); i++ {
						if _, err := br.call1(a.slice()[i]); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return mrb.raised(err)
				}
				return self, true
			}
			var one [1]Value
			for i := 0; i < len(a.slice()); i++ {
				one[0] = a.slice()[i]
				if _, err := mrb.YieldArgv(blk, one[:]); err != nil {
					return mrb.raised(err)
				}
			}
			return self, true
		}
	}
	// Array#collect! / #map!: `self[idx] = yield(self[idx])` per element
	aryCollectBang := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if !isBlk(blk) || len(args) > 0 || self.Type() != MrbTTArray ||
			!builtin(self, mrb.arrayClass, symAref) || !builtin(self, mrb.arrayClass, symAset) {
			return nilValue, false
		}
		if self.basic().frozen {
			return mrb.raised(mrb.frozenErr(self))
		}
		// MRI's rb_ary_collect_bang: up to the size the Array has now (a
		// block that shrinks it ends the walk)
		a := self.ary()
		var one [1]Value
		for i := 0; i < len(a.slice()); i++ {
			one[0] = a.slice()[i]
			v, err := mrb.YieldArgv(blk, one[:])
			if err != nil {
				return mrb.raised(err)
			}
			if self.basic().frozen {
				return mrb.raised(mrb.frozenErr(self))
			}
			mrb.arySet(a, i, v)
		}
		return self, true
	}
	// drop_while / take_while: `block.call(*val)` per step, keeping
	// val.__svalue after the first false (drop) or until it (take)
	whileFn := func(take bool) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if !isBlk(blk) || len(args) > 0 {
				return nilValue, false
			}
			k := mrb.enumKeeper()
			out := []Value{}
			state := false
			yield := mrb.enumYield
			if take {
				yield = func(blk Value, ea []Value) (Value, error) { return mrb.Yield(blk, ea...) }
			}
			err := mrb.enumEachFast(self, blk, func(ea []Value) (bool, error) {
				if take || !state {
					v, err := yield(blk, ea)
					if err != nil {
						return false, err
					}
					if take && !v.Truthy() {
						return false, nil
					}
					if !take && !v.Truthy() {
						state = true
					}
				}
				if take || state {
					out = append(out, k.keep(mrb.enumSvalue(ea)))
				}
				return true, nil
			})
			if err != nil {
				return mrb.raised(err)
			}
			return mrb.aryValue(out), true
		}
	}
	// drop(n) for an Integer n >= 0 (anything else: the Ruby method)
	// countTooBig raises for a count past 64 bits (rb_num2long)
	countTooBig := func(mrb *MrbState, args []Value) (Value, bool) {
		if len(args) != 1 || args[0].IsInt() || !args[0].IsInteger() {
			return nilValue, false
		}
		if _, err := mrb.implicitInt(args[0]); err != nil {
			return mrb.raised(err)
		}
		return nilValue, false
	}
	drop := func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
		if v, ok := countTooBig(mrb, args); ok {
			return v, true
		}
		if len(args) != 1 || !args[0].IsInt() || args[0].Int() < 0 {
			return nilValue, false
		}
		n := args[0].Int()
		k := mrb.enumKeeper()
		out := []Value{}
		err := mrb.enumEachFast(self, nilValue, func(ea []Value) (bool, error) {
			if n == 0 {
				out = append(out, k.keep(mrb.enumSvalue(ea)))
			} else {
				n--
			}
			return true, nil
		})
		if err != nil {
			return mrb.raised(err)
		}
		return mrb.aryValue(out), true
	}
	cmpOp := func(op Opcode) enumFast {
		return func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if len(args) != 1 {
				return nilValue, false
			}
			if op == OpEQ && self.Identical(args[0]) {
				return trueValue, true
			}
			c, err := mrb.FuncallArgv(self, mrb.sym.cmp, []Value{args[0]}, nil)
			if err != nil {
				return mrb.raised(err)
			}
			if c.IsNil() {
				if op == OpEQ {
					return falseValue, true
				}
				// rb_cmperr: a special constant is shown inspected
				o := args[0]
				desc := mrb.ClassName(mrb.ObjClass(o))
				switch o.Type() {
				case MrbTTInteger, MrbTTFloat, MrbTTSymbol, MrbTTTrue, MrbTTFalse:
					if o.Type() != MrbTTFloat || o&3 == 2 {
						desc = mrb.inspectString(o)
					}
				}
				if o.IsNil() {
					desc = "nil"
				}
				return mrb.raised(mrb.errorf(mrb.argumentError, "comparison of %s with %s failed: comparator returned nil",
					mrb.ClassName(mrb.ObjClass(self)), desc))
			}
			if c.IsInt() {
				n := c.Int()
				switch op {
				case OpEQ:
					return BoolValue(n == 0), true
				case OpLT:
					return BoolValue(n < 0), true
				case OpLE:
					return BoolValue(n <= 0), true
				case OpGT:
					return BoolValue(n > 0), true
				default:
					return BoolValue(n >= 0), true
				}
			}
			if op == OpEQ {
				gt, ok := mrb.fastCompare(OpGT, c, IntValue(0))
				if !ok {
					var err error
					gt, err = mrb.FuncallArgv(c, mrb.sym.gt, []Value{IntValue(0)}, nil)
					if err != nil {
						return mrb.raised(err)
					}
				}
				if gt.Truthy() {
					return falseValue, true
				}
				lt, ok := mrb.fastCompare(OpLT, c, IntValue(0))
				if !ok {
					var err error
					lt, err = mrb.FuncallArgv(c, mrb.sym.lt, []Value{IntValue(0)}, nil)
					if err != nil {
						return mrb.raised(err)
					}
				}
				if lt.Truthy() {
					return falseValue, true
				}
				return trueValue, true
			}
			if v, ok := mrb.fastCompare(op, c, IntValue(0)); ok {
				return v, true
			}
			v, err := mrb.FuncallArgv(c, arithSym(mrb, op), []Value{IntValue(0)}, nil)
			if err != nil {
				return mrb.raised(err)
			}
			return v, true
		}
	}
	cmpGE := cmpOp(OpGE)

	defs := []enumFastDef{
		{en, []string{"drop_while"}, whileFn(false)},
		{en, []string{"take_while"}, whileFn(true)},
		{en, []string{"drop"}, drop},
		{en, []string{"take"}, func(mrb *MrbState, self Value, args []Value, blk Value) (Value, bool) {
			if len(args) != 1 || isBlk(blk) {
				return countTooBig(mrb, args)
			}
			if v, handled := countTooBig(mrb, args); handled {
				return v, true
			}
			nv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.raised(err)
			}
			n := nv.Int()
			if n < 0 {
				return mrb.Raise(mrb.argumentError, "attempt to take negative size"), true
			}
			if n == 0 {
				return mrb.AryNew(), true
			}
			var out []Value
			k := mrb.enumKeeper()
			err = mrb.enumEachFast(self, nilValue, func(ea []Value) (bool, error) {
				out = append(out, k.keep(mrb.enumSvalue(ea)))
				return int64(len(out)) < n, nil
			})
			if err != nil {
				return mrb.raised(err)
			}
			return mrb.aryValue(out), true
		}},
		{hc, []string{"each_key"}, hashEachPart(false)},
		{hc, []string{"each_value"}, hashEachPart(true)},
		{ac, []string{"collect!", "map!"}, aryCollectBang},
		{mrb.comparableModule, []string{"=="}, cmpOp(OpEQ)},
		{mrb.comparableModule, []string{"<"}, cmpOp(OpLT)},
		{mrb.comparableModule, []string{"<="}, cmpOp(OpLE)},
		{mrb.comparableModule, []string{">"}, cmpOp(OpGT)},
		{mrb.comparableModule, []string{">="}, cmpGE},
		{en, []string{"map", "collect"}, collect},
		{en, []string{"select", "filter", "find_all"}, filter(true)},
		{en, []string{"grep"}, grep(true)},
		{en, []string{"grep_v"}, grep(false)},
		{en, []string{"reject"}, filter(false)},
		{en, []string{"find", "detect"}, detect},
		{en, []string{"any?"}, quantifier(true, true)},
		{en, []string{"all?"}, quantifier(false, false)},
		{en, []string{"none?"}, quantifier(true, false)},
		{en, []string{"inject", "reduce"}, inject},
		{en, []string{"sum"}, sum},
		{en, []string{"min"}, extreme(OpLT)},
		{en, []string{"max"}, extreme(OpGT)},
		{en, []string{"minmax"}, minmax},
		{en, []string{"min_by"}, extremeBy(OpLT)},
		{en, []string{"max_by"}, extremeBy(OpGT)},
		{en, []string{"partition"}, partition},
		{en, []string{"tally"}, tally},
		{en, []string{"each_slice"}, chunks(false)},
		{en, []string{"each_cons"}, chunks(true)},
		{en, []string{"each_with_index"}, eachWithIndex},
		{en, []string{"to_a"}, toA},
		{en, []string{"include?", "member?"}, include},
		{ac, []string{"find"}, aryFind},
		{ac, []string{"min"}, extreme(OpLT)},
		{ac, []string{"max"}, extreme(OpGT)},
		{hc, []string{"select", "filter"}, hashFilter(true)},
		{hc, []string{"reject"}, hashFilter(false)},
		{rc, []string{"sum"}, rangeSum},
	}
	// the Ruby methods first, before any is replaced: Range#sum's is the
	// Ruby Enumerable#sum, not the Go one defined here
	type slot struct {
		c   *RClass
		mid MrbSym
		fn  enumFast
		m   Method
		own *RClass
	}
	var slots []slot
	for _, d := range defs {
		for _, name := range d.names {
			mid := mrb.Intern(name)
			m, owner := mrb.FindMethod(d.c, mid)
			if !m.Defined() || m.Proc == nil || m.Proc.irep == nil {
				continue // not Ruby (anymore): nothing to speed up
			}
			mrb.GCRegister(m.Proc.Value())
			slots = append(slots, slot{d.c, mid, d.fn, m, owner})
		}
	}
	symMin, symMax := mrb.Intern("min"), mrb.Intern("max")
	for _, s := range slots {
		s := s
		fn := func(mrb *MrbState, self Value) Value {
			args := mrb.GetArgs()
			blk := mrb.iterBlock()
			roots := mrb.enumRootsMark()
			v, ok := s.fn(mrb, self, args, blk)
			roots.release()
			if ok {
				return v
			}
			var bp *RProc
			if blk.Type() == MrbTTProc {
				escapeValue(blk)
				bp = blk.proc()
			}
			v, err := mrb.callFoundMethod(self, s.mid, s.m, s.own, append([]Value(nil), args...), bp)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		var sp uint8
		if s.c == ac {
			if s.mid == symMin {
				sp = methodAryMin
			} else if s.mid == symMax {
				sp = methodAryMax
			}
		}
		if sp != 0 {
			mrb.DefineMethodRaw(s.c, s.mid, Method{Func: fn, Aspec: ArgsAny(), special: sp})
		} else {
			mrb.DefineMethodV(s.c, mrb.Name(s.mid), fn, ArgsAny())
		}
	}
}
