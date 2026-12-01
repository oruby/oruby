// Builtin fast paths of the arithmetic, comparison and index instructions.
// Port of: src/vm.c (OP_MATH, OP_CMP, vm_op_getidx)

package pure

import (
	"math"
	"math/big"
)

func arithSym(mrb *MrbState, op Opcode) MrbSym {
	switch op {
	case OpADD:
		return mrb.sym.add
	case OpSUB:
		return mrb.sym.sub
	case OpMUL:
		return mrb.sym.mul
	case OpDIV:
		return mrb.sym.div
	case OpEQ:
		return mrb.sym.eq
	case OpLT:
		return mrb.sym.lt
	case OpLE:
		return mrb.sym.le
	case OpGT:
		return mrb.sym.gt
	case OpGE:
		return mrb.sym.ge
	}
	return 0
}

// fastArith is the builtin path of OP_ADD/SUB/MUL/DIV (OP_MATH).
func (mrb *MrbState) fastArith(op Opcode, x, y Value) (Value, bool) {
	if mrb.bopRedefined {
		return nilValue, false
	}
	switch {
	case x.tt == MrbTTInteger && y.tt == MrbTTInteger:
		a, b := int64(x.n), int64(y.n)
		switch op {
		case OpADD:
			z := a + b
			if (z > a) == (b > 0) {
				return IntValue(z), true
			}
		case OpSUB:
			z := a - b
			if (z < a) == (b > 0) {
				return IntValue(z), true
			}
		case OpMUL:
			if a == 0 || b == 0 {
				return IntValue(0), true
			}
			z := a * b
			if z/b == a && !(a == -1 && b == math.MinInt64) && !(b == -1 && a == math.MinInt64) {
				return IntValue(z), true
			}
		case OpDIV:
			if b == 0 {
				mrb.exc = mrb.newExc(mrb.zeroDivError, "divided by 0").basic()
				return nilValue, true
			}
			if a == math.MinInt64 && b == -1 {
				break
			}
			return IntValue(floorDiv(a, b)), true
		}
		// overflow: go through bigint
		r := mrb.bigArith(op, big.NewInt(a), big.NewInt(b))
		return r, true
	case (x.tt == MrbTTFloat || x.tt == MrbTTInteger) && (y.tt == MrbTTFloat || y.tt == MrbTTInteger):
		a, b := x.Float(), y.Float()
		switch op {
		case OpADD:
			return FloatValue(a + b), true
		case OpSUB:
			return FloatValue(a - b), true
		case OpMUL:
			return FloatValue(a * b), true
		case OpDIV:
			return FloatValue(a / b), true
		}
	case op == OpADD && x.tt == MrbTTString && y.tt == MrbTTString && x.str().c == mrb.stringClass:
		xs, ys := x.str().b, y.str().b
		nb := make([]byte, 0, len(xs)+len(ys))
		nb = append(append(nb, xs...), ys...)
		return mrb.strValue(nb), true
	}
	return nilValue, false
}

// fastCompare is the builtin path of OP_EQ/LT/LE/GT/GE (OP_CMP).
func (mrb *MrbState) fastCompare(op Opcode, x, y Value) (Value, bool) {
	if mrb.bopRedefined {
		return nilValue, false
	}
	if op == OpEQ {
		if x.Identical(y) && !(x.tt == MrbTTFloat && math.IsNaN(x.Float())) &&
			(x.Immediate() || !mrb.classDefinesEq(x)) {
			return trueValue, true
		}
		if x.tt == MrbTTSymbol {
			return falseValue, true
		}
		if x.tt == MrbTTString && y.tt == MrbTTString && x.str().c == mrb.stringClass {
			return BoolValue(string(x.str().b) == string(y.str().b)), true
		}
	}
	isNum := func(v Value) bool { return v.tt == MrbTTInteger || v.tt == MrbTTFloat }
	if !isNum(x) || !isNum(y) {
		return nilValue, false
	}
	var r bool
	if x.tt == MrbTTInteger && y.tt == MrbTTInteger {
		a, b := int64(x.n), int64(y.n)
		switch op {
		case OpEQ:
			r = a == b
		case OpLT:
			r = a < b
		case OpLE:
			r = a <= b
		case OpGT:
			r = a > b
		case OpGE:
			r = a >= b
		}
	} else {
		a, b := x.Float(), y.Float()
		switch op {
		case OpEQ:
			r = a == b
		case OpLT:
			r = a < b
		case OpLE:
			r = a <= b
		case OpGT:
			r = a > b
		case OpGE:
			r = a >= b
		}
	}
	return BoolValue(r), true
}

