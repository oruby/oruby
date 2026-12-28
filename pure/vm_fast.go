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
	case x.IsInt() && y.IsInt():
		a, b := x.Int(), y.Int()
		switch op {
		case OpADD:
			z := a + b
			if fitsFixnum(z) {
				return IntValue(z), true
			}
		case OpSUB:
			z := a - b
			if fitsFixnum(z) {
				return IntValue(z), true
			}
		case OpMUL:
			if a == 0 || b == 0 {
				return IntValue(0), true
			}
			z := a * b
			if z/b == a && fitsFixnum(z) {
				return IntValue(z), true
			}
		case OpDIV:
			if b == 0 {
				mrb.exc = mrb.newExc(mrb.zeroDivError, "divided by 0").basic()
				return nilValue, true
			}
			q := floorDiv(a, b)
			if fitsFixnum(q) {
				return IntValue(q), true
			}
		}
		// overflow: go through bigint
		r := mrb.bigArith(op, big.NewInt(a), big.NewInt(b))
		return r, true
	case (x.IsFloat() || x.IsInt()) && (y.IsFloat() || y.IsInt()):
		a, b := x.Float(), y.Float()
		switch op {
		case OpADD:
			return mrb.FloatValue(a + b), true
		case OpSUB:
			return mrb.FloatValue(a - b), true
		case OpMUL:
			return mrb.FloatValue(a * b), true
		case OpDIV:
			return mrb.FloatValue(a / b), true
		}
	case op == OpADD && x.Type() == MrbTTString && y.Type() == MrbTTString && x.str().classID == classIDOf(mrb.stringClass):
		enc, ok := strCompat(x.str(), y.str())
		if !ok {
			return nilValue, false // String#+ raises
		}
		xs, ys := x.str().bytes(), y.str().bytes()
		nb := make([]byte, 0, len(xs)+len(ys))
		nb = append(append(nb, xs...), ys...)
		v := mrb.strValue(nb)
		v.str().flags |= enc
		return v, true
	}
	return nilValue, false
}

// fastCompare is the builtin path of OP_EQ/LT/LE/GT/GE (OP_CMP).
// pastFloat reports an Integer a Float may not hold exactly.
func pastFloat(i int64) bool { return i > 1<<53 || i < -1<<53 }

func (mrb *MrbState) fastCompare(op Opcode, x, y Value) (Value, bool) {
	if mrb.bopRedefined {
		return nilValue, false
	}
	if op == OpEQ {
		if x.Identical(y) && !(x.IsFloat() && math.IsNaN(x.Float())) &&
			(x.Immediate() || !mrb.classDefinesEq(x)) {
			return trueValue, true
		}
		if x.IsSym() {
			return falseValue, true
		}
		if x.Type() == MrbTTString && y.Type() == MrbTTString && x.str().classID == classIDOf(mrb.stringClass) {
			return BoolValue(strEqual(x.str(), y.str())), true
		}
	}
	isNum := func(v Value) bool { return v.IsInt() || v.IsFloat() }
	if !isNum(x) || !isNum(y) {
		return nilValue, false
	}
	var r bool
	if x.IsInt() && y.IsInt() {
		a, b := x.Int(), y.Int()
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
	} else if x.IsInt() && pastFloat(x.Int()) || y.IsInt() && pastFloat(y.Int()) {
		r = intFloatCompare(op, x, y)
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
	switch recv.Type() {
	case MrbTTArray:
		if recv.ary().classID != classIDOf(mrb.arrayClass) || !idx.IsInt() {
			return nilValue, false
		}
		return aryEntry(recv.ary().slice(), int(idx.Int())), true
	case MrbTTHash:
		if recv.hash().classID != classIDOf(mrb.hashClass) {
			return nilValue, false
		}
		h := recv.hash()
		if v, ok := h.get(mrb, idx); ok {
			return v, true
		}
		if h.defProc != nil || !h.ifnone.IsNil() || mrb.exc != nil {
			return nilValue, false // exc: of the key's #hash or #eql?
		}
		return nilValue, true
	}
	return nilValue, false
}

// fastAset is OP_SETIDX's builtin path; false with mrb.exc set: it raised.
func (mrb *MrbState) fastAset(recv, idx, v Value) bool {
	if mrb.bopRedefined {
		return false
	}
	switch recv.Type() {
	case MrbTTArray:
		if recv.ary().classID != classIDOf(mrb.arrayClass) || !idx.IsInt() || recv.basic().frozen {
			return false
		}
		i := int(idx.Int())
		if i < 0 {
			i += len(recv.ary().slice())
			if i < 0 {
				return false
			}
		}
		mrb.arySet(recv.ary(), i, v)
		return true
	case MrbTTHash:
		if recv.hash().classID != classIDOf(mrb.hashClass) || recv.basic().frozen {
			return false
		}
		if recv.hash().iter > 0 {
			return false // Hash#[]= checks for a new key
		}
		recv.hash().set(mrb, idx, v)
		return mrb.exc == nil
	}
	return false
}

// intAddSub adds or subtracts two Integers, reporting overflow (then the
// caller takes the Bigint path). Small enough to inline into the loop.
func intAddSub(op Opcode, a, b int64) (int64, bool) {
	if op == OpADD {
		z := a + b
		return z, fitsFixnum(z)
	}
	if op == OpSUB {
		z := a - b
		return z, fitsFixnum(z)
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

func (mrb *MrbState) vmFastArith(ci *CallInfo, op Opcode, x, y Value) (Value, bool) {
	if len(ci.refinementScope()) != 0 {
		return nilValue, false
	}
	return mrb.fastArith(op, x, y)
}

func (mrb *MrbState) vmFastCompare(ci *CallInfo, op Opcode, x, y Value) (Value, bool) {
	if len(ci.refinementScope()) != 0 {
		return nilValue, false
	}
	return mrb.fastCompare(op, x, y)
}

func (mrb *MrbState) vmFastAref(ci *CallInfo, recv, index Value) (Value, bool) {
	if len(ci.refinementScope()) != 0 {
		return nilValue, false
	}
	return mrb.fastAref(recv, index)
}

func (mrb *MrbState) vmFastAset(ci *CallInfo, recv, index, value Value) bool {
	return len(ci.refinementScope()) == 0 && mrb.fastAset(recv, index, value)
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
	ci := c.cis[c.ci]
	base := ci.base
	if v, ok := mrb.vmFastArith(ci, aop, c.stack[base+a], IntValue(int64(imm))); ok {
		c.stack[base+a] = v
		return nil
	}
	recv, name := c.stack[base+a], arithSym(mrb, aop)
	arg := []Value{IntValue(int64(imm))}
	var v Value
	var err error
	if scope := ci.refinementScope(); len(scope) > 0 {
		method, owner := lookupRefinedMethod(scope, mrb.ClassOf(recv), name, nil)
		v, err = mrb.callFoundMethod(recv, name, method, owner, arg, nil)
	} else {
		v, err = mrb.FuncallArgv(recv, name, arg, nil)
	}
	if err != nil {
		return err
	}
	c.stack[c.cis[c.ci].base+a] = v
	return nil
}
