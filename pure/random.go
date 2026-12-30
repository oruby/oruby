// Random: MRI's Mersenne Twister, so a seeded sequence (srand, Random.new,
// Minitest's --seed test order, Array#shuffle/#sample) is MRI's.
// Port of: random.c, missing/mt19937.c (CRuby), Array#shuffle/#sample of
// array.c (CRuby)

package pure

import (
	crand "crypto/rand"
	"encoding/binary"
	"math"
	"math/big"
	"math/bits"
	"syscall"
)

const (
	mtN       = 624
	mtM       = 397
	mtMatrixA = 0x9908b0df
)

// mt19937 is MRI's struct MT; next is an index into state.
type mt19937 struct {
	state [mtN]uint32
	next  int
	left  int
}

func (mt *mt19937) initGenrand(s uint32) {
	mt.state[0] = s
	for j := 1; j < mtN; j++ {
		mt.state[j] = 1812433253*(mt.state[j-1]^(mt.state[j-1]>>30)) + uint32(j)
	}
	mt.left = 1
	mt.next = mtN
}

func (mt *mt19937) initByArray(key []uint32) {
	mt.initGenrand(19650218)
	i, j := 1, 0
	k := max(mtN, len(key))
	for ; k > 0; k-- {
		mt.state[i] = (mt.state[i] ^ ((mt.state[i-1] ^ (mt.state[i-1] >> 30)) * 1664525)) + key[j] + uint32(j)
		i++
		j++
		if i >= mtN {
			mt.state[0] = mt.state[mtN-1]
			i = 1
		}
		if j >= len(key) {
			j = 0
		}
	}
	for k = mtN - 1; k > 0; k-- {
		mt.state[i] = (mt.state[i] ^ ((mt.state[i-1] ^ (mt.state[i-1] >> 30)) * 1566083941)) - uint32(i)
		i++
		if i >= mtN {
			mt.state[0] = mt.state[mtN-1]
			i = 1
		}
	}
	mt.state[0] = 0x80000000
}

func mtTwist(u, v uint32) uint32 {
	y := (u&0x80000000 | v&0x7fffffff) >> 1
	if v&1 != 0 {
		return y ^ mtMatrixA
	}
	return y
}

func (mt *mt19937) nextState() {
	mt.left, mt.next = mtN, 0
	j := 0
	for ; j < mtN-mtM; j++ {
		mt.state[j] = mt.state[j+mtM] ^ mtTwist(mt.state[j], mt.state[j+1])
	}
	for ; j < mtN-1; j++ {
		mt.state[j] = mt.state[j+mtM-mtN] ^ mtTwist(mt.state[j], mt.state[j+1])
	}
	mt.state[mtN-1] = mt.state[mtM-1] ^ mtTwist(mt.state[mtN-1], mt.state[0])
}

