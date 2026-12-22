// Bootstrap of the core class tree.
// Port of: src/init.c, src/class.c (mrb_init_class), src/error.c (mrb_init_exception)

package pure

import "runtime"

func (mrb *MrbState) initCore() {
	// BasicObject, Object, Module, Class, wired by hand as mrb_init_class
	bob := mrb.allocClass(MrbTTClass, nil, nil)
	obj := mrb.allocClass(MrbTTClass, nil, bob)
	mod := mrb.allocClass(MrbTTClass, nil, obj)
	cls := mrb.allocClass(MrbTTClass, nil, mod)
	for _, k := range []*RClass{bob, obj, mod, cls} {
		k.setClass(cls)
	}
	mrb.basicObjectClass, mrb.objectClass, mrb.moduleClass, mrb.classClass = bob, obj, mod, cls
	bob.name, obj.name, mod.name, cls.name = "BasicObject", "Object", "Module", "Class"
	for _, k := range []*RClass{bob, obj, mod, cls} {
		mrb.singletonClassOf(&k.RBasic)
		mrb.ConstSet(obj, mrb.Intern(k.name), k.Value())
	}

	mrb.kernelModule = mrb.DefineModule("Kernel")
	mrb.IncludeModule(obj, mrb.kernelModule)
	mrb.comparableModule = mrb.DefineModule("Comparable")
	mrb.enumerableModule = mrb.DefineModule("Enumerable")

	top := &RObject{}
	top.tt = MrbTTObject
	top.setClass(obj)
	mrb.topSelf = mrb.registerObj(&top.RBasic)

	mrb.nilClass = mrb.DefineClass("NilClass", nil)
	mrb.trueClass = mrb.DefineClass("TrueClass", nil)
	mrb.falseClass = mrb.DefineClass("FalseClass", nil)
	mrb.numericClass = mrb.DefineClass("Numeric", nil)
	mrb.IncludeModule(mrb.numericClass, mrb.comparableModule)
	mrb.integerClass = mrb.DefineClass("Integer", mrb.numericClass)
	mrb.floatClass = mrb.DefineClass("Float", mrb.numericClass)
	mrb.symbolClass = mrb.DefineClass("Symbol", nil)
	mrb.stringClass = mrb.DefineClass("String", nil)
	mrb.IncludeModule(mrb.stringClass, mrb.comparableModule)
	mrb.arrayClass = mrb.DefineClass("Array", nil)
	mrb.IncludeModule(mrb.arrayClass, mrb.enumerableModule)
	mrb.hashClass = mrb.DefineClass("Hash", nil)
	mrb.IncludeModule(mrb.hashClass, mrb.enumerableModule)
	mrb.rangeClass = mrb.DefineClass("Range", nil)
	mrb.IncludeModule(mrb.rangeClass, mrb.enumerableModule)
	mrb.procClass = mrb.DefineClass("Proc", nil)

	// exceptions (error.c mrb_init_exception)
	mrb.exceptionClass = mrb.DefineClass("Exception", nil)
	mrb.scriptError = mrb.DefineClass("ScriptError", mrb.exceptionClass)
	mrb.loadError = mrb.DefineClass("LoadError", mrb.scriptError)
	mrb.notImpError = mrb.DefineClass("NotImplementedError", mrb.scriptError)
	mrb.DefineClass("SyntaxError", mrb.scriptError)
	mrb.DefineClass("NoMemoryError", mrb.exceptionClass)
	mrb.DefineClass("SystemExit", mrb.exceptionClass)
	// signals are not delivered on pure yet: the classes are there to rescue
	signalException := mrb.DefineClass("SignalException", mrb.exceptionClass)
	mrb.DefineClass("Interrupt", signalException)
	mrb.standardError = mrb.DefineClass("StandardError", mrb.exceptionClass)
	mrb.runtimeError = mrb.DefineClass("RuntimeError", mrb.standardError)
	mrb.argumentError = mrb.DefineClass("ArgumentError", mrb.standardError)
	mrb.typeError = mrb.DefineClass("TypeError", mrb.standardError)
	mrb.nameError = mrb.DefineClass("NameError", mrb.standardError)
	mrb.noMethodError = mrb.DefineClass("NoMethodError", mrb.nameError)
	mrb.localJumpError = mrb.DefineClass("LocalJumpError", mrb.standardError)
	mrb.rangeError = mrb.DefineClass("RangeError", mrb.standardError)
	mrb.floatDomainError = mrb.DefineClass("FloatDomainError", mrb.rangeError)
	mrb.indexError = mrb.DefineClass("IndexError", mrb.standardError)
	mrb.keyError = mrb.DefineClass("KeyError", mrb.indexError)
	mrb.stopIteration = mrb.DefineClass("StopIteration", mrb.indexError)
	mrb.frozenError = mrb.DefineClass("FrozenError", mrb.runtimeError)
	mrb.zeroDivError = mrb.DefineClass("ZeroDivisionError", mrb.standardError)
	mrb.DefineClass("FiberError", mrb.standardError)
	mrb.DefineClass("NoMatchingPatternError", mrb.standardError)
	mrb.DefineClass("SystemStackError", mrb.exceptionClass)
	mrb.initErrno()

	mrb.initConcurrency()
	mrb.initSharedCache()

	mrb.initKernel()
	mrb.initRandom()
	mrb.initTimeout()
	mrb.initObject()
	mrb.initStruct()
	mrb.initDataClass()
	mrb.initRubyConstants()
	mrb.initModuleAndClass()
	mrb.initException()
	mrb.initExit()
	mrb.initMrblib()
	mrb.initNilTrueFalse()
	mrb.initSymbol()
	mrb.initNumeric()
	mrb.initRational()
	mrb.initString()
	mrb.initStringSwapcase()
	mrb.initStringSucc(mrb.stringClass)
	mrb.initStringExtra(mrb.stringClass)
	mrb.initWarning()
	mrb.initPack()
	mrb.initArray()
	mrb.initArrayExt()
	mrb.initIntegerExt()
	mrb.initNumericComplex()
	mrb.initHash()
	mrb.initRange()
	mrb.initSet()
	mrb.initEnumerator()
	mrb.initProc()
	mrb.initMethodObject()
	mrb.initProcess()
	mrb.initMath()
	mrb.initGC()
	mrb.initObjectSpace()
	mrb.initPrism()
	mrb.loadMrbgems()
	mrb.initEnumFast()
	mrb.initFramelessBlock()
	mrb.bopRedefined = false
}

