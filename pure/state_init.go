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
		k.c = cls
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
	top.tt, top.c = MrbTTObject, obj
	mrb.topSelf = top.Value()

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
	mrb.DefineClass("NoMemoryError", mrb.exceptionClass)
	mrb.DefineClass("SystemExit", mrb.exceptionClass)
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
	sysCallErr := mrb.DefineClass("SystemCallError", mrb.standardError)
	errnoMod := mrb.DefineModule("Errno")
	for _, name := range []string{
		"EPERM", "ENOENT", "ESRCH", "EINTR", "EIO", "ENXIO", "EBADF",
		"EAGAIN", "ENOMEM", "EACCES", "EFAULT", "EBUSY", "EEXIST",
		"EXDEV", "ENODEV", "ENOTDIR", "EISDIR", "EINVAL", "ENFILE",
		"EMFILE", "ENOTTY", "EFBIG", "ENOSPC", "ESPIPE", "EROFS",
		"EMLINK", "EPIPE", "EDOM", "ERANGE", "EDEADLK", "ENAMETOOLONG",
		"ENOLCK", "ENOSYS", "ENOTEMPTY", "ELOOP", "EWOULDBLOCK",
		"EINPROGRESS", "EALREADY", "ENOTSOCK", "EDESTADDRREQ",
		"EMSGSIZE", "EPROTOTYPE", "ENOPROTOOPT", "EPROTONOSUPPORT",
		"EOPNOTSUPP", "EAFNOSUPPORT", "EADDRINUSE", "EADDRNOTAVAIL",
		"ENETDOWN", "ENETUNREACH", "ECONNABORTED", "ECONNRESET",
		"ENOBUFS", "EISCONN", "ENOTCONN", "ETIMEDOUT", "ECONNREFUSED",
		"EHOSTUNREACH", "ECANCELED",
	} {
		mrb.DefineClassUnder(errnoMod, name, sysCallErr)
	}

	threadCls := mrb.DefineClass("Thread", mrb.objectClass)
	curThread := mrb.allocObject(threadCls)
	_ = mrb.SetIV(curThread, "@__locals", mrb.HashNew())
	threadCls.DefineClassMethod("current", func(mrb *MrbState, _ Value) MrbValue { return curThread }, ArgsNone())
	threadCls.DefineMethod("[]", func(mrb *MrbState, self Value) MrbValue {
		return mrb.HashGet(mrb.GetIV(self, "@__locals"), mrb.GetArgsFirst())
	}, ArgsReq(1))
	threadCls.DefineMethod("[]=", func(mrb *MrbState, self Value) MrbValue {
		k, v := mrb.GetArgs2()
		mrb.HashSet(mrb.GetIV(self, "@__locals"), k, v)
		return v
	}, ArgsReq(2))

	mrb.initKernel()
	mrb.initObject()
	mrb.initStruct()
	mrb.DefineGlobalConst("RUBY_VERSION", mrb.StrNew("4.1.0"))
	mrb.DefineGlobalConst("RUBY_ENGINE", mrb.StrNew("oruby"))
	mrb.DefineGlobalConst("RUBY_PLATFORM", mrb.StrNew(runtime.GOARCH+"-"+runtime.GOOS))
	mrb.initModuleAndClass()
	mrb.initException()
	mrb.initMrblib()
	mrb.initNilTrueFalse()
	mrb.initSymbol()
	mrb.initNumeric()
	mrb.initRational()
	mrb.initString()
	mrb.initArray()
	mrb.initHash()
	mrb.initRange()
	mrb.initProc()
	mrb.initProcess()
	mrb.initMath()
	mrb.bopRedefined = false
}