func (mt *mt19937) int32() uint32 {
	mt.left--
	if mt.left <= 0 {
		mt.nextState()
	}
	y := mt.state[mt.next]
	mt.next++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

// real is a Float in [0, 1), or [0, 1] when not excl (int_pair_to_real_*)
func (mt *mt19937) real(excl bool) float64 {
	a, b := mt.int32(), mt.int32()
	if excl {
		return (float64(a>>5)*67108864 + float64(b>>6)) * (1.0 / 9007199254740992.0)
	}
	// int_pair_to_real_inclusive, the uint128 variant
	hi, lo := bits.Mul64(uint64(a)<<32|uint64(b), 1<<53|1)
	_ = lo
	return float64(hi) * (1.0 / 9007199254740992.0)
}

// limited is MRI's limited_rand: uniform in 0..limit
func (mt *mt19937) limited(limit uint64) uint64 {
	if limit == 0 {
		return 0
	}
	mask := limit
	for _, sh := range []uint{1, 2, 4, 8, 16, 32} {
		mask |= mask >> sh
	}
	if limit > 0xffffffff {
	retry:
		val := uint64(0)
		for i := 1; i >= 0; i-- {
			if (mask>>(uint(i)*32))&0xffffffff != 0 {
				val |= uint64(mt.int32()) << (uint(i) * 32)
				val &= mask
				if limit < val {
					goto retry
				}
			}
		}
		return val
	}
	for {
		if val := uint64(mt.int32()) & mask; val <= limit {
			return val
		}
	}
}

// limitedBig is MRI's limited_big_rand: uniform in 0..limit, limit > 0
func (mt *mt19937) limitedBig(limit *big.Int) *big.Int {
	lim := intWords(limit)
retry:
	rnd := make([]uint32, len(lim))
	var mask uint32
	boundary := true
	for i := len(lim) - 1; i >= 0; i-- {
		if mask != 0 {
			mask = 0xffffffff
		} else {
			mask = uint32(makeMask(uint64(lim[i])))
		}
		var r uint32
		if mask != 0 {
			r = mt.int32() & mask
			if boundary {
				if lim[i] < r {
					goto retry
				}
				if r < lim[i] {
					boundary = false
				}
			}
		}
		rnd[i] = r
	}
	return wordsInt(rnd)
}

func makeMask(x uint64) uint64 {
	for _, sh := range []uint{1, 2, 4, 8, 16, 32} {
		x |= x >> sh
	}
	return x
}

func (mt *mt19937) bytes(n int) []byte {
	out := make([]byte, n)
	for i := 0; i < n; {
		r := mt.int32()
		for b := 0; b < 4 && i < n; b++ {
			out[i] = byte(r)
			r >>= 8
			i++
		}
	}
	return out
}

// intWords is |z| as 32-bit words, least significant first (at least one)
func intWords(z *big.Int) []uint32 {
	b := new(big.Int).Abs(z).Bytes() // big-endian
	n := max((len(b)+3)/4, 1)
	w := make([]uint32, n)
	for i := 0; i < len(b); i++ {
		w[i/4] |= uint32(b[len(b)-1-i]) << (8 * (i % 4))
	}
	return w
}

func wordsInt(w []uint32) *big.Int {
	b := make([]byte, 4*len(w))
	for i, x := range w {
		binary.BigEndian.PutUint32(b[4*(len(w)-1-i):], x)
	}
	return new(big.Int).SetBytes(b)
}

// seed is MRI's rand_init: a seed's words, the leading-zero guard dropped
func (mt *mt19937) seed(z *big.Int) {
	w := intWords(z)
	if len(w) == 1 {
		mt.initGenrand(w[0])
		return
	}
	if w[len(w)-1] == 1 {
		w = w[:len(w)-1]
	}
	mt.initByArray(w)
}

// newSeedBig is Random.new_seed: 128 random bits, with MRI's leading-zero
// guard word when the top one is 0 or 1 (make_seed_value)
func newSeedBig() *big.Int {
	var b [16]byte
	_, _ = crand.Read(b[:])
	w := []uint32{binary.LittleEndian.Uint32(b[0:]), binary.LittleEndian.Uint32(b[4:]),
		binary.LittleEndian.Uint32(b[8:]), binary.LittleEndian.Uint32(b[12:])}
	if w[3] <= 1 {
		w = append(w, 1)
	}
	return wordsInt(w)
}

// randomData is a Random's generator; its seed is the object's hidden
// "__seed", as the default one's is Random's
type randomData struct{ mt mt19937 }

// defaultMT is the state's default generator (Kernel#rand, Random.rand),
// seeded on first use
func (mrb *MrbState) defaultMT() *mt19937 {
	if mrb.rngMT == nil {
		mrb.srandBig(newSeedBig())
	}
	return mrb.rngMT
}

// srandBig reseeds the default generator, returning the previous seed
func (mrb *MrbState) srandBig(z *big.Int) Value {
	rc := mrb.randomClass()
	old := mrb.GetIV(rc.Value(), "__seed")
	if mrb.rngMT == nil {
		mrb.rngMT = &mt19937{}
	}
	mrb.rngMT.seed(z)
	_ = mrb.SetIV(rc.Value(), "__seed", mrb.bigValue(new(big.Int).Set(z)))
	return old
}

func (mrb *MrbState) randomClass() *RClass {
	return mrb.constGetOpt(mrb.objectClass, mrb.Intern("Random")).class()
}

// rngOf is the generator of randgen as MRI's try_get_rnd: Random (or nil)
// is the default, a Random its own; nil for another object, which is asked
// for numbers through its #rand/#bytes
func (mrb *MrbState) rngOf(randgen Value) *mt19937 {
	rc := mrb.randomClass()
	switch {
	case randgen.IsNil() || randgen == rc.Value():
		return mrb.defaultMT()
	case randgen.Type() == MrbTTCData:
		if d, ok := randgen.data().Data.(*randomData); ok {
			return &d.mt
		}
	}
	return nil
}

// ulongLimited is rb_random_ulong_limited: 0..limit from randgen
func (mrb *MrbState) ulongLimited(randgen Value, limit uint64) (uint64, error) {
	if mt := mrb.rngOf(randgen); mt != nil {
		return mt.limited(limit), nil
	}
	lim := mrb.Uint64Value(limit + 1)
	if limit == math.MaxUint64 {
		lim = mrb.bigValue(new(big.Int).Add(new(big.Int).SetUint64(limit), big.NewInt(1)))
	}
	v, err := mrb.FuncallArgv(randgen, mrb.Intern("rand"), []Value{lim}, nil)
	if err != nil {
		return 0, err
	}
	if v, err = mrb.convertType(v, MrbTTInteger, "Integer", "to_int"); err != nil {
		return 0, err
	}
	z := toBig(v)
	if z.Sign() < 0 {
		return 0, mrb.excErr(mrb.newExc(mrb.ERangeError(), "random number too small "+z.String()))
	}
	if !z.IsUint64() || z.Uint64() > limit {
		return 0, mrb.excErr(mrb.newExc(mrb.ERangeError(), "random number too big "+z.String()))
	}
	return z.Uint64(), nil
}

// realOf is random_real for randgen (a Float in [0, 1) when excl)
func (mrb *MrbState) realOf(randgen Value, mt *mt19937, excl bool) (float64, error) {
	if mt != nil {
		return mt.real(excl), nil
	}
	v, err := mrb.FuncallArgv(randgen, mrb.Intern("rand"), nil, nil)
	if err != nil {
		return 0, err
	}
	f, err := mrb.toF(v)
	if err != nil {
		return 0, err
	}
	if f < 0 {
		return 0, mrb.excErr(mrb.newExc(mrb.ERangeError(), "random number too small "+fmtG(f)))
	}
	if f >= 1 {
		return 0, mrb.excErr(mrb.newExc(mrb.ERangeError(), "random number too big "+fmtG(f)))
	}
	return f, nil
}

func fmtG(f float64) string { return big.NewFloat(f).Text('g', 6) }

func (mrb *MrbState) excErr(exc Value) error { return mrb.rubyError(exc.basic()) }

func (mrb *MrbState) toF(v Value) (float64, error) {
	if v.IsFloat() {
		return v.Float(), nil
	}
	f, err := mrb.convertType(v, MrbTTFloat, "Float", "to_f")
	if err != nil {
		return 0, err
	}
	return f.Float(), nil
}

// randInt is rand_int: 0...vmax (an Integer); nil for 0, and for a
// negative vmax when restrictive (Random#rand), else 0...-vmax
func (mrb *MrbState) randInt(randgen Value, mt *mt19937, vmax Value, restrictive bool) (Value, error) {
	z := toBig(vmax)
	if z.Sign() == 0 {
		return nilValue, nil
	}
	if z.Sign() < 0 {
		if restrictive {
			return nilValue, nil
		}
		z = new(big.Int).Neg(z)
	}
	lim := new(big.Int).Sub(z, big.NewInt(1))
	return mrb.randUpto(randgen, mt, lim)
}

// randUpto is 0..lim (lim >= 0) from randgen
func (mrb *MrbState) randUpto(randgen Value, mt *mt19937, lim *big.Int) (Value, error) {
	if lim.IsUint64() {
		if mt != nil {
			return mrb.Uint64Value(mt.limited(lim.Uint64())), nil
		}
		r, err := mrb.ulongLimited(randgen, lim.Uint64())
		return mrb.Uint64Value(r), err
	}
	if mt != nil {
		return mrb.bigValue(mt.limitedBig(lim)), nil
	}
	// another generator: its bytes, as random_ulong_limited_big
	limw := intWords(lim)
	n := len(limw)
	mask := uint32(0xffffffff) >> bits.LeadingZeros32(limw[n-1])
	for {
		v, err := mrb.FuncallArgv(randgen, mrb.Intern("bytes"), []Value{IntValue(int64(n * 4))}, nil)
		if err != nil {
			return nilValue, err
		}
		b := []byte(v.String())
		if len(b) != n*4 {
			return nilValue, mrb.excErr(mrb.newExc(mrb.ERangeError(), "random data too short"))
		}
		rnd := make([]uint32, n) // most significant word first
		for i := range rnd {
			rnd[i] = binary.NativeEndian.Uint32(b[4*i:])
		}
		rnd[0] &= mask
		ok := true
		for i := 0; i < n; i++ {
			l := limw[n-1-i]
			if l < rnd[i] {
				ok = false
				break
			}
			if rnd[i] < l {
				break
			}
		}
		if ok {
			w := make([]uint32, n)
			for i := range w {
				w[i] = rnd[n-1-i]
			}
			return mrb.bigValue(wordsInt(w)), nil
		}
	}
}

// randRange is rand_range: a number in a Range; false when vmax is not a
// Range, nil when the range is empty
func (mrb *MrbState) randRange(randgen Value, mt *mt19937, rv Value) (Value, error) {
	if rv.Type() != MrbTTRange {
		return falseValue, nil
	}
	r := rv.rng()
	beg, end, excl := r.beg, r.end, r.excl
	if beg.IsNil() || end.IsNil() {
		return nilValue, mrb.domainError()
	}
	var vmax Value
	if bb, eb := toBig(beg), toBig(end); bb != nil && eb != nil {
		vmax = mrb.bigValue(new(big.Int).Sub(eb, bb))
	} else {
		if !mrb.RespondTo(end, mrb.Intern("-")) {
			return falseValue, nil
		}
		var err error
		if vmax, err = mrb.FuncallArgv(end, mrb.Intern("-"), []Value{beg}, nil); err != nil {
			return nilValue, err
		}
	}
	v := nilValue
	if !vmax.IsFloat() && mrb.isIntLike(vmax) {
		iv, err := mrb.convertType(vmax, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return nilValue, err
		}
		z := new(big.Int).Set(toBig(iv))
		if excl {
			z.Sub(z, big.NewInt(1))
		}
		if z.Sign() >= 0 {
			if v, err = mrb.randUpto(randgen, mt, z); err != nil {
				return nilValue, err
			}
		}
	} else if fv, ok := mrb.checkToFloat(vmax); ok {
		scale, mid, maxf := 1.0, 0.5, fv
		if math.IsInf(maxf, 0) {
			bf, err := mrb.toF(beg)
			if err != nil {
				return nilValue, err
			}
			ef, err := mrb.toF(end)
			if err != nil {
				return nilValue, err
			}
			if math.IsInf(bf, 0) || math.IsNaN(bf) || math.IsInf(ef, 0) || math.IsNaN(ef) {
				return nilValue, mrb.domainError()
			}
			minf := bf / 2
			maxf = ef / 2
			scale, mid = 2, maxf+minf
			maxf -= minf
		} else if math.IsNaN(maxf) {
			return nilValue, mrb.domainError()
		}
		if maxf > 0 {
			rr, err := mrb.realOf(randgen, mt, excl)
			if err != nil {
				return nilValue, err
			}
			if scale > 1 {
				return FloatValue((rr-0.5)*maxf*scale + mid), nil
			}
			v = FloatValue(rr * maxf)
		} else if maxf == 0 && !excl {
			v = FloatValue(0)
		}
	}
	switch {
	case v.IsNil():
		return nilValue, nil
	case beg.IsInt() && v.IsInt():
		return mrb.bigValue(new(big.Int).Add(toBig(beg), toBig(v))), nil
	case v.Type() == MrbTTBigInt && (beg.IsInt() || beg.Type() == MrbTTBigInt):
		return mrb.bigValue(new(big.Int).Add(toBig(beg), toBig(v))), nil
	case v.IsFloat():
		if bf, ok := mrb.checkToFloat(beg); ok {
			return FloatValue(v.Float() + bf), nil
		}
	}
	return mrb.FuncallArgv(beg, mrb.Intern("+"), []Value{v}, nil)
}

func (mrb *MrbState) isIntLike(v Value) bool {
	return v.IsInt() || v.Type() == MrbTTBigInt || (!v.IsFloat() && mrb.RespondTo(v, mrb.Intern("to_int")))
}

// checkToFloat is rb_check_to_float: a Float, or a Numeric's to_f
func (mrb *MrbState) checkToFloat(v Value) (float64, bool) {
	if v.IsFloat() {
		return v.Float(), true
	}
	if !mrb.ObjIsKindOf(v, mrb.numericClass) {
		return 0, false
	}
	f, err := mrb.toF(v)
	return f, err == nil
}

// domainError is Errno::EDOM, as MRI's random.c raises for an endless or
// NaN range
func (mrb *MrbState) domainError() error {
	mrb.SysFail(syscall.EDOM)
	exc := mrb.exc
	mrb.exc = nil
	return mrb.rubyError(exc)
}

// randRandom is rand_random (Random#rand, Random.rand): false when vmax is
// no number and no Range
func (mrb *MrbState) randRandom(randgen Value, mt *mt19937, args []Value) (Value, error) {
	if len(args) == 0 {
		f, err := mrb.realOf(randgen, mt, true)
		return FloatValue(f), err
	}
	vmax := args[0]
	if vmax.IsNil() {
		return nilValue, nil
	}
	if !vmax.IsFloat() && mrb.isIntLike(vmax) {
		iv, err := mrb.convertType(vmax, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return nilValue, err
		}
		return mrb.randInt(randgen, mt, iv, true)
	}
	if f, ok := mrb.checkToFloat(vmax); ok {
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return nilValue, mrb.domainError()
		}
		if f < 0 {
			return nilValue, nil
		}
		r, err := mrb.realOf(randgen, mt, true)
		if f > 0 {
			r *= f
		}
		return FloatValue(r), err
	}
	return mrb.randRange(randgen, mt, vmax)
}