func (mrb *MrbState) classDefinesEq(v Value) bool {
	m, owner := mrb.FindMethod(mrb.ClassOf(v), mrb.sym.eq)
	return m.Defined() && owner != mrb.basicObjectClass && owner != mrb.kernelModule && realOwner(owner) != mrb.kernelModule
}

// fastAref is OP_GETIDX's builtin path for Array, Hash and String.
func (mrb *MrbState) fastAref(recv, idx Value) (Value, bool) {
	if mrb.bopRedefined {
		return nilValue, false
	}
	switch recv.tt {
	case MrbTTArray:
		if recv.ary().c != mrb.arrayClass || idx.tt != MrbTTInteger {
			return nilValue, false
		}
		return aryEntry(recv.ary().a, int(int64(idx.n))), true
	case MrbTTHash:
		if recv.hash().c != mrb.hashClass {
			return nilValue, false
		}
		h := recv.hash()
		if v, ok := h.get(mrb, idx); ok {
			return v, true
		}
		if h.defProc != nil || !h.ifnone.IsNil() {
			return nilValue, false
		}
		return nilValue, true
	}
	return nilValue, false
}

// fastAset is OP_SETIDX's builtin path.
func (mrb *MrbState) fastAset(recv, idx, v Value) bool {
	if mrb.bopRedefined {
		return false
	}
	switch recv.tt {
	case MrbTTArray:
		if recv.ary().c != mrb.arrayClass || idx.tt != MrbTTInteger || recv.basic().frozen {
			return false
		}
		i := int(int64(idx.n))
		if i < 0 {
			i += len(recv.ary().a)
			if i < 0 {
				return false
			}
		}
		mrb.arySet(recv.ary(), i, v)
		return true
	case MrbTTHash:
		if recv.hash().c != mrb.hashClass || recv.basic().frozen {
			return false
		}
		recv.hash().set(mrb, idx, v)
		return true
	}
	return false
}

// intAddSub adds or subtracts two Integers, reporting overflow (then the
// caller takes the Bigint path). Small enough to inline into the loop.
func intAddSub(op Opcode, a, b int64) (int64, bool) {
	if op == OpADD {
		z := a + b
		return z, (z > a) == (b > 0) || b == 0
	}
	if op == OpSUB {
		z := a - b
		return z, (z < a) == (b > 0) || b == 0
	}
	return 0, false
}

// intCompare is OP_EQ/LT/LE/GT/GE on two Integers.
func intCompare(op Opcode, a, b int64) bool {
	switch op {
	case OpLT:
		return a < b
	case OpLE:
		return a <= b
	case OpGT:
		return a > b
	case OpGE:
		return a >= b
	}
	return a == b
}

// addILV is OP_ADDILV/OP_SUBILV beyond Integers: R[a] = R[a] +/- imm for
// Floats, else the operator method called from Go (R[a] is a local, so the
// call cannot be laid out over the registers above it).
func (mrb *MrbState) addILV(sub bool, a int, imm uint16) error {
	aop := OpADD
	if sub {
		aop = OpSUB
	}
	c := mrb.c
	base := c.cis[c.ci].base
	if v, ok := mrb.fastArith(aop, c.stack[base+a], IntValue(int64(imm))); ok {
		c.stack[base+a] = v
		return nil
	}
	v, err := mrb.FuncallArgv(c.stack[base+a], arithSym(mrb, aop), []Value{IntValue(int64(imm))}, nil)
	if err != nil {
		return err
	}
	c.stack[c.cis[c.ci].base+a] = v
	return nil
}
