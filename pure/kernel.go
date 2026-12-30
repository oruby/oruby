// Kernel module functions (puts, p, raise, loop, ...).
// Port of: src/kernel.c, mrbgems/mruby-io (puts/print/p)

package pure

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (mrb *MrbState) initKernel() {
	k := mrb.kernelModule
	k.DefineClassMethodV("__oruby_dstr_enc", func(mrb *MrbState, self Value) Value {
		value, encoding := mrb.GetArgs2()
		if value.IsString() && bytes.IndexFunc(value.Bytes(), func(r rune) bool { return r >= 128 }) == -1 {
			if _, err := mrb.Funcall(value, "force_encoding", encoding); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return value
	}, ArgsReq(2))
	mrb.DefineModuleFunctionV(k, "puts", kernelPuts, ArgsAny())
	mrb.DefineModuleFunctionV(k, "warn", kernelWarn, ArgsAny())
	mrb.DefineModuleFunctionV(k, "print", kernelPrint, ArgsAny())
	mrb.DefineModuleFunctionV(k, "printf", kernelPrintf, ArgsAny())
	mrb.DefineModuleFunctionV(k, "p", kernelP, ArgsAny())
	mrb.DefineModuleFunctionV(k, "putc", func(mrb *MrbState, _ Value) Value {
		c := mrb.GetArgsFirst()
		b := []byte{0}
		if c.Type() == MrbTTString {
			b = c.str().bytes()
			_, n := utf8.DecodeRune(b)
			b = b[:n]
		} else {
			n, err := mrb.convertType(c, MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			b[0] = byte(n.Int())
		}
		if err := mrb.writeOut(b); err != nil {
			return mrb.RaiseError(err)
		}
		return c
	}, ArgsReq(1))
	// Kernel#pp loads pp.rb, which defines the real one (MRI's prelude.rb)
	mrb.DefineModuleFunctionV(k, "pp", func(mrb *MrbState, self Value) Value {
		args := append([]Value(nil), mrb.GetArgs()...)
		if _, err := mrb.Require("pp"); err != nil {
			return mrb.RaiseError(err)
		}
		v, err := mrb.FuncallArgv(self, mrb.Intern("pp"), args, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsAny())
	mrb.DefineModuleFunctionV(k, "raise", kernelRaise, ArgsOpt(3)|ArgsKey(1, false))
	mrb.DefineModuleFunctionV(k, "fail", kernelRaise, ArgsOpt(3)|ArgsKey(1, false))
	mrb.DefineModuleFunctionV(k, "block_given?", kernelBlockGiven, ArgsNone())
	// block_given? reads its caller's frame, so it needs a frame of its own
	bg := mrb.Intern("block_given?")
	for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
		m, _ := c.mt.get(bg)
		m.flags |= methodFlagNeedsFrame
		mrb.DefineMethodRaw(c, bg, m)
	}
	mrb.DefineModuleFunctionV(k, "loop", kernelLoop, ArgsNone())
	mrb.DefineModuleFunctionV(k, "lambda", kernelLambda, ArgsNone())
	mrb.DefineModuleFunctionV(k, "proc", kernelProc, ArgsNone())
	for _, fnName := range []string{"lambda", "proc"} {
		sym := mrb.Intern(fnName)
		for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
			m, _ := c.mt.get(sym)
			m.flags |= methodFlagNeedsFrame
			mrb.DefineMethodRaw(c, sym, m)
		}
	}
	mrb.DefineModuleFunctionV(k, "format", kernelFormat, ArgsAny())
	mrb.DefineModuleFunctionV(k, "sprintf", kernelFormat, ArgsAny())
	kernelYieldSelf := func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("yield_self")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		v, err := mrb.Yield(blk, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	mrb.DefineMethodV(k, "yield_self", kernelYieldSelf, ArgsNone())
	mrb.DefineMethodV(k, "then", kernelYieldSelf, ArgsNone())
	kernelArrayFn := func(mrb *MrbState, _ Value) Value {
		v := mrb.GetArgsFirst()
		if v.IsNil() {
			return mrb.AryNew()
		}
		if v.Type() == MrbTTArray {
			return v
		}
		if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_ary")); ok || err != nil {
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !r.IsNil() {
				if r.Type() != MrbTTArray {
					return mrb.Raisef(mrb.typeError, "can't convert %s to Array", mrb.typeNameForError(v))
				}
				return r
			}
		}
		if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_a")); ok || err != nil {
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !r.IsNil() {
				if r.Type() != MrbTTArray {
					return mrb.Raisef(mrb.typeError, "can't convert %s to Array", mrb.typeNameForError(v))
				}
				return r
			}
		}
		return mrb.aryValue([]Value{v})
	}
	arraySym := mrb.Intern("Array")
	mrb.DefineMethodRaw(mrb.singletonClassOf(&k.RBasic), arraySym, Method{Func: kernelArrayFn, Aspec: ArgsReq(1), special: methodKernelArray})
	mrb.DefineMethodRaw(k, arraySym, Method{Func: kernelArrayFn, Aspec: ArgsReq(1), Vis: VisPrivate, special: methodKernelArray})
	kernelHashFn := func(mrb *MrbState, _ Value) Value {
		v := mrb.GetArgsFirst()
		if v.IsNil() || (v.Type() == MrbTTArray && len(v.ary().slice()) == 0) {
			return mrb.HashNew()
		}
		if v.Type() == MrbTTHash {
			return v
		}
		if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_hash")); ok || err != nil {
			if err != nil {
				return mrb.RaiseError(err)
			}
			if r.Type() == MrbTTHash {
				return r
			}
		}
		return mrb.Raisef(mrb.typeError, "can't convert %s into Hash", mrb.typeNameForError(v))
	}
	hashSym := mrb.Intern("Hash")
	mrb.DefineMethodRaw(mrb.singletonClassOf(&k.RBasic), hashSym, Method{Func: kernelHashFn, Aspec: ArgsReq(1), special: methodKernelHash})
	mrb.DefineMethodRaw(k, hashSym, Method{Func: kernelHashFn, Aspec: ArgsReq(1), Vis: VisPrivate, special: methodKernelHash})
	mrb.DefineModuleFunctionV(k, "Integer", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		exc, ok := mrb.parseExceptionKw(&args)
		if !ok {
			return nilValue
		}
		if len(args) < 1 || len(args) > 2 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..2)", len(args))
		}
		v := args[0]
		base := 0
		hasBase := len(args) == 2
		if hasBase {
			bv, err := mrb.convertType(args[1], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				if !exc {
					return nilValue
				}
				return mrb.RaiseError(err)
			}
			if !bv.IsInt() {
				return mrb.Raise(mrb.rangeError, "bignum too big to convert into 'long'")
			}
			base = int(bv.Int())
		}
		if v.IsNil() {
			if !exc {
				return nilValue
			}
			if hasBase {
				return mrb.Raise(mrb.argumentError, "base specified for non string value")
			}
			return mrb.Raise(mrb.typeError, "can't convert nil into Integer")
		}
		if v.IsInteger() {
			if hasBase {
				if !exc {
					return nilValue
				}
				return mrb.Raise(mrb.argumentError, "base specified for non string value")
			}
			return v
		}
		if v.Type() == MrbTTFloat {
			if hasBase {
				if !exc {
					return nilValue
				}
				return mrb.Raise(mrb.argumentError, "base specified for non string value")
			}
			if !exc && (math.IsNaN(v.Float()) || math.IsInf(v.Float(), 0)) {
				return nilValue
			}
			return mrb.floatToInt(v.Float())
		}
		if v.Type() != MrbTTString {
			// an error of to_int does not count (rb_convert_to_integer)
			if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_int")); ok && err == nil {
				if r.IsInteger() {
					if hasBase {
						if !exc {
							return nilValue
						}
						return mrb.Raise(mrb.argumentError, "base specified for non string value")
					}
					return r
				}
			}
			if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_str")); ok || err != nil {
				if err != nil {
					if !exc {
						return nilValue
					}
					return mrb.RaiseError(err)
				}
				if r.Type() == MrbTTString {
					v = r
				}
			}
		}
		if v.Type() == MrbTTString {
			if err := mrb.asciiCompat(v); err != nil {
				return mrb.RaiseError(err)
			}
			res, err := parseRubyInt(mrb, v.String(), base, exc)
			if mrb.exc != nil {
				return nilValue // the radix: also with exception: false
			}
			if err != nil {
				if !exc {
					return nilValue
				}
				return mrb.RaiseError(err)
			}
			return res
		}
		if hasBase {
			if !exc {
				return nilValue
			}
			return mrb.Raise(mrb.argumentError, "base specified for non string value")
		}
		if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_i")); ok || err != nil {
			if err != nil {
				if !exc {
					return nilValue
				}
				return mrb.RaiseError(err)
			}
			if r.IsInteger() {
				return r
			}
			if !exc {
				return nilValue
			}
			name := mrb.typeNameForError(v)
			return mrb.Raisef(mrb.typeError, "can't convert %s into Integer (%s#to_i gives %s)", name, name, mrb.typeNameForError(r))
		}
		if !exc {
			return nilValue
		}
		return mrb.Raisef(mrb.typeError, "can't convert %s into Integer", mrb.typeNameForError(v))
	}, ArgsArg(1, 2))
	mrb.DefineModuleFunctionV(k, "Float", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		exc, ok := mrb.parseExceptionKw(&args)
		if !ok {
			return nilValue
		}
		if len(args) != 1 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1)", len(args))
		}
		v := args[0]
		switch v.Type() {
		case MrbTTFalse, MrbTTTrue: // nil has a to_f, which is not asked
			if !exc {
				return nilValue
			}
			return mrb.Raisef(mrb.typeError, "can't convert %s into Float", mrb.typeNameForError(v))
		case MrbTTFloat:
			return v
		case MrbTTInteger, MrbTTBigInt:
			return FloatValue(numToF(v))
		case MrbTTString:
			if err := mrb.asciiCompat(v); err != nil {
				return mrb.RaiseError(err)
			}
			f, err := parseRubyFloat(mrb, v.String(), exc)
			if err != nil {
				if !exc {
					return nilValue
				}
				return mrb.RaiseError(err)
			}
			return FloatValue(f)
		}
		if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_f")); ok || err != nil {
			if err != nil {
				if !exc {
					return nilValue
				}
				return mrb.RaiseError(err)
			}
			if r.Type() == MrbTTFloat {
				return r
			}
			if !exc {
				return nilValue
			}
			name := mrb.typeNameForError(v)
			return mrb.Raisef(mrb.typeError, "can't convert %s into Float (%s#to_f gives %s)", name, name, mrb.typeNameForError(r))
		}
		if !exc {
			return nilValue
		}
		return mrb.Raisef(mrb.typeError, "can't convert %s into Float", mrb.typeNameForError(v))
	}, ArgsArg(1, 1))
	mrb.DefineModuleFunctionV(k, "String", func(mrb *MrbState, _ Value) Value {
		v := mrb.GetArgsFirst()
		if v.Type() == MrbTTString {
			return v
		}
		if r, ok, err := mrb.CheckFuncall(v, mrb.Intern("to_str")); ok || err != nil {
			if err != nil {
				return mrb.RaiseError(err)
			}
			if r.Type() == MrbTTString {
				return r
			}
		}
		r, ok, err := mrb.CheckFuncall(v, mrb.sym.toS)
		if err != nil {
			return mrb.RaiseError(err)
		}
		name := mrb.typeNameForError(v)
		if !ok {
			return mrb.Raisef(mrb.typeError, "can't convert %s into String", name)
		}
		if r.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "can't convert %s into String (%s#to_s gives %s)", name, name, mrb.typeNameForError(r))
		}
		return r
	}, ArgsReq(1))
	uncaughtThrowErr := mrb.DefineClass("UncaughtThrowError", mrb.argumentError)
	mrb.DefineMethodV(uncaughtThrowErr, "tag", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "tag") }, ArgsNone())
	mrb.DefineMethodV(uncaughtThrowErr, "value", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "value") }, ArgsNone())
	uncaughtThrow := func(tag, val Value) Value {
		exc := mrb.newExc(uncaughtThrowErr, "uncaught throw "+mrb.inspectString(tag))
		_ = mrb.SetIV(exc, "tag", tag) // hidden, as MRI's
		_ = mrb.SetIV(exc, "value", val)
		return mrb.RaiseError(mrb.rubyError(exc.basic()))
	}
	throwClass := mrb.newClass(nil)
	var throwMsg Value // the shared frozen message, made on the first throw
	mrb.DefineModuleFunctionV(k, "catch", func(mrb *MrbState, _ Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			return mrb.Raise(mrb.argumentError, "no block given")
		}
		args := mrb.GetArgs()
		var tag Value
		if len(args) > 0 {
			tag = args[0]
		} else {
			tag = mrb.allocObject(mrb.objectClass)
		}
		c := mrb.c
		c.catchDepth++
		v, err := mrb.Yield(blk, tag)
		c.catchDepth--
		if err == nil {
			return v
		}
		if re, ok := err.(*RubyError); ok && re.exc != nil && re.exc.classID == classIDOf(throwClass) {
			te := re.Exception().exc()
			tTag, tVal := te.throwTag, te.throwVal
			if eq, eqErr := mrb.eqValue(tTag, tag); eqErr == nil && eq.Truthy() {
				return tVal
			}
			if mrb.c.catchDepth == 0 {
				return uncaughtThrow(tTag, tVal)
			}
		}
		return mrb.RaiseError(err)
	}, ArgsOpt(1))
	mrb.DefineModuleFunctionV(k, "throw", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		tag := args[0]
		val := nilValue
		if len(args) > 1 {
			val = args[1]
		}
		if mrb.c.catchDepth == 0 {
			return uncaughtThrow(tag, val)
		}
		// tag and value in the exception's own fields, and one shared
		// frozen message: a throw makes only the exception object
		e := &RException{}
		e.tt = MrbTTException
		e.setClass(throwClass)
		if throwMsg == 0 {
			throwMsg = mrb.fstring("uncaught throw")
		}
		e.mesg = throwMsg
		e.noBacktrace = true
		e.throwTag, e.throwVal = tag, val
		mrb.exc = mrb.registerObj(&e.RBasic).basic()
		return nilValue
	}, ArgsArg(1, 1))
	// Kernel.__responds?(obj, meth) and Kernel.__cname(obj): the helpers the
	// shared Ruby libraries (io_methods.rb) use, as the cgo build's
	// core_ext/00_convert.rb has them
	mrb.DefineClassMethodV(k, "__responds?", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		obj, meth := args[0], mrb.symArg(args[1])
		respondTo := mrb.Intern("respond_to?")
		if mrb.IsKindOf(obj, mrb.kernelModule) || mrb.RespondTo(obj, respondTo) {
			r, err := mrb.FuncallArgv(obj, respondTo, []Value{SymbolValue(meth), trueValue}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return BoolValue(r.Truthy())
		}
		return BoolValue(mrb.RespondTo(obj, meth))
	}, ArgsReq(2))
	// rb_num2long: an Integer, a Float truncated, or #to_int
	mrb.DefineClassMethodV(k, "__to_int", func(mrb *MrbState, _ Value) Value {
		obj := mrb.GetArgsFirst()
		switch {
		case obj.IsInt() || obj.Type() == MrbTTBigInt:
			return obj
		case obj.IsFloat():
			f := obj.Float()
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return mrb.Raise(mrb.floatDomainError, FloatToS(f))
			}
			return mrb.floatToInt(math.Trunc(f))
		}
		v, err := mrb.convertType(obj, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__cname", func(mrb *MrbState, _ Value) Value {
		obj := mrb.GetArgsFirst()
		switch {
		case obj.IsNil():
			return mrb.StrNew("nil")
		case obj.IsTrue():
			return mrb.StrNew("true")
		case obj.IsFalse():
			return mrb.StrNew("false")
		}
		return mrb.ObjClass(obj).Value()
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "__implicit", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		if len(args) < 2 || len(args) > 3 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 2..3)", len(args))
		}
		obj, klassVal := args[0], args[1]
		klass := klassVal.Class()
		if klass != nil && mrb.IsKindOf(obj, klass) {
			return obj
		}
		var meth MrbSym
		if len(args) == 3 {
			meth = mrb.symArg(args[2])
		} else {
			switch klass {
			case mrb.stringClass:
				meth = mrb.Intern("to_str")
			case mrb.integerClass:
				meth = mrb.Intern("to_int")
			case mrb.arrayClass:
				meth = mrb.Intern("to_ary")
			case mrb.hashClass:
				meth = mrb.Intern("to_hash")
			case mrb.symbolClass:
				meth = mrb.Intern("to_sym")
			case mrb.floatClass:
				meth = mrb.Intern("to_f")
			default:
				if klass != nil && mrb.ClassName(klass) == "IO" {
					meth = mrb.Intern("to_io")
				}
			}
		}
		if meth == 0 || !mrb.RespondTo(obj, meth) {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into %s", mrb.typeNameForError(obj), mrb.ClassName(klass))
		}
		res, err := mrb.Funcall(obj, mrb.Name(meth))
		if err != nil {
			return mrb.RaiseError(err)
		}
		if klass != nil && !mrb.IsKindOf(res, klass) {
			return mrb.Raisef(mrb.typeError, "can't convert %s into %s (%s#%s gives %s)", mrb.typeNameForError(obj), mrb.ClassName(klass), mrb.typeNameForError(obj), mrb.Name(meth), mrb.typeNameForError(res))
		}
		return res
	}, ArgsArg(2, 1))
	requireFile := func(mrb *MrbState, req, relDir string) (bool, error) {
		if relDir == "" {
			if loaded, err := mrb.featureLoaded(req); loaded || err != nil {
				return false, err
			}
			if req == "nokogiri" && mrb.ClassDefined("Nokogiri") {
				mrb.features[req] = struct{}{}
				return false, nil
			}
		}
		if mrb.EvalCompiler() != nil {
			hasRb := strings.HasSuffix(req, ".rb")
			tryFile := func(p string) (bool, error, bool) {
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					abs, _ := filepath.Abs(p)
					if loaded, err := mrb.featureLoaded(abs); loaded || err != nil {
						return false, err, true
					}
					src, err := os.ReadFile(abs)
					if err != nil {
						return false, err, true
					}
					names := []string{abs}
					if relDir == "" {
						names = append(names, req)
					}
					err = mrb.loadFeature(names, func() error {
						_, err := mrb.EvalString(string(src), abs, 1, mrb.topSelf, mrb.objectClass)
						return err
					})
					if err != nil {
						return false, err, true
					}
					if lf := mrb.GetGV("$LOADED_FEATURES"); lf.Type() == MrbTTArray {
						mrb.AryPush(lf, mrb.StrNew(abs))
					}
					return true, nil, true
				}
				return false, nil, false
			}
			tryDisk := func(p string) (bool, error, bool) {
				if ok, err, hit := tryFile(p); hit {
					return ok, err, true
				}
				if !hasRb {
					return tryFile(p + ".rb")
				}
				return false, nil, false
			}
			if relDir != "" {
				if !IsOrbVirtualPath(relDir) {
					if ok, err, hit := tryDisk(filepath.Join(relDir, req)); hit {
						return ok, err
					}
				}
			} else if filepath.IsAbs(req) {
				if !IsOrbVirtualPath(req) {
					if ok, err, hit := tryDisk(req); hit {
						return ok, err
					}
				}
			} else if lp := mrb.GetGV("$LOAD_PATH"); lp.Type() == MrbTTArray {
				for _, entry := range lp.ary().live() {
					if entry.Type() != MrbTTString {
						continue
					}
					dir := string(entry.str().bytes())
					if IsOrbVirtualPath(dir) {
						continue
					}
					if ok, err, hit := tryDisk(filepath.Join(dir, req)); hit {
						return ok, err
					}
				}
			}
		}
		feature := req
		if relDir != "" && !filepath.IsAbs(req) {
			// require_relative: the caller's directory, a mounted bundle's too
			feature = filepath.Join(relDir, req)
		}
		ok, err := mrb.Require(feature)
		if err == nil && ok {
			if lf := mrb.GetGV("$LOADED_FEATURES"); lf.Type() == MrbTTArray {
				mrb.AryPush(lf, mrb.StrNew(req))
			}
		}
		return ok, err
	}
	mrb.DefineModuleFunctionV(k, "require", func(mrb *MrbState, self Value) Value {
		v, err := mrb.pathValue(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		ok, err := requireFile(mrb, v.String(), "")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(ok)
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "require_relative", func(mrb *MrbState, self Value) Value {
		v, err := mrb.pathValue(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		relDir := ""
		if cf := callerFile(mrb); cf != "" && !filepath.IsAbs(v.String()) {
			relDir = filepath.Dir(mrb.orbSourcePath(cf))
		}
		ok, err := requireFile(mrb, v.String(), relDir)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(ok)
	}, ArgsReq(1))
	rrSym := mrb.Intern("require_relative")
	for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
		m, _ := c.mt.get(rrSym)
		m.flags |= methodFlagNeedsFrame
		mrb.DefineMethodRaw(c, rrSym, m)
	}
	// alias $new $old: the compiler rewrites the references (prism.go) and
	// keeps the alias for what it compiles later; running it does nothing here.
	// A source evaluated in a program that has the alias as bytecode only does
	// not know it.
	mrb.DefineClassMethodV(k, "__oruby_alias_gvar__", func(*MrbState, Value) Value { return nilValue }, ArgsReq(2))
	mrb.DefineModuleFunctionV(k, "load", kernelLoad, ArgsArg(1, 1))
	mrb.DefineModuleFunctionV(k, "eval", kernelEval, ArgsArg(1, 3))
	mrb.DefineModuleFunctionV(k, "autoload", func(mrb *MrbState, _ Value) Value {
		name, file := mrb.GetArgs2()
		k, ok := mrb.nameArg(name)
		if !ok {
			return nilValue
		}
		return mrb.autoloadArgs(mrb.objectClass, name, k, file)
	}, ArgsReq(2))
	mrb.DefineModuleFunctionV(k, "autoload?", func(mrb *MrbState, _ Value) Value {
		if p, ok := mrb.GetAutoload(mrb.objectClass, mrb.symArg(mrb.GetArgsFirst())); ok {
			return mrb.StrNew(p)
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "__ENCODING__", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew("UTF-8")
	}, ArgsNone())
	mrb.DefineModuleFunctionV(k, "__dir__", kernelDir, ArgsNone())
	mrb.DefineModuleFunctionV(k, "caller_locations", kernelCallerLocations, ArgsOpt(2))
	mrb.DefineModuleFunctionV(k, "caller", kernelCaller, ArgsOpt(2))
	for _, fnName := range []string{"__dir__", "caller_locations", "caller"} {
		sym := mrb.Intern(fnName)
		for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
			m, _ := c.mt.get(sym)
			m.flags |= methodFlagNeedsFrame
			mrb.DefineMethodRaw(c, sym, m)
		}
	}
	if tv := mrb.constGetOpt(mrb.objectClass, mrb.Intern("Thread")); tv.Type() == MrbTTClass {
		btCls := mrb.DefineClassUnder(tv.class(), "Backtrace", mrb.objectClass)
		locCls := mrb.DefineClassUnder(btCls, "Location", mrb.objectClass)
		locCls.DefineMethodV("path", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@path") }, ArgsNone())
		locCls.DefineMethodV("absolute_path", func(mrb *MrbState, self Value) Value {
			p := mrb.GetIV(self, "@path")
			if p.Type() == MrbTTString {
				if vp := mrb.orbSourcePath(p.String()); vp != p.String() {
					return mrb.StrNew(vp) // code from a mounted bundle
				}
			}
			return p
		}, ArgsNone())
		locCls.DefineMethodV("lineno", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@lineno") }, ArgsNone())
		locCls.DefineMethodV("label", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@label") }, ArgsNone())
		locCls.DefineMethodV("base_label", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@label") }, ArgsNone())
		locToS := func(mrb *MrbState, self Value) Value {
			p := mrb.GetIV(self, "@path").String()
			ln := mrb.GetIV(self, "@lineno").Int()
			lbl := mrb.GetIV(self, "@label")
			if lbl.IsNil() || lbl.String() == "" {
				return mrb.StrNew(fmt.Sprintf("%s:%d", p, ln))
			}
			return mrb.StrNew(fmt.Sprintf("%s:%d:in '%s'", p, ln, lbl.String()))
		}
		locCls.DefineMethodV("to_s", locToS, ArgsNone())
		locCls.DefineMethodV("inspect", locToS, ArgsNone())
		tv.class().DefineClassMethodV("each_caller_location", func(mrb *MrbState, _ Value) Value {
			blk := mrb.GetArgsBlock()
			frames := collectCallerFrames(mrb, 1, 0, false)
			for _, f := range frames {
				if _, err := mrb.Yield(blk, mrb.newBacktraceLocation(f)); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return nilValue
		}, ArgsNone())
	}
	// ErrorHighlight, which MRI loads at boot: its spot answers nil, as
	// MRI's does for code it cannot parse back (no RubyVM::AbstractSyntaxTree
	// here). Rails' Thread::Backtrace::Location#spot calls it for the error
	// page.
	eh := mrb.DefineModule("ErrorHighlight")
	mrb.DefineClassMethodV(eh, "spot", func(mrb *MrbState, _ Value) Value {
		if a := mrb.GetArgs(); len(a) == 0 || a[0].Type() != MrbTTException {
			return mrb.Raise(mrb.typeError, "Exception is expected")
		}
		return nilValue
	}, ArgsAny())
	mrb.DefineModuleFunctionV(k, "__method_recursive?", kernelMethodRecursiveP, ArgsArg(1, 1))
	mr := mrb.Intern("__method_recursive?")
	for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
		m, _ := c.mt.get(mr)
		m.flags |= methodFlagNeedsFrame
		mrb.DefineMethodRaw(c, mr, m)
	}
	mrb.DefineMethodV(k, "__oruby_rescue_splat", kernelOrubyRescueSplat, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "__defined_const?", kernelDefinedConst, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "__defined_const_path?", kernelDefinedConstPath, ArgsReq(2))
	mrb.DefineModuleFunctionV(k, "__defined_yield?", kernelDefinedYield, ArgsNone())
	mrb.DefineModuleFunctionV(k, "__defined_super?", kernelDefinedSuper, ArgsNone())
	mrb.DefineModuleFunctionV(k, "__defined_method?", func(mrb *MrbState, self Value) Value {
		m, _ := mrb.FindMethod(mrb.ClassOf(self), mrb.symArg(mrb.GetArgsFirst()))
		if m.Defined() {
			return mrb.definedStr(definedMethod)
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "__defined_method_on?", kernelDefinedMethodOn, ArgsReq(2))
	mrb.DefineModuleFunctionV(k, "__defined_ivar?", func(mrb *MrbState, self Value) Value {
		return mrb.definedIvarOf(self, mrb.symArg(mrb.GetArgsFirst()))
	}, ArgsReq(1))
	if m, _ := k.mt.get(mrb.sym.definedIvar); m.Func != nil {
		m.special = methodDefinedIvar
		mrb.DefineMethodRaw(k, mrb.sym.definedIvar, m)
	}
	mrb.DefineModuleFunctionV(k, "__defined_gvar?", func(mrb *MrbState, _ Value) Value {
		if !mrb.GVGet(mrb.symArg(mrb.GetArgsFirst())).IsNil() {
			return mrb.definedStr(definedGvar)
		}
		return nilValue
	}, ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "__defined_cvar?", func(mrb *MrbState, _ Value) Value {
		if ci := mrb.rubyCaller(); ci != nil {
			if _, err := mrb.cvGet(ci, mrb.symArg(mrb.GetArgsFirst())); err == nil {
				return mrb.definedStr(definedCvar)
			}
		}
		return nilValue
	}, ArgsReq(1))
	calleeFn := func(mrb *MrbState, _ Value) Value {
		for i := mrb.c.ci - 1; i >= 0; i-- {
			ci := mrb.c.cis[i]
			if ci.proc != nil && ci.proc.irep != nil && ci.mid != 0 {
				return SymbolValue(ci.mid)
			}
		}
		return nilValue
	}
	mrb.DefineModuleFunctionV(k, "__callee__", func(mrb *MrbState, self Value) Value {
		if len(mrb.calleeNames) > 0 {
			if ci := mrb.rubyCaller(); ci != nil {
				for p := ci.proc; p != nil; p = p.upper {
					if name, ok := mrb.calleeNames[p]; ok {
						return SymbolValue(name)
					}
				}
			}
		}
		return calleeFn(mrb, self)
	}, ArgsNone())
	mrb.DefineModuleFunctionV(k, "__method__", calleeFn, ArgsNone())
	for _, fnName := range []string{"__callee__", "__method__"} {
		sym := mrb.Intern(fnName)
		for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
			m, _ := c.mt.get(sym)
			m.flags |= methodFlagNeedsFrame
			mrb.DefineMethodRaw(c, sym, m)
		}
	}
	mrb.bindingClass = mrb.DefineClass("Binding", mrb.objectClass)
	mrb.bindingClass.instTT = MrbTTCData
	mrb.DefineMethodV(mrb.bindingClass, "receiver", func(mrb *MrbState, self Value) Value {
		if bd, ok := mrb.Data(self).(*bindingData); ok {
			return bd.self
		}
		return nilValue
	}, ArgsNone())
	// local variables of the binding (Port of: proc.c bind_local_variable_*)
	bindingOf := func(mrb *MrbState, self Value) (*bindingData, error) {
		bd, ok := mrb.Data(self).(*bindingData)
		if !ok {
			return nil, mrb.errorf(mrb.typeError, "wrong argument type (expected Binding)")
		}
		return bd, nil
	}
	localName := func(mrb *MrbState, v Value) (MrbSym, error) {
		if v.IsSym() {
			return v.Sym(), nil
		}
		s, err := mrb.convertType(v, MrbTTString, "String", "to_str")
		if err != nil {
			return 0, mrb.errorf(mrb.typeError, "%s is not a symbol nor a string", mrb.inspectString(v))
		}
		return mrb.Intern(s.String()), nil
	}
	mrb.DefineMethodV(mrb.bindingClass, "local_variables", func(mrb *MrbState, self Value) Value {
		bd, err := bindingOf(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		var out []Value
		for _, n := range bd.localNames() {
			out = append(out, SymbolValue(mrb.Intern(n)))
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(mrb.bindingClass, "local_variable_get", func(mrb *MrbState, self Value) Value {
		bd, err := bindingOf(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		sym, err := localName(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if env, i, ok := bd.slot(mrb.Name(sym)); ok {
			return env.get(i)
		}
		exc := mrb.newExc(mrb.nameError, "local variable '"+mrb.Name(sym)+"' is not defined for "+mrb.inspectString(self))
		_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(sym))
		_ = mrb.IVSet(exc, mrb.Intern("@receiver"), self)
		return mrb.RaiseError(mrb.rubyError(exc.basic()))
	}, ArgsReq(1))
	mrb.DefineMethodV(mrb.bindingClass, "local_variable_set", func(mrb *MrbState, self Value) Value {
		bd, err := bindingOf(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		sym, err := localName(mrb, args[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		if env, i, ok := bd.slot(mrb.Name(sym)); ok {
			env.set(mrb, i, args[1])
			return args[1]
		}
		if !localVariableName(mrb.Name(sym)) {
			exc := mrb.newExc(mrb.nameError, "wrong local variable name '"+mrb.Name(sym)+"' for "+mrb.inspectString(self))
			_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(sym))
			_ = mrb.IVSet(exc, mrb.Intern("@receiver"), self)
			return mrb.RaiseError(mrb.rubyError(exc.basic()))
		}
		mrb.addLocals(bd, []MrbSym{sym})
		bd.env.set(mrb, 1, args[1])
		return args[1]
	}, ArgsReq(2))
	// a copy shares the frame's variables and gets its new ones for itself
	mrb.DefineMethodV(mrb.bindingClass, "initialize_copy", func(mrb *MrbState, self Value) Value {
		bd, err := bindingOf(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		c := *bd
		mrb.DataSetInterface(self, &c)
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(mrb.bindingClass, "local_variable_defined?", func(mrb *MrbState, self Value) Value {
		bd, err := bindingOf(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		sym, err := localName(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		_, _, ok := bd.slot(mrb.Name(sym))
		return BoolValue(ok)
	}, ArgsReq(1))
	mrb.DefineMethodV(mrb.bindingClass, "eval", func(mrb *MrbState, self Value) Value {
		bd, ok := mrb.Data(self).(*bindingData)
		if !ok {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Binding)")
		}
		args := mrb.GetArgs().Slice()
		if len(args) < 1 || len(args) > 3 {
			return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..3)", len(args))
		}
		srcV, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		filename := "(eval)"
		line := 1
		if len(args) >= 2 && !args[1].IsNil() {
			fv, err := mrb.convertType(args[1], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			filename = fv.String()
		}
		if len(args) >= 3 && !args[2].IsNil() {
			iv, err := mrb.convertType(args[2], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			line = int(iv.Int())
		}
		v, err := mrb.evalInBinding(bd, srcV.String(), filename, line)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsArg(1, 2))
	// TOPLEVEL_BINDING: main, with no locals (the program's entry is compiled
	// and shares none)
	top := mrb.allocObject(mrb.bindingClass)
	mrb.DataSetInterface(top, &bindingData{self: mrb.topSelf, tc: mrb.objectClass})
	mrb.objectClass.Const("TOPLEVEL_BINDING", top)
	mrb.DefineModuleFunctionV(k, "binding", func(mrb *MrbState, self Value) Value {
		obj := mrb.allocObject(mrb.bindingClass)
		mrb.DataSetInterface(obj, mrb.captureBinding(self))
		return obj
	}, ArgsNone())
	mrb.DefineClassMethodV(k, "__oruby_ary_of", kernelOrubyAryOf, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_bta?", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		ci := mrb.rubyCaller()
		if len(args) < 1 || ci == nil {
			return falseValue
		}
		p := ci.proc
		if p == nil || p.strict() || args[0].Type() == MrbTTArray {
			return falseValue
		}
		for i := 1; i < len(args); i++ {
			if !args[i].IsNil() {
				return falseValue
			}
		}
		return trueValue
	}, ArgsAny())
	mrb.DefineClassMethodV(k, "__oruby_masgn_ary", kernelOrubyMasgnAry, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_to_ary", kernelOrubyToAry, ArgsReq(2))
	mrb.DefineClassMethodV(k, "__oruby_masgn", kernelOrubyMasgn, ArgsReq(2))
	ks := mrb.singletonClassOf(&k.RBasic)
	mrb.DefineMethodRaw(ks, mrb.Intern("__oruby_relit"), Method{Func: kernelOrubyRelit, Aspec: ArgsReq(1), special: methodOrubyRelit})
	mrb.DefineClassMethodV(k, "__oruby_relit_set", kernelOrubyRelitSet, ArgsReq(2))
	mrb.DefineClassMethodV(k, "__oruby_dsym", func(mrb *MrbState, _ Value) Value {
		return SymbolValue(mrb.InternBytes(mrb.GetArgsFirst().Bytes()))
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_dsyms", func(mrb *MrbState, _ Value) Value {
		a := mrb.GetArgsFirst().ary().slice()
		out := make([]Value, len(a))
		for i, v := range a {
			out[i] = SymbolValue(mrb.InternBytes(v.Bytes()))
		}
		return mrb.aryValue(out)
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_regexp_part", func(mrb *MrbState, _ Value) Value {
		b, err := mrb.objAsString(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNewBytes(b)
	}, ArgsReq(1))
	freezeSym := mrb.Intern("freeze")
	mrb.DefineMethodRaw(ks, mrb.Intern("__oruby_literal_freeze"), Method{Func: func(mrb *MrbState, _ Value) Value {
		str := mrb.GetArgsFirst()
		// the block (`{ |s| s.freeze }`) is the call to a redefined
		// String#freeze; with the builtin the literal is frozen here, no
		// Proc made (MRI's opt_str_freeze)
		if m, _ := mrb.FindMethod(mrb.ClassOf(str), freezeSym); m.rubyCode() {
			var v Value
			var err error
			if blk := mrb.iterBlock(); blk.IsNil() {
				v, err = mrb.FuncallArgv(str, freezeSym, nil, nil)
			} else {
				v, err = mrb.Yield(blk, str)
			}
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if b := str.basic(); b != nil {
			b.frozen = true
		}
		return str
	}, Aspec: ArgsReq(1), special: methodOrubyLiteralFreeze})
	mrb.DefineClassMethodV(k, "__oruby_plain_string?", func(mrb *MrbState, _ Value) Value {
		return BoolValue(mrb.ClassOf(mrb.GetArgsFirst()) == mrb.stringClass)
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_frozen_string_copy", func(mrb *MrbState, _ Value) Value {
		str := mrb.GetArgsFirst()
		if str.Type() != MrbTTString {
			return str
		}
		cp := mrb.StrNewBytes(str.str().bytes())
		cp.basic().frozen = true
		return cp
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_debug_fstring", func(mrb *MrbState, _ Value) Value {
		str := mrb.GetArgsFirst()
		if b := str.basic(); b != nil {
			b.frozen = true
		}
		return str
	}, ArgsReq(2))
	mrb.DefineMethodRaw(ks, mrb.Intern("__oruby_kwsplat"), Method{Func: kernelOrubyKwsplat, Aspec: ArgsReq(1), special: methodOrubyKwsplat})
	mrb.DefineClassMethodV(k, "__oruby_kwsplat_ary", func(mrb *MrbState, _ Value) Value {
		h := mrb.GetArgsFirst()
		if h.Type() == MrbTTHash && h.hash().nlive > 0 {
			return mrb.AryNewFromValues(h)
		}
		return mrb.AryNew()
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_alias__", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		scope, newName, oldName := args[0], args[1], args[2]
		target := scope
		if scope.Type() != MrbTTClass && scope.Type() != MrbTTModule && scope.Type() != MrbTTSClass {
			target = mrb.ClassOf(scope).Value()
		}
		if _, err := mrb.Funcall(target, "alias_method", newName, oldName); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}, ArgsReq(3))
	mrb.DefineClassMethodV(k, "__oruby_undef__", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		scope := args[0]
		target := scope
		if scope.Type() != MrbTTClass && scope.Type() != MrbTTModule && scope.Type() != MrbTTSClass {
			target = mrb.ClassOf(scope).Value()
		}
		for _, n := range args[1:] {
			if _, err := mrb.Funcall(target, "undef_method", n); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return nilValue
	}, ArgsReq(1)|ArgsRest())
	mrb.DefineClassMethodV(k, "__oruby_ff__", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		id := args[0].Int()
		exclusive := args[1].Truthy()
		left, right := args[2], args[3]
		if mrb.ffState == nil {
			mrb.ffState = make(map[int64]bool)
		}
		if mrb.ffState[id] {
			rv, err := mrb.Funcall(right, "call")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if rv.Truthy() {
				mrb.ffState[id] = false
			}
			return trueValue
		}
		lv, err := mrb.Funcall(left, "call")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if lv.Truthy() {
			mrb.ffState[id] = true
			if !exclusive {
				rv, err := mrb.Funcall(right, "call")
				if err != nil {
					return mrb.RaiseError(err)
				}
				if rv.Truthy() {
					mrb.ffState[id] = false
				}
			}
			return trueValue
		}
		return falseValue
	}, ArgsReq(4))
	mrb.DefineClassMethodV(k, "__oruby_end__", func(mrb *MrbState, _ Value) Value {
		id := mrb.GetArgsFirst().Int()
		blk := mrb.GetArgsBlock()
		if mrb.endSeen == nil {
			mrb.endSeen = make(map[int64]bool)
		}
		if mrb.endSeen[id] {
			return nilValue
		}
		mrb.endSeen[id] = true
		if blk.Type() == MrbTTProc {
			escapeValue(blk)
			mrb.atExit = append(mrb.atExit, blk)
		}
		return nilValue
	}, ArgsReq(1)|ArgsBlock())
	mrb.DefineClassMethodV(k, "__oruby_cpath_or__", func(mrb *MrbState, _ Value) Value {
		mod, name := mrb.GetArgs2()
		blk := mrb.GetArgsBlock()
		def, err := mrb.Funcall(mod, "const_defined?", name)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if def.Truthy() {
			v, err := mrb.Funcall(mod, "const_get", name)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if v.Truthy() {
				return v
			}
		}
		val, err := mrb.Yield(blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		res, err := mrb.Funcall(mod, "const_set", name, val)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsReq(2)|ArgsBlock())
	mrb.DefineClassMethodV(k, "__oruby_cpath_and__", func(mrb *MrbState, _ Value) Value {
		mod, name := mrb.GetArgs2()
		blk := mrb.GetArgsBlock()
		v, err := mrb.Funcall(mod, "const_get", name)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !v.Truthy() {
			return v
		}
		val, err := mrb.Yield(blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		res, err := mrb.Funcall(mod, "const_set", name, val)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsReq(2)|ArgsBlock())
	mrb.DefineClassMethodV(k, "__oruby_cpath_op__", func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		mod, name, op := args[0], args[1], args[2]
		blk := mrb.GetArgsBlock()
		cur, err := mrb.Funcall(mod, "const_get", name)
		if err != nil {
			return mrb.RaiseError(err)
		}
		rhs, err := mrb.Yield(blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		opSym, ok := mrb.nameArg(op)
		if !ok {
			return nilValue
		}
		val, err := mrb.FuncallArgv(cur, opSym, []Value{rhs}, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		res, err := mrb.Funcall(mod, "const_set", name, val)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsReq(3)|ArgsBlock())
	mrb.DefineClassMethodV(k, "__oruby_gv_readonly", func(mrb *MrbState, _ Value) Value {
		name := mrb.GetArgsFirst().String()
		exc := mrb.newExc(mrb.nameError, name+" is a read-only variable")
		_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(mrb.Intern(name)))
		return mrb.RaiseValue(exc)
	}, ArgsReq(2))
	mrb.DefineClassMethodV(k, "__oruby_class_base", func(mrb *MrbState, _ Value) Value {
		base := mrb.GetArgsFirst()
		if base.Type() == MrbTTClass || base.Type() == MrbTTModule || base.Type() == MrbTTSClass {
			return base
		}
		shown, err := mrb.Inspect(base)
		if err != nil {
			shown = mrb.ClassName(mrb.ClassOf(base))
		}
		return mrb.Raisef(mrb.typeError, "%s is not a class/module", shown)
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_lambda_arg", func(mrb *MrbState, _ Value) Value {
		x := mrb.GetArgsFirst()
		if x.Type() == MrbTTProc && !x.proc().strict() {
			return mrb.Raise(mrb.argumentError, "the lambda method requires a literal block")
		}
		return x
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_zsuper", func(mrb *MrbState, _ Value) Value {
		if mrb.GetArgsFirst().Truthy() {
			return mrb.Raise(mrb.runtimeError, "implicit argument passing of super from method defined by define_method() is not supported. Specify all arguments explicitly.")
		}
		return mrb.Raise(mrb.noMethodError, "super called outside of method")
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_nomatch", func(mrb *MrbState, _ Value) Value {
		v := mrb.GetArgsFirst()
		shown, err := mrb.Inspect(v)
		if err != nil {
			shown = mrb.ClassName(mrb.ClassOf(v))
		}
		return mrb.Raise(mrb.ClassGet("NoMatchingPatternError"), shown)
	}, ArgsReq(1))
	mrb.DefineClassMethodV(k, "__oruby_nomatch_key", func(mrb *MrbState, _ Value) Value {
		v, keys := mrb.GetArgs2()
		shown, err := mrb.Inspect(v)
		if err != nil {
			shown = mrb.ClassName(mrb.ClassOf(v))
		}
		if !mrb.RespondTo(v, mrb.Intern("deconstruct_keys")) {
			return mrb.Raisef(mrb.ClassGet("NoMatchingPatternError"), "%s: %s does not respond to #deconstruct_keys", shown, shown)
		}
		h, err := mrb.Funcall(v, "deconstruct_keys", keys)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if h.Type() == MrbTTHash && keys.Type() == MrbTTArray {
			for _, key := range keys.ary().slice() {
				if _, ok := h.hash().get(mrb, key); ok {
					continue
				}
				ks, _ := mrb.Inspect(key)
				exc := mrb.newExc(mrb.ClassGet("NoMatchingPatternKeyError"), fmt.Sprintf("%s: key not found: %s", shown, ks))
				_ = mrb.SetIV(exc, "@matchee", h)
				_ = mrb.SetIV(exc, "@key", key)
				return mrb.RaiseValue(exc)
			}
		}
		return mrb.Raise(mrb.ClassGet("NoMatchingPatternError"), shown)
	}, ArgsReq(2))
	mrb.DefineClassMethodV(k, "__oruby_parse_warn", func(mrb *MrbState, _ Value) Value {
		verb := mrb.GVGet(mrb.Intern("$VERBOSE"))
		if verb.IsNil() {
			return nilValue
		}
		fileVal, warns := mrb.GetArgs2()
		file := fileVal.String()
		if warns.Type() == MrbTTArray {
			for _, item := range warns.ary().slice() {
				if item.Type() != MrbTTArray || len(item.ary().slice()) < 3 {
					continue
				}
				row := item.ary().slice()
				if row[1].Truthy() && !verb.Truthy() {
					continue
				}
				msg := fmt.Sprintf("%s:%d: warning: %s", file, row[0].Int(), row[2].String())
				if _, err := mrb.Funcall(mrb.topSelf, "warn", mrb.StrNew(msg)); err != nil {
					return mrb.RaiseError(err)
				}
			}
		}
		return nilValue
	}, ArgsReq(2))
	mrb.DefineClassMethodV(k, "__oruby_fwd", func(mrb *MrbState, _ Value) Value {
		symVal := mrb.GetArgsFirst()
		sym, ok := mrb.nameArg(symVal)
		if !ok {
			return nilValue
		}
		if ci := mrb.rubyCaller(); ci != nil && ci.proc != nil {
			q := ci.proc
			var env *REnv
			onCaller := true
			for q != nil && q.irep != nil {
				for i, lv := range q.irep.Lv {
					if lv == sym {
						if onCaller {
							if ci.base+i+1 < len(mrb.c.stack) {
								return mrb.c.stack[ci.base+i+1]
							}
						} else if env != nil {
							return env.get(i + 1)
						}
					}
				}
				if q.upper == nil || q.env == nil {
					break
				}
				env = q.env
				q = q.upper
				onCaller = false
			}
		}
		what := "block"
		switch mrb.Name(sym) {
		case "*":
			what = "rest"
		case "**":
			what = "keyword rest"
		}
		return mrb.Raisef(mrb.syntaxError, "no anonymous %s parameter", what)
	}, ArgsReq(1))
	dy := mrb.Intern("__defined_yield?")
	for _, c := range []*RClass{k, mrb.singletonClassOf(&k.RBasic)} {
		m, _ := c.mt.get(dy)
		m.flags |= methodFlagNeedsFrame
		mrb.DefineMethodRaw(c, dy, m)
	}
}

func evalLoadedSource(mrb *MrbState, src []byte, filename string, wrap bool) (Value, error) {
	if wrap {
		scope := mrb.DefineModule("")
		return mrb.EvalString(string(src), filename, 1, scope.Value(), scope)
	}
	return mrb.EvalString(string(src), filename, 1, mrb.topSelf, mrb.objectClass)
}

func kernelDefinedSuper(mrb *MrbState, _ Value) Value {
	i := mrb.c.ci
	if !mrb.frameless() {
		i--
	}
	if i < 0 {
		return nilValue
	}
	caller := mrb.c.cis[i]
	return mrb.definedSuper(caller.tc, caller.mid)
}

// kernelDefinedMethodOn answers defined?(receiver.method) after the compiler
// has evaluated the receiver. Visibility and refinements depend on the caller.
func kernelDefinedMethodOn(mrb *MrbState, self Value) Value {
	recv, name := mrb.GetArgs2()
	mid, ok := mrb.nameArg(name)
	if !ok {
		return nilValue
	}
	cls := mrb.ClassOf(recv)
	i := mrb.c.ci
	if !mrb.frameless() {
		i--
	}
	var scope []*RClass
	if i >= 0 {
		scope = mrb.c.cis[i].refinementScope()
	}
	var method Method
	var owner *RClass
	if len(scope) == 0 {
		method, owner = mrb.FindMethod(cls, mid)
	} else {
		method, owner = lookupRefinedMethod(scope, cls, mid, nil)
	}
	if !method.Defined() {
		hookName := mrb.sym.respondToMissing
		hook, hookOwner := mrb.FindMethod(cls, hookName)
		if hook.Defined() {
			answer, err := mrb.callFoundMethod(recv, hookName, hook, hookOwner, []Value{SymbolValue(mid), falseValue}, nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if answer.Truthy() {
				return mrb.definedStr(definedMethod)
			}
		}
		return nilValue
	}
	if method.Vis == VisPrivate {
		return nilValue
	}
	if method.Vis == VisProtected {
		owner = realOwner(owner)
		if owner.refinedTarget != nil {
			owner = owner.refinedTarget
		}
		if !mrb.IsKindOf(self, owner) {
			return nilValue
		}
	}
	return mrb.definedStr(definedMethod)
}

func kernelDefinedConst(mrb *MrbState, self Value) Value {
	sym, ok := mrb.nameArg(mrb.GetArgsFirst())
	if !ok {
		return nilValue
	}
	if sym == 0 {
		return nilValue
	}
	ci := mrb.rubyCaller()
	if ci != nil && ci.proc != nil && mrb.vmConstDefined(ci, sym) {
		return mrb.definedStr(definedConst)
	}
	return nilValue
}

// kernelDefinedConstPath is __defined_const_path?(start, names) for
// defined?(A::B::C) (mruby kernel.c mrb_f_defined_const_path): start is nil
// for a path whose first name is looked up lexically from the caller, or the
// module it is rooted at (Object for ::A::B). Each name but the last loads
// a pending autoload; the last counts as defined while its autoload is
// pending. A missing name or a non-module outer value answers nil.
func kernelDefinedConstPath(mrb *MrbState, self Value) Value {
	start, path := mrb.GetArgs2()
	if path.Type() != MrbTTArray || len(path.ary().slice()) == 0 {
		return nilValue
	}
	names := append([]Value(nil), path.ary().slice()...)
	for _, n := range names {
		if !n.IsSym() {
			return nilValue
		}
	}
	outer, i := start, 0
	if start.IsNil() {
		ci := mrb.rubyCaller()
		if ci == nil || ci.proc == nil {
			return nilValue
		}
		if len(names) == 1 {
			if mrb.vmConstDefined(ci, names[0].Sym()) {
				return mrb.definedStr(definedConst)
			}
			return nilValue
		}
		v, err := mrb.vmConstGet(ci, names[0].Sym())
		if err != nil || v.IsUndef() {
			mrb.exc = nil
			return nilValue
		}
		outer, i = v, 1
	}
	for ; i < len(names); i++ {
		c := outer.Class()
		if c == nil {
			return nilValue
		}
		k := names[i].Sym()
		if i == len(names)-1 {
			if mrb.constHolder(c, k, true) == nil {
				return nilValue
			}
			break
		}
		v, err := mrb.constGetOptErr(c, k)
		if err != nil || v.IsUndef() {
			mrb.exc = nil
			return nilValue
		}
		outer = v
	}
	return mrb.definedStr(definedConst)
}

func kernelDefinedYield(mrb *MrbState, self Value) Value {
	if kernelBlockGiven(mrb, self).Bool() {
		return mrb.definedStr(definedYield)
	}
	return nilValue
}

func kernelOrubyAryOf(mrb *MrbState, self Value) Value {
	return mrb.aryOf(mrb.GetArgsFirst())
}

// aryOf is obj as a, b = obj takes it apart: its #to_ary, or [obj].
func (mrb *MrbState) aryOf(obj Value) Value {
	if obj.Type() == MrbTTArray {
		return obj
	}
	if res, ok, err := mrb.CheckFuncall(obj, mrb.Intern("to_ary")); ok || err != nil {
		if err != nil {
			return mrb.RaiseError(err)
		}
		if res.IsNil() {
			return mrb.AryNewFromValues(obj)
		}
		if res.Type() != MrbTTArray {
			return mrb.Raisef(mrb.typeError, "can't convert %s into Array (%s#to_ary gives %s)",
				mrb.ClassName(mrb.ClassOf(obj)), mrb.ClassName(mrb.ClassOf(obj)), mrb.ClassName(mrb.ClassOf(res)))
		}
		return res
	}
	return mrb.AryNewFromValues(obj)
}

func kernelOrubyMasgnAry(mrb *MrbState, self Value) Value {
	obj := mrb.GetArgsFirst()
	if obj.Type() == MrbTTArray {
		return obj
	}
	return kernelOrubyAryOf(mrb, self)
}

// kernelMasgnTable is the running thread's or fiber's Hash of multiple
// assignments in progress (Context.masgn).
func kernelMasgnTable(mrb *MrbState) Value {
	c := mrb.c
	if c.masgn[0] == 0 {
		c.masgn[0] = mrb.HashNew().Value()
	}
	return c.masgn[0]
}

func kernelOrubyToAry(mrb *MrbState, self Value) Value {
	site, obj := mrb.GetArgs2()
	mrb.HashSet(kernelMasgnTable(mrb), site, obj)
	if obj.Type() == MrbTTArray {
		return obj
	}
	if res, ok, err := mrb.CheckFuncall(obj, mrb.Intern("to_ary")); ok || err != nil {
		if err != nil {
			return mrb.RaiseError(err)
		}
		if res.IsNil() {
			return mrb.AryNewFromValues(obj)
		}
		if res.Type() != MrbTTArray {
			cn := mrb.ClassName(mrb.ClassOf(obj))
			return mrb.Raisef(mrb.typeError, "can't convert %s into Array (%s#to_ary gives %s)",
				cn, cn, mrb.ClassName(mrb.ClassOf(res)))
		}
		return res
	}
	return mrb.AryNewFromValues(obj)
}

func kernelOrubyMasgn(mrb *MrbState, self Value) Value {
	site, _ := mrb.GetArgs2()
	return mrb.HashDeleteKey(kernelMasgnTable(mrb), site)
}

func kernelRelitTable(mrb *MrbState) Value {
	sym := mrb.Intern("@__oruby_relit")
	k := mrb.kernelModule.Value()
	h := mrb.IVGet(k, sym)
	if h.Type() != MrbTTHash {
		h = mrb.HashNew().Value()
		_ = mrb.IVSet(k, sym, h)
	}
	return h
}

func kernelOrubyRelit(mrb *MrbState, self Value) Value {
	id := mrb.GetArgsFirst()
	if id.Type() == MrbTTInteger && id&1 == 1 {
		idx := int(id.Int())
		if idx >= 0 && idx < 65536 {
			if idx < len(mrb.relitVals) && mrb.relitVals[idx] != 0 {
				return mrb.relitVals[idx]
			}
			return nilValue
		}
	}
	return mrb.relitHashed(id)
}

func (mrb *MrbState) relitHashed(id Value) Value {
	if mrb.relitTab == 0 {
		return nilValue
	}
	if v, ok := mrb.relitTab.hash().get(mrb, id); ok && !v.IsUndef() {
		return v
	}
	return nilValue
}

func kernelOrubyRelitSet(mrb *MrbState, self Value) Value {
	id, val := mrb.GetArgs2()
	if id.Type() == MrbTTInteger && id&1 == 1 {
		idx := int(id.Int())
		if idx >= 0 && idx < 65536 {
			if idx >= len(mrb.relitVals) {
				grown := make([]Value, idx+16)
				copy(grown, mrb.relitVals)
				mrb.relitVals = grown
			}
			mrb.relitVals[idx] = val
			return val
		}
	}
	if mrb.relitTab == 0 {
		mrb.relitTab = kernelRelitTable(mrb) // (its ivar keeps it)
	}
	mrb.HashSet(mrb.relitTab, id, val)
	return val
}

func kernelOrubyRescueSplat(mrb *MrbState, self Value) Value {
	exc := mrb.GetArgsFirst()
	if exc.Type() == MrbTTBreak {
		return falseValue
	}
	var cands []Value
	switch {
	case self.Type() == MrbTTArray:
		cands = slices.Clone(self.ary().slice())
	case self.IsNil():
	case mrb.RespondTo(self, mrb.Intern("to_a")):
		a, err := mrb.Funcall(self, "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if a.Type() == MrbTTArray {
			cands = slices.Clone(a.ary().slice())
		} else {
			cands = []Value{self}
		}
	default:
		cands = []Value{self}
	}
	for _, cand := range cands {
		t := cand.Type()
		if t != MrbTTClass && t != MrbTTModule && t != MrbTTSClass {
			return mrb.Raise(mrb.typeError, "class or module required for rescue clause")
		}
		r, err := mrb.Funcall(cand, "===", exc)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if r.Truthy() {
			return trueValue
		}
	}
	return falseValue
}

func kernelMethodRecursiveP(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	mid, ok := mrb.nameArg(args[0])
	if !ok {
		return nilValue
	}
	var arg2 Value
	hasArg2 := len(args) > 1 && !args[1].IsNil()
	if hasArg2 {
		arg2 = args[1]
	}
	for i := mrb.c.ci - 2; i >= 0; i-- {
		ci := mrb.c.cis[i]
		if ci.mid == mid && self.Identical(mrb.c.stack[ci.base]) {
			if !hasArg2 {
				return trueValue
			}
			if ci.base+1 < len(mrb.c.stack) && arg2.Identical(mrb.c.stack[ci.base+1]) {
				return trueValue
			}
		}
	}
	return falseValue
}

// textStd: STDOUT and STDERR are Windows text streams ("\n" is written as
// "\r\n"), which their #write knows (gem/io).
const textStd = runtime.GOOS == "windows"

// writeOut writes b to $stdout (its #write unless it is STDOUT).
func (mrb *MrbState) writeOut(b []byte) error {
	if out := mrb.GVGet(mrb.sym.stdout); !out.IsNil() && out != mrb.constGetOpt(mrb.objectClass, mrb.sym.stdoutConst) {
		_, err := mrb.Funcall(out, "write", mrb.StrNewBytes(b))
		return err
	}
	if textStd && mrb.Stdout == os.Stdout {
		if out := mrb.constGetOpt(mrb.objectClass, mrb.sym.stdoutConst); !out.IsNil() {
			_, err := mrb.Funcall(out, "write", mrb.StrNewBytes(b))
			return err
		}
	}
	if mrb.Stdout != nil {
		_, _ = mrb.Stdout.Write(b)
	}
	return nil
}

func kernelPuts(mrb *MrbState, self Value) Value {
	var buf bytes.Buffer
	args := mrb.GetArgs()
	if len(args) == 0 {
		buf.WriteByte('\n')
	}
	var put func(v Value) error
	put = func(v Value) error {
		if v.Type() == MrbTTArray {
			if len(v.ary().slice()) == 0 {
				buf.WriteByte('\n')
			}
			for _, e := range v.ary().live() {
				if err := put(e); err != nil {
					return err
				}
			}
			return nil
		}
		s, err := mrb.objAsString(v)
		if err != nil {
			return err
		}
		buf.Write(s)
		if len(s) == 0 || s[len(s)-1] != '\n' {
			buf.WriteByte('\n')
		}
		return nil
	}
	for _, a := range args {
		if err := put(a); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if err := mrb.writeOut(buf.Bytes()); err != nil {
		return mrb.RaiseError(err)
	}
	return nilValue
}

// kernelWarn is Kernel#warn(*msgs, uplevel: nil, category: nil). Port of:
// error.c (rb_warn_m)
func kernelWarn(mrb *MrbState, self Value) Value {
	args := mrb.positionalArgs()
	category := nilValue
	prefix := ""
	if kw := mrb.KeywordArgsValue(); kwPassed(kw) {
		up := mrb.HashFetch(kw, SymbolValue(mrb.Intern("uplevel")), nilValue)
		category = mrb.HashFetch(kw, SymbolValue(mrb.Intern("category")), nilValue)
		if !up.IsNil() {
			n, err := mrb.implicitInt(up)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if n < 0 {
				return mrb.Raisef(mrb.argumentError, "negative level (%d)", n)
			}
			prefix = "warning: "
			if fs := collectCallerFramesBounded(mrb, int(n), 1, true); len(fs) > 0 {
				prefix = fs[0].file + ":" + strconv.Itoa(int(fs[0].line)) + ": warning: "
			}
		}
	}
	if len(args) == 0 || mrb.GVGet(mrb.Intern("$VERBOSE")).IsNil() {
		return nilValue
	}
	if !category.IsNil() {
		on, err := mrb.Funcall(mrb.warningModule.Value(), "[]", category)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !on.Truthy() {
			return nilValue
		}
	}
	msg := []byte(prefix)
	for _, a := range args {
		lines := []Value{a}
		if a.Type() == MrbTTArray {
			v, err := mrb.Funcall(a, "flatten")
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(v)
			lines = v.ary().slice()
		}
		for _, l := range lines {
			s, err := mrb.objAsString(l)
			if err != nil {
				return mrb.RaiseError(err)
			}
			msg = append(msg, s...)
			if len(s) == 0 || s[len(s)-1] != '\n' {
				msg = append(msg, '\n')
			}
		}
	}
	if len(msg) == len(prefix) {
		return nilValue
	}
	// a Warning.warn the program defines gets the message
	if mrb.warningWarnHook() {
		// with the category too, unless it takes the message alone
		w := mrb.warningModule.Value()
		arity := IntValue(1)
		if m, err := mrb.Funcall(w, "method", SymbolValue(mrb.Intern("warn"))); err == nil {
			if n, err := mrb.Funcall(m, "arity"); err == nil {
				arity = n
			}
		}
		kw := nilValue
		if arity.Int() != 1 {
			kw = mrb.HashNew()
			mrb.HashSet(kw, SymbolValue(mrb.Intern("category")), category)
		}
		if _, err := mrb.FuncallArgvKw(w, mrb.Intern("warn"), []Value{mrb.StrNew(string(msg))}, kw, nil); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}
	mrb.writeErr(msg)
	return nilValue
}

func kernelPrint(mrb *MrbState, self Value) Value {
	for _, a := range mrb.GetArgs() {
		s, err := mrb.objAsString(a)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.writeOut(s); err != nil {
			return mrb.RaiseError(err)
		}
	}
	return nilValue
}

func kernelP(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	for _, a := range args {
		s, err := mrb.Inspect(a)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.writeOut([]byte(s + "\n")); err != nil {
			return mrb.RaiseError(err)
		}
	}
	switch len(args) {
	case 0:
		return nilValue
	case 1:
		return args[0]
	}
	return mrb.AryNewFrom(args)
}

func kernelRaise(mrb *MrbState, self Value) Value {
	args := mrb.positionalArgs()
	var cause Value = nilValue
	causeGiven := false
	if kw := mrb.KeywordArgsValue(); kw.Type() == MrbTTHash {
		causeSym := SymbolValue(mrb.Intern("cause"))
		if c, ok := kw.hash().get(mrb, causeSym); ok {
			cause, causeGiven = c, true
		}
		if kw.hash().size() > 1 || !causeGiven {
			// other keywords are a Hash argument, as before cause: existed
			rest := mrb.HashNew()
			kw.hash().each(func(k, v Value) bool {
				if k != causeSym {
					rest.hash().set(mrb, k, v)
				}
				return true
			})
			args = append(append([]Value(nil), args...), rest)
		}
	}
	var ex Value
	switch {
	case len(args) == 0:
		if causeGiven {
			return mrb.Raise(mrb.argumentError, "only cause is given with no arguments")
		}
		if cur := mrb.GVGet(mrb.sym.errinfo); cur.Type() == MrbTTException {
			return mrb.RaiseValue(cur)
		}
		return mrb.Raise(mrb.runtimeError, "unhandled exception")
	case len(args) == 1 && args[0].Type() == MrbTTString:
		ex = mrb.newExc(mrb.runtimeError, args[0].String())
	default:
		// raise Class[, msg[, bt]] / raise exc[, msg[, bt]]: exc = arg.exception(msg)
		excArgs := args[1:]
		if len(args) >= 3 {
			excArgs = args[1:2]
		}
		var err error
		ex, err = mrb.FuncallArgv(args[0], mrb.sym.exception, excArgs, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if ex.Type() != MrbTTException {
			return mrb.Raise(mrb.typeError, "exception class/object expected")
		}
		if len(args) >= 3 && !args[2].IsNil() {
			if _, err := mrb.Funcall(ex, "set_backtrace", args[2]); err != nil {
				return mrb.RaiseError(err)
			}
		}
	}
	// the cause: cause:, else $! unless ex was raised before: its first
	// raise sets the cause, nil included, so re-raising an exception in the
	// rescue of another does not make them each other's cause (MRI's
	// exc_setup_cause / setup_exception; Rails' ExceptionWrapper follows
	// the causes without end otherwise)
	causeKey := mrb.Intern("cause")
	if causeGiven {
		for c := cause; c.Type() == MrbTTException; c = mrb.IVGet(c, causeKey) {
			if c == ex {
				return mrb.Raise(mrb.argumentError, "circular causes")
			}
		}
		mrb.ivSetBasic(ex.basic(), causeKey, cause)
	} else if b := ex.basic(); !ivHas(mrb.basicIV(b), causeKey) {
		cur := mrb.GVGet(mrb.sym.errinfo)
		if cur.Type() != MrbTTException || cur == ex {
			cur = nilValue
		}
		for c := cur; c.Type() == MrbTTException; c = mrb.IVGet(c, causeKey) {
			if c == ex {
				cur = nilValue
				break
			}
		}
		mrb.ivSetBasic(b, causeKey, cur)
	}
	return mrb.RaiseValue(ex)
}

func callerBlock(mrb *MrbState) Value {
	c := mrb.c
	if c.ci < 1 {
		return nilValue
	}
	caller := c.cis[c.ci-1]
	// a block's frame asks about its home method's block
	if caller.proc != nil && caller.proc.env != nil && !caller.proc.isScope() {
		e := caller.proc.env
		for p := caller.proc; p != nil && !p.isScope(); p = p.upper {
			e = p.env
		}
		if e != nil {
			found := false
			for i := c.ci - 1; i >= 0; i-- {
				if c.cis[i].env == e {
					caller, found = c.cis[i], true
					break
				}
			}
			// the method has returned (a lambda it made, called later): its
			// block stays in the env (mrb_f_block_given_p's env_bidx)
			if !found && !e.onStack() && e.bidx > 0 {
				return e.get(e.bidx)
			}
		}
	}
	if caller.proc == nil || caller.proc.irep == nil {
		return nilValue
	}
	return c.stack[caller.base+ciBidx(caller)]
}

func kernelBlockGiven(mrb *MrbState, self Value) Value {
	return BoolValue(!callerBlock(mrb).IsNil())
}

func kernelLoop(mrb *MrbState, self Value) Value {
	blk := mrb.iterBlock()
	if blk.IsNil() {
		return mrb.Raise(mrb.argumentError, "loop without block")
	}
	if br, ok := mrb.newBlockRunner(blk); ok && br.symMid == 0 {
		if err := br.run(func() error {
			for {
				if _, err := br.call1(nilValue); err != nil {
					if re, ok := err.(*RubyError); ok && re.exc.tt == MrbTTException &&
						mrb.includes(mrb.basicClass(re.exc), mrb.stopIteration) {
						return nil
					}
					return err
				}
			}
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}
	for {
		if _, err := mrb.Yield(blk); err != nil {
			if re, ok := err.(*RubyError); ok && re.exc.tt == MrbTTException &&
				mrb.includes(mrb.basicClass(re.exc), mrb.stopIteration) {
				return nilValue
			}
			return mrb.RaiseError(err)
		}
	}
}

// kernelLambda is Kernel#lambda (proc_lambda): a block that is not a lambda
// yet comes back as a lambda copy of it, so return and arity behave as in a
// -> literal.
func kernelLambda(mrb *MrbState, self Value) Value {
	blk := kernelProc(mrb, self)
	if blk.Type() != MrbTTProc || blk.proc().strict() {
		return blk
	}
	escapeValue(blk) // the copy shares its env
	src := blk.proc()
	p := mrb.procCopy(src)
	p.flags = src.flags&^(procLazy|procOrphan|procInPE) | procStrict
	return p.Value()
}

// procCopy is a new proc with src's code and env; the caller sets its flags
// (and has escaped src).
func (mrb *MrbState) procCopy(src *RProc) *RProc {
	p := mrb.procAlloc(src.irep)
	p.fn, p.upper, p.env, p.tc, p.aot, p.r2kw = src.fn, src.upper, src.env, src.tc, src.aot, src.r2kw
	p.refinements, p.symMid, p.refined = src.refinements, src.symMid, src.refined
	return p
}

// kernelProc is Kernel#proc: the block itself.
func kernelProc(mrb *MrbState, self Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.Type() != MrbTTProc {
		blk = callerBlock(mrb)
		escapeValue(blk)
	}
	if blk.Type() != MrbTTProc {
		return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
	}
	return blk
}

// kernelLoad is Kernel#load: an absolute (or ./, ../) path as given, any
// other name searched in $LOAD_PATH first and then the working directory, as
// MRI's rb_find_file. A candidate in a bundle (/@orb/...) runs from the
// bundle, one on disk through the eval compiler.
func kernelLoad(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	v, err := mrb.pathValue(args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	req := v.String()
	wrap := len(args) > 1 && !args[1].IsNil() && !args[1].IsFalse()
	candidates := []string{req}
	if !filepath.IsAbs(req) && !IsOrbVirtualPath(req) && !strings.HasPrefix(req, "./") && !strings.HasPrefix(req, "../") {
		candidates = candidates[:0]
		if lp := mrb.GetGV("$LOAD_PATH"); lp.Type() == MrbTTArray {
			for _, p := range lp.ary().slice() {
				if p.Type() == MrbTTString {
					candidates = append(candidates, path.Join(p.String(), req))
				}
			}
		}
		candidates = append(candidates, req)
	}
	for _, p := range candidates {
		if IsOrbVirtualPath(p) {
			done, err := mrb.loadOrbFile(p, wrap)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if done {
				return trueValue
			}
			continue
		}
		if mrb.EvalCompiler() == nil {
			continue
		}
		if st, serr := os.Stat(p); serr == nil && !st.IsDir() {
			abs, _ := filepath.Abs(p)
			src, rerr := os.ReadFile(abs)
			if rerr != nil {
				return mrb.RaiseError(rerr)
			}
			if _, eerr := evalLoadedSource(mrb, src, abs, wrap); eerr != nil {
				return mrb.RaiseError(eerr)
			}
			return trueValue
		}
	}
	return mrb.Raisef(mrb.loadError, "cannot load such file -- %s", req)
}

// loadOrbFile loads a bundle path for Kernel#load: compiled, bytecode or
// source. It reports false when the bundle has no such file.
func (mrb *MrbState) loadOrbFile(req string, wrap bool) (bool, error) {
	orb, rel, ok := mrb.orbAt(req)
	if !ok {
		return false, nil
	}
	entry, ok := orb.Lookup(rel)
	if !ok {
		return false, nil
	}
	var err error
	switch {
	case !wrap && orb.aot[entry.Path] != nil:
		// load runs the file every time without recording a feature.
		scope := mrb.AotScopePush(mrb.objectClass.Value(), true)
		_, err = orb.aot[entry.Path](mrb)
		mrb.AotScopePop(scope)
	case entry.Kind == orbKindMrb && !wrap:
		_, err = mrb.loadOrbIrep(orb.EntryData(entry))
	case entry.Kind == orbKindRuby:
		_, err = evalLoadedSource(mrb, orb.EntryData(entry), req, wrap)
	default:
		return false, mrb.errorf(mrb.loadError, "cannot load such file -- %s", req)
	}
	return true, err
}

func kernelPrintf(mrb *MrbState, _ Value) Value {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return nilValue
	}
	output := mrb.GetGV("$stdout")
	explicitOutput := args[0].Type() != MrbTTString
	if explicitOutput {
		output, args = args[0], args[1:]
		if len(args) == 0 {
			return nilValue
		}
	}
	format, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	v, err := mrb.formatValues(format, args[1:])
	if err != nil {
		return mrb.RaiseError(err)
	}
	if output.IsNil() && !explicitOutput {
		if err := mrb.writeOut(v.Bytes()); err != nil {
			return mrb.RaiseError(err)
		}
	} else if _, err := mrb.Funcall(output, "write", v); err != nil {
		return mrb.RaiseError(err)
	}
	return nilValue
}

func kernelFormat(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raise(mrb.argumentError, "too few arguments")
	}
	fmtStr, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	v, err := mrb.formatValues(fmtStr, args[1:])
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func kernelEval(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs().Slice()
	if len(args) < 1 || len(args) > 4 {
		return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..4)", len(args))
	}
	srcV, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	var bd *bindingData
	if len(args) >= 2 && !args[1].IsNil() {
		var ok bool
		bd, ok = mrb.Data(args[1]).(*bindingData)
		if !ok {
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Binding)", mrb.ClassName(mrb.ClassOf(args[1])))
		}
	}
	filename := "(eval)"
	line := 1
	if len(args) >= 3 && !args[2].IsNil() {
		fv, err := mrb.convertType(args[2], MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		filename = fv.String()
	}
	if len(args) >= 4 && !args[3].IsNil() {
		iv, err := mrb.convertType(args[3], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		line = int(iv.Int())
	}
	if bd != nil {
		v, err := mrb.evalInBinding(bd, srcV.String(), filename, line)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	v, err := mrb.evalFromRubyCaller(srcV.String(), filename, line, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func callerFile(mrb *MrbState) string { return callerFileFrom(mrb, mrb.c.ci-1) }

// callerFileFrom is the source file of the nearest Ruby frame at or below
// frame index start.
func callerFileFrom(mrb *MrbState, start int) string {
	var file string
	mrb.walkSourceFrames(start, func(f rubySourceFrame) bool {
		if f.file != "(eval)" && f.file != "-" {
			file = f.file
		}
		return false
	})
	return file
}

func kernelDir(mrb *MrbState, _ Value) Value {
	file := callerFile(mrb)
	if file == "" {
		return nilValue
	}
	return mrb.StrNew(filepath.Dir(mrb.orbSourcePath(file)))
}

func sliceCallerFrames(mrb *MrbState, frames []rubySourceFrame, defaultStart int) ([]rubySourceFrame, error) {
	args := mrb.GetArgs()
	if len(args) >= 1 && args[0].Type() == MrbTTRange && (len(args) == 1 || args[1].IsNil()) {
		beg, length, ok, err := mrb.rangeSpan(args[0], int64(len(frames)))
		if err != nil {
			return nil, err
		}
		if !ok || beg > int64(len(frames)) {
			return nil, nil
		}
		end := beg + length
		if end > int64(len(frames)) {
			end = int64(len(frames))
		}
		res := frames[beg:end]
		if res == nil {
			return []rubySourceFrame{}, nil
		}
		return res, nil
	}
	start := defaultStart
	hasLen := false
	length := 0
	if len(args) >= 1 {
		iv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return nil, err
		}
		if !iv.IsInt() {
			return nil, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		start = int(iv.Int())
		if start < 0 {
			return nil, mrb.errorf(mrb.argumentError, "negative level (%d)", start)
		}
	}
	if len(args) >= 2 && !args[1].IsNil() {
		iv, err := mrb.convertType(args[1], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return nil, err
		}
		if !iv.IsInt() {
			return nil, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		length = int(iv.Int())
		if length < 0 {
			return nil, mrb.errorf(mrb.argumentError, "negative size (%d)", length)
		}
		hasLen = true
	}
	if start > len(frames) {
		return nil, nil
	}
	frames = frames[start:]
	if hasLen && length < len(frames) {
		frames = frames[:length]
	}
	if frames == nil {
		return []rubySourceFrame{}, nil
	}
	return frames, nil
}

func collectCallerFrames(mrb *MrbState, start, length int, hasLen bool) []rubySourceFrame {
	frames := collectAllCallerFrames(mrb)
	if start > len(frames) {
		return nil
	}
	frames = frames[start:]
	if hasLen && length < len(frames) {
		frames = frames[:length]
	}
	if frames == nil {
		return []rubySourceFrame{}
	}
	return frames
}

func collectAllCallerFrames(mrb *MrbState) []rubySourceFrame {
	c := mrb.c
	var frames []rubySourceFrame
	items := mrb.sourceItems()
	for _, it := range items {
		if int(it.ci) > c.ci-1 {
			continue
		}
		f := it.src
		if it.vm {
			var ok bool
			if f, ok = mrb.vmSourceFrame(int(it.ci)); !ok {
				continue
			}
		}
		if f.file == "" {
			f.file = "-"
		}
		frames = append(frames, f)
	}
	frames = hideInternalFrames(frames)
	// a thread or fiber starts at its block, not in <main>
	if c == mrb.rootC && !compiledRoot(items) && c.ci >= 0 && (c.cis[0].proc == nil || c.cis[0].proc.irep == nil) {
		wd, _ := os.Getwd()
		frames = append(frames, rubySourceFrame{file: filepath.Join(wd, "app.rb"), line: 1, label: "<main>"})
	}
	return frames
}

func parseCallerArgs(mrb *MrbState, defaultStart int) (start, length int, hasLen, isRange bool, err error) {
	args := mrb.GetArgs()
	if len(args) >= 1 && args[0].Type() == MrbTTRange && (len(args) == 1 || args[1].IsNil()) {
		return 0, 0, false, true, nil
	}
	start = defaultStart
	if len(args) >= 1 {
		iv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, 0, false, false, err
		}
		if !iv.IsInt() {
			return 0, 0, false, false, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		start = int(iv.Int())
		if start < 0 {
			return 0, 0, false, false, mrb.errorf(mrb.argumentError, "negative level (%d)", start)
		}
	}
	if len(args) >= 2 && !args[1].IsNil() {
		iv, err := mrb.convertType(args[1], MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, 0, false, false, err
		}
		if !iv.IsInt() {
			return 0, 0, false, false, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
		}
		length = int(iv.Int())
		if length < 0 {
			return 0, 0, false, false, mrb.errorf(mrb.argumentError, "negative size (%d)", length)
		}
		hasLen = true
	}
	return start, length, hasLen, false, nil
}

func collectCallerFramesBounded(mrb *MrbState, start, length int, hasLen bool) []rubySourceFrame {
	if mrb.noCompiledFrames() {
		c := mrb.c
		limit := -1
		if hasLen {
			limit = start + length
			if limit == 0 {
				return []rubySourceFrame{}
			}
		}
		capHint := 8
		if hasLen && length < capHint {
			capHint = length
		}
		var frames []rubySourceFrame
		idx := 0
		for i := c.ci - 1; i >= 0; i-- {
			f, ok := mrb.vmSourceFrame(i)
			if !ok {
				continue
			}
			if internalFrame(f) { // see hideInternalFrames
				j, next := i-1, rubySourceFrame{}
				for ; j >= 0; j-- {
					if next, ok = mrb.vmSourceFrame(j); ok {
						break
					}
				}
				if j >= 0 && internalFrame(next) {
					continue
				} else if j >= 0 {
					f.file, f.line = next.file, next.line
				}
			}
			if idx >= start {
				if frames == nil {
					frames = make([]rubySourceFrame, 0, capHint)
				}
				if f.file == "" {
					f.file = "-"
				}
				frames = append(frames, f)
			}
			idx++
			if limit >= 0 && idx >= limit {
				if frames == nil {
					return []rubySourceFrame{}
				}
				return frames
			}
		}
		if c == mrb.rootC && c.ci >= 0 && (c.cis[0].proc == nil || c.cis[0].proc.irep == nil) {
			if idx >= start && (limit < 0 || idx < limit) {
				wd, _ := os.Getwd()
				frames = append(frames, rubySourceFrame{file: filepath.Join(wd, "app.rb"), line: 1, label: "<main>"})
			}
			idx++
		}
		if start > idx {
			return nil
		}
		if frames == nil {
			return []rubySourceFrame{}
		}
		return frames
	}
	frames := collectAllCallerFrames(mrb)
	if start > len(frames) {
		return nil
	}
	frames = frames[start:]
	if hasLen && length < len(frames) {
		frames = frames[:length]
	}
	if frames == nil {
		return []rubySourceFrame{}
	}
	return frames
}

func kernelCallerLocations(mrb *MrbState, _ Value) Value {
	start, length, hasLen, isRange, err := parseCallerArgs(mrb, 1)
	if err != nil {
		return mrb.RaiseError(err)
	}
	var frames []rubySourceFrame
	if isRange {
		frames, err = sliceCallerFrames(mrb, collectAllCallerFrames(mrb), 1)
		if err != nil {
			return mrb.RaiseError(err)
		}
	} else {
		frames = collectCallerFramesBounded(mrb, start, length, hasLen)
	}
	if frames == nil {
		return nilValue
	}
	out := make([]Value, len(frames))
	for i, f := range frames {
		out[i] = mrb.newBacktraceLocation(f)
	}
	return mrb.aryValue(out)
}

// newBacktraceLocation makes a Thread::Backtrace::Location of f.
func (mrb *MrbState) newBacktraceLocation(f rubySourceFrame) Value {
	cls := mrb.btLocClass
	if cls == nil {
		tv := mrb.constGetOpt(mrb.objectClass, mrb.Intern("Thread"))
		btv := mrb.constGetOpt(tv.class(), mrb.Intern("Backtrace"))
		cls = mrb.constGetOpt(btv.class(), mrb.Intern("Location")).class()
		mrb.btLocClass = cls
		mrb.symPath = mrb.Intern("@path")
		mrb.symLineno = mrb.Intern("@lineno")
		mrb.symLabel = mrb.Intern("@label")
	}
	obj := mrb.allocObject(cls)
	_ = mrb.IVSet(obj, mrb.symPath, mrb.StrNew(f.file))
	_ = mrb.IVSet(obj, mrb.symLineno, IntValue(int64(f.line)))
	if f.label != "" {
		_ = mrb.IVSet(obj, mrb.symLabel, mrb.StrNew(f.label))
	} else {
		_ = mrb.IVSet(obj, mrb.symLabel, nilValue)
	}
	return obj
}

func kernelCaller(mrb *MrbState, _ Value) Value {
	start, length, hasLen, isRange, err := parseCallerArgs(mrb, 1)
	if err != nil {
		return mrb.RaiseError(err)
	}
	var frames []rubySourceFrame
	if isRange {
		frames, err = sliceCallerFrames(mrb, collectAllCallerFrames(mrb), 1)
		if err != nil {
			return mrb.RaiseError(err)
		}
	} else {
		frames = collectCallerFramesBounded(mrb, start, length, hasLen)
	}
	if frames == nil {
		return nilValue
	}
	out := make([]Value, len(frames))
	for i, f := range frames {
		out[i] = mrb.StrNew(callerLine(f))
	}
	return mrb.aryValue(out)
}

// The answers of defined?, one frozen String each per state, as MRI's.
const (
	definedMethod = iota
	definedIvar
	definedGvar
	definedCvar
	definedConst
	definedYield
	numDefinedKinds
)

var definedKindNames = [numDefinedKinds]string{"method", "instance-variable", "global-variable", "class variable", "constant", "yield"}

// definedStr is the state's frozen String for defined? kind k.
func (mrb *MrbState) definedStr(k int) Value {
	if v := mrb.definedStrs[k]; v != nilValue {
		return v
	}
	v := mrb.fstring(definedKindNames[k])
	mrb.definedStrs[k] = v
	return v
}

// definedIvarOf is defined?(@name) on self.
func (mrb *MrbState) definedIvarOf(self Value, name MrbSym) Value {
	if mrb.IVDefined(self, name) {
		return mrb.definedStr(definedIvar)
	}
	return nilValue
}

func ivHas(t ivTable, k MrbSym) bool {
	_, ok := t.get(k)
	return ok
}

// parseExceptionKw extracts and validates the optional `exception:` keyword
// argument (must be strictly true or false, as Ruby's rb_get_kwargs check).
func (mrb *MrbState) parseExceptionKw(args *ValueSlice) (bool, bool) {
	a := *args
	if !mrb.GetArgsKw().IsNil() && len(a) > 0 && a[len(a)-1].Type() == MrbTTHash {
		h := a[len(a)-1].hash()
		for _, e := range mrb.hashEntries(h) {
			if !e.k.IsUndef() && e.k != SymbolValue(mrb.Intern("exception")) {
				mrb.Raisef(mrb.argumentError, "unknown keyword: %s", mrb.inspectString(e.k))
				return false, false
			}
		}
		if ev, ok := h.get(mrb, SymbolValue(mrb.Intern("exception"))); ok {
			if ev != trueValue && ev != falseValue {
				mrb.Raisef(mrb.argumentError, "expected true or false as exception: %s", mrb.inspectString(ev))
				return false, false
			}
			*args = a[:len(a)-1]
			return ev == trueValue, true
		}
		*args = a[:len(a)-1]
	}
	return true, true
}

// asciiCompat is rb_must_asciicompat: an error for a UTF-16 or UTF-32 String.
func (mrb *MrbState) asciiCompat(s Value) error {
	if f := s.str().flags; strWide(f) {
		return mrb.errorf(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"), "ASCII incompatible encoding: %s", strEncName(f))
	}
	return nil
}

func trimASCIISpace(s string) string {
	start, end := 0, len(s)
	for start < end {
		c := s[start]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
			break
		}
		start++
	}
	for end > start {
		c := s[end-1]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\v' && c != '\f' {
			break
		}
		end--
	}
	return s[start:end]
}

func isDigitForBase(c byte, base int) bool {
	var d int
	switch {
	case c >= '0' && c <= '9':
		d = int(c - '0')
	case c >= 'a' && c <= 'z':
		d = int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		d = int(c-'A') + 10
	default:
		return false
	}
	return d < base
}

func (mrb *MrbState) parseRubyIntErr(raw string) error {
	return mrb.errorf(mrb.argumentError, "invalid value for Integer(): %s", mrb.inspectString(mrb.StrNew(raw)))
}

// errNotNumber is parseRubyInt's and parseRubyFloat's error with exception:
// false, where no one reads it (a Ruby exception costs more than the parse).
var errNotNumber = errors.New("not a number")

func parseRubyInt(mrb *MrbState, raw string, base int, exc bool) (Value, error) {
	bad := func() error {
		if !exc {
			return errNotNumber
		}
		return mrb.parseRubyIntErr(raw)
	}
	radix := base
	switch {
	case base == -1:
		radix = 0
	case base < 0:
		radix = -base
	}
	badRadix := func() bool {
		if radix == 1 || radix > 36 || radix < 0 {
			mrb.Raisef(mrb.argumentError, "invalid radix %d", radix)
			return true
		}
		return false
	}
	if raw == "" || strings.IndexByte(raw, 0) >= 0 {
		if badRadix() {
			return nilValue, nil
		}
		return nilValue, bad()
	}
	s := trimASCIISpace(raw)
	if len(s) == 0 {
		return nilValue, bad()
	}
	neg := false
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		neg = true
		s = s[1:]
	}
	if len(s) == 0 {
		return nilValue, bad()
	}
	if len(s) >= 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			if base <= 0 || base == 16 {
				radix = 16
				s = s[2:]
			}
		case 'b', 'B':
			if base <= 0 || base == 2 {
				radix = 2
				s = s[2:]
			}
		case 'o', 'O':
			if base <= 0 || base == 8 {
				radix = 8
				s = s[2:]
			}
		case 'd', 'D':
			if base <= 0 || base == 10 {
				radix = 10
				s = s[2:]
			}
		default:
			if base <= 0 { // a negative base only when there is no prefix
				radix = 8
			}
		}
	}
	if radix == 0 {
		radix = 10
	}
	if badRadix() {
		return nilValue, nil
	}
	if len(s) == 0 || !isDigitForBase(s[0], radix) || !isDigitForBase(s[len(s)-1], radix) {
		return nilValue, bad()
	}
	hasUnderscore := false
	prevUnder := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			if prevUnder {
				return nilValue, bad()
			}
			hasUnderscore = true
			prevUnder = true
			continue
		}
		if !isDigitForBase(c, radix) {
			return nilValue, bad()
		}
		prevUnder = false
	}
	clean := s
	if hasUnderscore || neg {
		var buf [64]byte
		out := buf[:0]
		if cap(out) < len(s)+1 {
			out = make([]byte, 0, len(s)+1)
		}
		if neg {
			out = append(out, '-')
		}
		for i := 0; i < len(s); i++ {
			if s[i] != '_' {
				out = append(out, s[i])
			}
		}
		clean = string(out)
	}
	n, err := strconv.ParseInt(clean, radix, 64)
	if err == nil {
		return mrb.IntValue(n), nil
	}
	if errors.Is(err, strconv.ErrRange) {
		if z, ok := parseBigIntString(clean, radix); ok {
			return mrb.bigValue(z), nil
		}
	}
	return nilValue, bad()
}

func scanDigitsWithUnderscore(s string, i int, hex bool) (end int, digits int, hasUnder bool, ok bool) {
	isDig := func(c byte) bool {
		if c >= '0' && c <= '9' {
			return true
		}
		return hex && ((c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F'))
	}
	if i >= len(s) || !isDig(s[i]) {
		return i, 0, false, true
	}
	prevUnder := false
	for i < len(s) {
		c := s[i]
		if c == '_' {
			if prevUnder {
				return i, digits, true, false
			}
			hasUnder = true
			prevUnder = true
			i++
			continue
		}
		if !isDig(c) {
			break
		}
		digits++
		prevUnder = false
		i++
	}
	if prevUnder {
		return i, digits, hasUnder, false
	}
	return i, digits, hasUnder, true
}

func parseRubyFloat(mrb *MrbState, raw string, exc bool) (float64, error) {
	if strings.IndexByte(raw, 0) >= 0 {
		if !exc {
			return 0, errNotNumber
		}
		return 0, mrb.errorf(mrb.argumentError, "string for Float contains null byte")
	}
	bad := func() (float64, error) {
		if !exc {
			return 0, errNotNumber
		}
		return 0, mrb.errorf(mrb.argumentError, "invalid value for Float(): %s", mrb.inspectString(mrb.StrNew(raw)))
	}
	s := trimASCIISpace(raw)
	if len(s) == 0 {
		return bad()
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	if i >= len(s) {
		return bad()
	}
	isHex := i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X')
	if isHex {
		i += 2
	}
	var intDigits, fracDigits, expDigits int
	var u1, u2, u3, ok bool
	i, intDigits, u1, ok = scanDigitsWithUnderscore(s, i, isHex)
	if !ok {
		return bad()
	}
	if i < len(s) && s[i] == '.' {
		i++
		i, fracDigits, u2, ok = scanDigitsWithUnderscore(s, i, isHex)
		if !ok {
			return bad()
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return bad()
	}
	hasExp := false
	if i < len(s) && ((isHex && (s[i] == 'p' || s[i] == 'P')) || (!isHex && (s[i] == 'e' || s[i] == 'E'))) {
		hasExp = true
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		i, expDigits, u3, ok = scanDigitsWithUnderscore(s, i, false)
		if !ok || expDigits == 0 {
			return bad()
		}
	}
	if i != len(s) {
		return bad()
	}
	clean := s
	if u1 || u2 || u3 || (isHex && !hasExp) {
		var buf [64]byte
		out := buf[:0]
		if cap(out) < len(s)+2 {
			out = make([]byte, 0, len(s)+2)
		}
		for j := 0; j < len(s); j++ {
			if s[j] != '_' {
				out = append(out, s[j])
			}
		}
		if isHex && !hasExp {
			out = append(out, 'p', '0')
		}
		clean = string(out)
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return bad()
	}
	return f, nil
}

func kernelOrubyKwsplat(mrb *MrbState, _ Value) Value { return mrb.kwsplat(mrb.GetArgsFirst()) }

// kwsplat is the Hash of **obj.
func (mrb *MrbState) kwsplat(obj Value) Value {
	if obj.Type() == MrbTTHash {
		return obj
	}
	if obj.IsNil() {
		return mrb.HashNew()
	}
	h, ok, err := mrb.CheckFuncall(obj, mrb.Intern("to_hash"))
	if err == nil && !ok {
		return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Hash", mrb.ClassName(mrb.ClassOf(obj)))
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	if h.Type() != MrbTTHash {
		return mrb.Raisef(mrb.typeError, "can't convert %s into Hash", mrb.ClassName(mrb.ClassOf(obj)))
	}
	return h
}