// checkRandomNumber is check_random_number: raise for no result
func (mrb *MrbState) checkRandomNumber(v Value, args []Value) Value {
	switch {
	case v == falseValue:
		if _, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int"); err != nil {
			return mrb.RaiseError(err)
		}
	case v.IsNil():
		return mrb.invalidRandArg(args[0])
	}
	return v
}

func (mrb *MrbState) invalidRandArg(v Value) Value {
	s, err := mrb.objAsString(v)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.Raise(mrb.argumentError, "invalid argument - "+string(s))
}

func (mrb *MrbState) seedArg(v Value) (*big.Int, error) {
	iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return nil, err
	}
	return new(big.Int).Set(toBig(iv)), nil
}

func (mrb *MrbState) initRandom() {
	rc := mrb.DefineClass("Random", mrb.objectClass)
	MrbSetInstanceTT(rc, MrbTTCData)
	selfMT := func(mrb *MrbState, self Value) *mt19937 {
		if d, ok := self.data().Data.(*randomData); ok {
			return &d.mt
		}
		return nil
	}
	mrb.DefineMethodV(rc, "initialize", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		var z *big.Int
		if a := mrb.GetArgs(); len(a) > 0 {
			var err error
			if z, err = mrb.seedArg(a[0]); err != nil {
				return mrb.RaiseError(err)
			}
		} else {
			z = newSeedBig()
		}
		d := &randomData{}
		d.mt.seed(z)
		self.data().Data = d
		_ = mrb.SetIV(self, "__seed", mrb.bigValue(z))
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(rc, "initialize_copy", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		src := mrb.rngOf(o)
		if src == nil || o.Type() != MrbTTCData {
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Random)", mrb.ClassName(mrb.ObjClass(o)))
		}
		d := &randomData{mt: *src}
		self.data().Data = d
		_ = mrb.SetIV(self, "__seed", mrb.GetIV(o, "__seed"))
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(rc, "seed", func(mrb *MrbState, self Value) Value {
		return mrb.GetIV(self, "__seed")
	}, ArgsNone())
	mrb.DefineMethodV(rc, "rand", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		v, err := mrb.randRandom(self, selfMT(mrb, self), args)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.checkRandomNumber(v, args)
	}, ArgsOpt(1))
	randomNumber := func(mrb *MrbState, self Value) Value {
		mt := mrb.rngOf(self)
		args := mrb.GetArgs()
		v, err := mrb.randRandom(self, mt, args)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if v.IsNil() {
			if v, err = mrb.randRandom(self, mt, nil); err != nil {
				return mrb.RaiseError(err)
			}
		} else if v == falseValue {
			return mrb.invalidRandArg(args[0])
		}
		return v
	}
	mrb.DefineMethodV(rc, "random_number", randomNumber, ArgsOpt(1))
	mrb.DefineClassMethodV(rc, "random_number", randomNumber, ArgsOpt(1))
	bytes := func(mrb *MrbState, self Value) Value {
		n, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n.Int() < 0 {
			return mrb.Raise(mrb.argumentError, "negative string size (or size too big)")
		}
		return mrb.StrNewBinaryOwned(mrb.rngOf(self).bytes(int(n.Int())))
	}
	mrb.DefineMethodV(rc, "bytes", bytes, ArgsReq(1))
	mrb.DefineClassMethodV(rc, "bytes", bytes, ArgsReq(1))
	mrb.DefineMethodV(rc, "==", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if mrb.ObjClass(o) != mrb.ObjClass(self) {
			return falseValue
		}
		a, b := selfMT(mrb, self), selfMT(mrb, o)
		if a == nil || b == nil || *a != *b {
			return falseValue
		}
		eq, err := mrb.FuncallArgv(mrb.GetIV(self, "__seed"), mrb.Intern("=="), []Value{mrb.GetIV(o, "__seed")}, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return eq
	}, ArgsReq(1))
	mrb.DefineClassMethodV(rc, "rand", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		v, err := mrb.randRandom(nilValue, mrb.defaultMT(), args)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.checkRandomNumber(v, args)
	}, ArgsOpt(1))
	mrb.DefineClassMethodV(rc, "seed", func(mrb *MrbState, _ Value) Value {
		mrb.defaultMT()
		return mrb.GetIV(mrb.randomClass().Value(), "__seed")
	}, ArgsNone())
	mrb.DefineClassMethodV(rc, "new_seed", func(mrb *MrbState, _ Value) Value {
		return mrb.bigValue(newSeedBig())
	}, ArgsNone())
	urandom := func(mrb *MrbState, _ Value) Value {
		n, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n.Int() < 0 {
			return mrb.Raise(mrb.argumentError, "negative string size (or size too big)")
		}
		b := make([]byte, n.Int())
		if _, err := crand.Read(b); err != nil {
			return mrb.Raise(mrb.runtimeError, "failed to get urandom")
		}
		return mrb.StrNewBinaryOwned(b)
	}
	mrb.DefineClassMethodV(rc, "urandom", urandom, ArgsReq(1))
	srand := func(mrb *MrbState, _ Value) Value {
		z := newSeedBig()
		if a := mrb.GetArgs(); len(a) > 0 {
			var err error
			if z, err = mrb.seedArg(a[0]); err != nil {
				return mrb.RaiseError(err)
			}
		}
		mrb.defaultMT()
		return mrb.srandBig(z)
	}
	mrb.DefineClassMethodV(rc, "srand", srand, ArgsOpt(1))

	// Kernel#srand(seed = Random.new_seed): reseeds the default generator
	// and returns the previous seed (Minitest prints it as --seed and
	// shuffles the tests with it)
	k := mrb.kernelModule
	mrb.DefineModuleFunctionV(k, "srand", srand, ArgsOpt(1))
	// Kernel#rand is rb_f_rand: a Range, else rand(max.to_i.abs), else a
	// Float in [0, 1)
	mrb.DefineModuleFunctionV(k, "rand", func(mrb *MrbState, _ Value) Value {
		mt := mrb.defaultMT()
		if a := mrb.GetArgs(); len(a) > 0 && !a[0].IsNil() {
			vmax := a[0]
			if vmax.IsInt() && vmax.Int() > 0 { // the common rand(n)
				return mrb.Uint64Value(mt.limited(uint64(vmax.Int() - 1)))
			}
			v, err := mrb.randRange(nilValue, mt, vmax)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if v != falseValue {
				return v
			}
			iv, err := mrb.convertType(vmax, MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if toBig(iv).Sign() != 0 {
				if v, err = mrb.randInt(nilValue, mt, iv, false); err != nil {
					return mrb.RaiseError(err)
				}
				if !v.IsNil() {
					return v
				}
			}
		}
		return FloatValue(mt.real(true))
	}, ArgsOpt(1))
}