type weakEntry struct{ k, v Value }

type weakMap struct {
	m map[int64]weakEntry
}

func (w *weakMap) gcMark(mark func(Value)) {
	for _, e := range w.m {
		mark(e.k)
		mark(e.v)
	}
}

func (mrb *MrbState) initObjectSpace() {
	osMod := mrb.DefineModule("ObjectSpace")
	// define_finalizer(obj, callable = block): the callable runs with obj's
	// id at exit (pure runs no finalizer when the GC frees obj)
	osMod.DefineClassMethodV("define_finalizer", func(mrb *MrbState, _ Value) Value {
		args, blk := mrb.GetArgs(), mrb.GetArgsBlock()
		if len(args) == 0 {
			return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1..2)")
		}
		obj, fn := args[0], blk
		if len(args) > 1 {
			fn = args[1]
		}
		if !mrb.RespondTo(fn, mrb.Intern("call")) {
			return mrb.Raisef(mrb.argumentError, "wrong type argument %s (should be callable)", mrb.typeNameForError(fn))
		}
		if err := mrb.CheckFrozen(obj); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.finalizers = append(mrb.finalizers, fn)
		mrb.finalizerIDs = append(mrb.finalizerIDs, mrb.ObjID(obj))
		return mrb.aryValue([]Value{IntValue(0), fn})
	}, ArgsArg(1, 1)|ArgsBlock())
	osMod.DefineClassMethodV("undefine_finalizer", func(mrb *MrbState, _ Value) Value {
		obj := mrb.GetArgsFirst()
		id := mrb.ObjID(obj)
		fs, ids := mrb.finalizers[:0], mrb.finalizerIDs[:0]
		for i, f := range mrb.finalizers {
			if mrb.finalizerIDs[i] != id {
				fs, ids = append(fs, f), append(ids, mrb.finalizerIDs[i])
			}
		}
		mrb.finalizers, mrb.finalizerIDs = fs, ids
		return obj
	}, ArgsReq(1))

	getWM := func(self Value) *weakMap {
		w, _ := mrb.DataGetInterface(self).(*weakMap)
		if w == nil {
			w = &weakMap{m: map[int64]weakEntry{}}
			mrb.DataSetInterface(self, w)
		}
		return w
	}
	defineWeakMap := func(name string) {
		cls := mrb.DefineClassUnder(osMod, name, mrb.objectClass)
		MrbSetInstanceTT(cls, MrbTTCData)
		cls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
			mrb.DataSetInterface(self, &weakMap{m: map[int64]weakEntry{}})
			return self
		}, ArgsNone())
		cls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
			k := mrb.GetArgsFirst()
			if e, ok := getWM(self).m[objID(mrb, k).Int()]; ok {
				return e.v
			}
			return nilValue
		}, ArgsReq(1))
		cls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
			k, v := mrb.GetArgs2()
			getWM(self).m[objID(mrb, k).Int()] = weakEntry{k: k, v: v}
			return v
		}, ArgsReq(2))
		keyP := func(mrb *MrbState, self Value) Value {
			k := mrb.GetArgsFirst()
			_, ok := getWM(self).m[objID(mrb, k).Int()]
			return BoolValue(ok)
		}
		cls.DefineMethodV("key?", keyP, ArgsReq(1))
		cls.DefineMethodV("include?", keyP, ArgsReq(1))
		cls.DefineMethodV("member?", keyP, ArgsReq(1))
		cls.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
			k := mrb.GetArgsFirst()
			id := objID(mrb, k).Int()
			w := getWM(self)
			if e, ok := w.m[id]; ok {
				delete(w.m, id)
				return e.v
			}
			return nilValue
		}, ArgsReq(1))
		cls.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
			clear(getWM(self).m)
			return self
		}, ArgsNone())
		if name == "WeakKeyMap" {
			// the key stored for k, or nil
			cls.DefineMethodV("getkey", func(mrb *MrbState, self Value) Value {
				if e, ok := getWM(self).m[objID(mrb, mrb.GetArgsFirst()).Int()]; ok {
					return e.k
				}
				return nilValue
			}, ArgsReq(1))
		}
		cls.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
			return IntValue(int64(len(getWM(self).m)))
		}, ArgsNone())
		mrb.AliasMethod(cls, mrb.Intern("length"), mrb.Intern("size"))
		cls.DefineMethodV("keys", func(mrb *MrbState, self Value) Value {
			w := getWM(self)
			out := make([]Value, 0, len(w.m))
			for _, e := range w.m {
				out = append(out, e.k)
			}
			return mrb.aryValue(out)
		}, ArgsNone())
		cls.DefineMethodV("values", func(mrb *MrbState, self Value) Value {
			w := getWM(self)
			out := make([]Value, 0, len(w.m))
			for _, e := range w.m {
				out = append(out, e.v)
			}
			return mrb.aryValue(out)
		}, ArgsNone())
		// each/each_pair, each_key, each_value: over a snapshot, so that the
		// block may change the map
		eachWM := func(key, val bool) func(mrb *MrbState, self Value) Value {
			return func(mrb *MrbState, self Value) Value {
				blk := mrb.GetArgsBlock()
				m := getWM(self).m
				entries := make([]weakEntry, 0, len(m))
				for _, e := range m {
					entries = append(entries, e)
				}
				for _, e := range entries {
					var err error
					switch {
					case key && val:
						_, err = mrb.Yield(blk, e.k, e.v)
					case key:
						_, err = mrb.Yield(blk, e.k)
					default:
						_, err = mrb.Yield(blk, e.v)
					}
					if err != nil {
						return mrb.RaiseError(err)
					}
				}
				return self
			}
		}
		cls.DefineMethodV("each", eachWM(true, true), ArgsNone())
		if name == "WeakMap" {
			cls.DefineMethodV("each_pair", eachWM(true, true), ArgsNone())
			cls.DefineMethodV("each_key", eachWM(true, false), ArgsNone())
			cls.DefineMethodV("each_value", eachWM(false, true), ArgsNone())
		}
	}
	defineWeakMap("WeakMap")
	defineWeakMap("WeakKeyMap")
}

