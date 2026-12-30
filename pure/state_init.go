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

	mrb.topSelf = mrb.newObject(obj, 0)

	mrb.nilClass = mrb.DefineClass("NilClass", nil)
	mrb.trueClass = mrb.DefineClass("TrueClass", nil)
	mrb.falseClass = mrb.DefineClass("FalseClass", nil)
	mrb.numericClass = mrb.DefineClass("Numeric", nil)
	mrb.IncludeModule(mrb.numericClass, mrb.comparableModule)
	mrb.integerClass = mrb.DefineClass("Integer", mrb.numericClass)
	mrb.floatClass = mrb.DefineClass("Float", mrb.numericClass)
	mrb.intClassID = classIDOf(mrb.integerClass)
	mrb.floatClassID = classIDOf(mrb.floatClass)
	mrb.symbolClass = mrb.DefineClass("Symbol", nil)
	mrb.stringClass = mrb.DefineClass("String", nil)
	mrb.strClassID = classIDOf(mrb.stringClass)
	mrb.IncludeModule(mrb.stringClass, mrb.comparableModule)
	mrb.arrayClass = mrb.DefineClass("Array", nil)
	mrb.aryClassID = classIDOf(mrb.arrayClass)
	mrb.IncludeModule(mrb.arrayClass, mrb.enumerableModule)
	mrb.hashClass = mrb.DefineClass("Hash", nil)
	mrb.hashClassID = classIDOf(mrb.hashClass)
	mrb.IncludeModule(mrb.hashClass, mrb.enumerableModule)
	mrb.rangeClass = mrb.DefineClass("Range", nil)
	mrb.IncludeModule(mrb.rangeClass, mrb.enumerableModule)
	mrb.procClass = mrb.DefineClass("Proc", nil)

	// exceptions (error.c mrb_init_exception)
	mrb.exceptionClass = mrb.DefineClass("Exception", nil)
	mrb.scriptError = mrb.DefineClass("ScriptError", mrb.exceptionClass)
	mrb.loadError = mrb.DefineClass("LoadError", mrb.scriptError)
	mrb.notImpError = mrb.DefineClass("NotImplementedError", mrb.scriptError)
	mrb.DefineClass("AbstractMethodError", mrb.scriptError)
	mrb.syntaxError = mrb.DefineClass("SyntaxError", mrb.scriptError)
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
	nmpe := mrb.DefineClass("NoMatchingPatternError", mrb.standardError)
	nmpke := mrb.DefineClass("NoMatchingPatternKeyError", nmpe)
	mrb.DefineMethodV(nmpke, "initialize", func(mrb *MrbState, self Value) Value {
		args := mrb.positionalArgs()
		kw := mrb.GetArgsKw()
		if len(args) > 0 && !args[0].IsNil() && self.Type() == MrbTTException {
			self.exc().mesg = args[0]
		}
		if kw.Type() == MrbTTHash {
			if v, ok := kw.hash().get(mrb, SymbolValue(mrb.Intern("matchee"))); ok {
				_ = mrb.SetIV(self, "@matchee", v)
			}
			if v, ok := kw.hash().get(mrb, SymbolValue(mrb.Intern("key"))); ok {
				_ = mrb.SetIV(self, "@key", v)
			}
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(nmpke, "matchee", func(mrb *MrbState, self Value) Value {
		if !mrb.IVDefined(self, mrb.Intern("@matchee")) {
			return mrb.Raise(mrb.argumentError, "no matchee is available")
		}
		return mrb.GetIV(self, "@matchee")
	}, ArgsNone())
	mrb.DefineMethodV(nmpke, "key", func(mrb *MrbState, self Value) Value {
		if !mrb.IVDefined(self, mrb.Intern("@key")) {
			return mrb.Raise(mrb.argumentError, "no key is available")
		}
		return mrb.GetIV(self, "@key")
	}, ArgsNone())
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
	mrb.initStringEncoded(mrb.stringClass)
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
	mrb.initCoreMore()
	mrb.initGC()
	mrb.initObjectSpace()
	mrb.initPrism()
	mrb.loadMrbgems()
	mrb.initCoreMoreFast()
	mrb.initEnumFast()
	mrb.initFramelessBlock()
	mrb.initFastMethodFlags()
	mrb.bopRedefined, mrb.bopInt = false, mrb.bopIntBits
	mrb.bopOrRefined = mrb.hasRefinements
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

	mrb.initWeakMap(osMod)
	mrb.initWeakKeyMap(osMod)
}

func (mrb *MrbState) initGC() {
	gc := mrb.DefineModule("GC")
	mrb.defineAllocStat(gc)
	gc.DefineClassMethodV("start", func(mrb *MrbState, _ Value) Value {
		mrb.FullGC()
		mrb.dropFreePools()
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