// randomArgs are the positional arguments of Array#shuffle/#sample and
// their random: keyword (Random when not given)
func (mrb *MrbState) randomArgs() ([]Value, Value) {
	args := mrb.GetArgs()
	kw := mrb.GetArgsKw()
	if len(args) > 0 && args[len(args)-1].Type() == MrbTTHash && (kw.Type() != MrbTTHash || kw == args[len(args)-1]) {
		kw, args = args[len(args)-1], args[:len(args)-1]
	}
	if kw.Type() == MrbTTHash {
		if v, ok := kw.hash().get(mrb, SymbolValue(mrb.Intern("random"))); ok {
			return args, v
		}
	}
	return args, mrb.randomClass().Value()
}

// randUptoLen is RAND_UPTO(max): 0...max from randgen (max > 0)
func (mrb *MrbState) randUptoLen(randgen Value, max int) (int, error) {
	r, err := mrb.ulongLimited(randgen, uint64(max-1))
	return int(r), err
}

// aryShuffle is rb_ary_shuffle_bang on s: from the end, j = RAND_UPTO(i),
// swap. checkLen reports whether the array changed under a generator.
func (mrb *MrbState) aryShuffle(randgen Value, ary *RArray, n int) error {
	for i := n; i > 1; {
		j, err := mrb.randUptoLen(randgen, i)
		if err != nil {
			return err
		}
		if ary.len() != n {
			return mrb.excErr(mrb.newExc(mrb.runtimeError, "modified during shuffle"))
		}
		i--
		s := ary.slice()
		s[i], s[j] = s[j], s[i]
	}
	return nil
}