func (mrb *MrbState) initGC() {
	gc := mrb.DefineModule("GC")
	mrb.defineAllocStat(gc)
	gc.DefineClassMethodV("start", func(mrb *MrbState, _ Value) Value {
		mrb.FullGC()
		runtime.GC()
		return nilValue
	}, ArgsAny())
	gc.DefineClassMethodV("enable", func(mrb *MrbState, _ Value) Value { return BoolValue(mrb.GCEnable()) }, ArgsNone())
	gc.DefineClassMethodV("disable", func(mrb *MrbState, _ Value) Value { return BoolValue(mrb.GCDisable()) }, ArgsNone())
	gc.DefineClassMethodV("begin_nursery", func(mrb *MrbState, _ Value) Value {
		mrb.BeginNursery()
		return nilValue
	}, ArgsNone())
	gc.DefineClassMethodV("compact", func(mrb *MrbState, _ Value) Value { return nilValue }, ArgsNone())
	gc.DefineClassMethodV("count", func(mrb *MrbState, _ Value) Value {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return IntValue(int64(ms.NumGC))
	}, ArgsNone())
	gc.DefineClassMethodV("stat", func(mrb *MrbState, _ Value) Value {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		h := mrb.HashNew()
		mrb.HashSet(h, SymbolValue(mrb.Intern("count")), IntValue(int64(ms.NumGC)))
		mrb.HashSet(h, SymbolValue(mrb.Intern("heap_live_slots")), IntValue(int64(ms.HeapObjects)))
		// as MRI: milliseconds in GC (here the interpreter's own collections;
		// Go's collector runs concurrently), and the collections by kind
		mrb.HashSet(h, SymbolValue(mrb.Intern("time")), IntValue(mrb.gcNanos/1e6))
		mrb.HashSet(h, SymbolValue(mrb.Intern("major_gc_count")), IntValue(int64(mrb.gcMajor)))
		mrb.HashSet(h, SymbolValue(mrb.Intern("minor_gc_count")), IntValue(int64(mrb.gcMinor)))
		// Go heap allocations so far (objects and bytes), all goroutines
		mrb.HashSet(h, SymbolValue(mrb.Intern("go_mallocs")), IntValue(int64(ms.Mallocs)))
		mrb.HashSet(h, SymbolValue(mrb.Intern("go_alloc_bytes")), IntValue(int64(ms.TotalAlloc)))
		if k := mrb.GetArgsFirst(); k.Type() == MrbTTSymbol {
			return mrb.HashGet(h, k)
		}
		return h
	}, ArgsOpt(1))
}

// initRubyConstants defines RUBY_VERSION and the other RUBY_ constants as
// standalone oruby does (mruby.go): frozen, the same objects as Ruby::X.
func (mrb *MrbState) initRubyConstants() {
	platform := runtime.GOARCH + "-" + runtime.GOOS
	rubyMod := mrb.DefineModule("Ruby")
	for _, c := range []struct {
		name string
		v    any
	}{
		{"VERSION", "4.1.0"}, {"PLATFORM", platform}, {"ENGINE", "oruby"}, {"ENGINE_VERSION", "0.1.0"},
		{"DESCRIPTION", "oruby 0.1.0 (4.1.0) [" + platform + "]"}, {"PATCHLEVEL", 0},
		{"RELEASE_DATE", "2026-11-01"}, {"REVISION", "oruby"},
		{"COPYRIGHT", "oruby - Copyright (C) Dušan D. Majkić; mruby - Copyright (C) mruby developers"},
	} {
		v := mrb.Value(c.v)
		if v.Type() == MrbTTString {
			v.basic().frozen = true
		}
		mrb.DefineGlobalConst("RUBY_"+c.name, v)
		rubyMod.Const(c.name, v)
	}
}