// arySample is ary_sample (sample(n)): MRI's draws, so a seeded sample is
// MRI's
func (mrb *MrbState) arySample(randgen Value, ary *RArray, n int) (Value, error) {
	length := len(ary.slice())
	if n > length {
		n = length
	}
	if n <= 0 {
		return mrb.AryNew(), nil
	}
	if n <= 10 {
		var rnds, sorted, idx [10]int
		for i := 0; i < n; i++ {
			r, err := mrb.randUptoLen(randgen, length-i)
			if err != nil {
				return nilValue, err
			}
			rnds[i] = r
		}
		k := length
		length = len(ary.slice())
		if length < k {
			for i := 0; i < n; i++ {
				if rnds[i] >= length-i {
					return mrb.AryNew(), nil
				}
			}
		}
		if n > length {
			n = length
		}
		a := ary.slice()
		switch n {
		case 0:
			return mrb.AryNew(), nil
		case 1:
			return mrb.AryNewFromValues(a[rnds[0]]), nil
		case 2:
			i, j := rnds[0], rnds[1]
			if j >= i {
				j++
			}
			return mrb.AryNewFromValues(a[i], a[j]), nil
		case 3:
			i, j, k := rnds[0], rnds[1], rnds[2]
			l, g := j, i
			if j >= i {
				l = i
				j++
				g = j
			}
			if k >= l {
				k++
				if k >= g {
					k++
				}
			}
			return mrb.AryNewFromValues(a[i], a[j], a[k]), nil
		}
		sorted[0], idx[0] = rnds[0], rnds[0]
		for i := 1; i < n; i++ {
			k := rnds[i]
			j := 0
			for ; j < i; j++ {
				if k < sorted[j] {
					break
				}
				k++
			}
			copy(sorted[j+1:i+1], sorted[j:i])
			sorted[j], idx[i] = k, k
		}
		out := make([]Value, n)
		for i := 0; i < n; i++ {
			out[i] = a[idx[i]]
		}
		return mrb.aryValue(out), nil
	}
	// a partial Fisher-Yates shuffle: MRI's memo table and its copy-and-swap
	// draw the same numbers and pick the same elements
	rnd := make([]int, n)
	maxIdx := 0
	for i := 0; i < n; i++ {
		r, err := mrb.randUptoLen(randgen, length-i)
		if err != nil {
			return nilValue, err
		}
		rnd[i] = r + i
		maxIdx = max(maxIdx, rnd[i])
	}
	if len(ary.slice()) <= maxIdx {
		return mrb.AryNew(), nil
	}
	memo := make(map[int]int, n)
	at := func(i int) int {
		if v, ok := memo[i]; ok {
			return v
		}
		return i
	}
	out := make([]Value, n)
	for i := 0; i < n; i++ {
		j := rnd[i]
		i2, j2 := at(i), at(j)
		memo[j] = i2
		out[i] = ary.slice()[j2]
	}
	return mrb.aryValue(out), nil
}
