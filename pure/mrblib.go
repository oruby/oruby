// Embedded mruby mrblib bytecode and Enumerable.__update_hash.
// Port of: src/enum.c, mrblib/

package pure

import (
	_ "embed"
	"strings"
	"sync/atomic"
)

//go:generate ../mruby/build/host/bin/mrbc -o mrblib.mrb ../mruby/mrblib/10error.rb ../mruby/mrblib/array.rb ../mruby/mrblib/compar.rb ../mruby/mrblib/enum.rb ../mruby/mrblib/hash.rb ../mruby/mrblib/kernel.rb ../mruby/mrblib/numeric.rb ../mruby/mrblib/range.rb ../mruby/mrblib/string.rb ../mruby/mrblib/symbol.rb

//go:embed mrblib.mrb
var mrblibBytes []byte

// mrbgems.mrb is the Ruby half (mrblib) of mruby's core extension gems:
// Array, Hash, String, Enumerable, Numeric, Range, Symbol, Proc, Object
// and Comparable methods beyond the core. Loaded after mrblib.mrb, before
// pure's Go methods are defined, so a Go method of the same name wins.
//
//go:generate ../mruby/build/host/bin/mrbc -o mrbgems.mrb ../mruby/mrbgems/mruby-array-ext/mrblib/array.rb ../mruby/mrbgems/mruby-hash-ext/mrblib/hash.rb ../mruby/mrbgems/mruby-string-ext/mrblib/string.rb ../mruby/mrbgems/mruby-enum-ext/mrblib/enum.rb ../mruby/mrbgems/mruby-enum-ext/mrblib/array.rb ../mruby/mrbgems/mruby-numeric-ext/mrblib/numeric_ext.rb ../mruby/mrbgems/mruby-range-ext/mrblib/range.rb ../mruby/mrbgems/mruby-symbol-ext/mrblib/symbol.rb ../mruby/mrbgems/mruby-proc-ext/mrblib/proc.rb ../mruby/mrbgems/mruby-object-ext/mrblib/object.rb ../mruby/mrbgems/mruby-compar-ext/mrblib/compar.rb enum_ext.rb core_more.rb
//go:embed mrbgems.mrb
var mrbgemsBytes []byte

func (mrb *MrbState) initMrblib() {
	mrb.initMrblibHelpers()
	mrb.DefineModuleFunctionV(mrb.enumerableModule, "__update_hash", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		hash := args[0].Int()
		index := args[1].Int()
		hv := args[2].Int()
		hash ^= int64(uint32(hv) << (uint(index) % 16))
		return IntValue(hash)
	}, ArgsReq(3))

	// Integer.__ensure(val): val as an Integer by to_int (the mrblib idiom
	// for an implicit conversion, mruby numeric.c int_s_ensure)
	mrb.DefineClassMethodV(mrb.integerClass, "__ensure", func(mrb *MrbState, self Value) Value {
		v, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))
	if mrb.shared != nil {
		ir, err := mrb.shared.getOrLoadIrep("<mrblib>", mrblibBytes, nil)
		if err != nil {
			panic("pure: load mrblib.mrb: " + err.Error())
		}
		if _, err := mrb.RunIrep(ir); err != nil {
			panic("pure: load mrblib.mrb: " + err.Error())
		}
		mrb.clearIrepCode(ir)
	} else if _, err := mrb.LoadIrepBytes(mrblibBytes); err != nil {
		panic("pure: load mrblib.mrb: " + err.Error())
	}
	// mruby's Enumerable#hash reads all of the object, an IO too; MRI has
	// none (Array, Struct, Set and Range have their own)
	mrb.enumerableModule.mt.del(mrb.Intern("hash"))
	mrb.methodsChanged(mrb.enumerableModule)
}

// loadMrbgems loads mrbgems.mrb once pure's Go methods exist (its class
// bodies alias some, as `alias append push`), adding only the methods pure
// does not define: a method a class had before is put back afterwards.
// droppedMrbgems lists the mrbgems methods the last loadMrbgems dropped for
// a missing helper (TestMrbgemsHelpersPresent keeps it to known ones).
var droppedMrbgems atomic.Pointer[[]string]

func (mrb *MrbState) loadMrbgems() {
	classes := []*RClass{mrb.arrayClass, mrb.hashClass, mrb.stringClass, mrb.enumerableModule,
		mrb.numericClass, mrb.integerClass, mrb.floatClass, mrb.rangeClass, mrb.symbolClass,
		mrb.procClass, mrb.objectClass, mrb.kernelModule, mrb.comparableModule}
	saved := make([]map[MrbSym]Method, len(classes))
	for i, c := range classes {
		if c.mt != nil {
			saved[i] = make(map[MrbSym]Method, c.mt.len())
			c.mt.each(func(k MrbSym, m Method) {
				saved[i][k] = m
			})
		}
	}
	if mrb.shared != nil {
		ir, err := mrb.shared.getOrLoadIrep("<mrbgems>", mrbgemsBytes, nil)
		if err != nil {
			panic("pure: load mrbgems.mrb: " + err.Error())
		}
		if _, err := mrb.RunIrep(ir); err != nil {
			panic("pure: load mrbgems.mrb: " + err.Error())
		}
		mrb.clearIrepCode(ir)
	} else if _, err := mrb.LoadIrepBytes(mrbgemsBytes); err != nil {
		panic("pure: load mrbgems.mrb: " + err.Error())
	}
	var dropped []string
	defer func() { droppedMrbgems.Store(&dropped) }()
	for i, c := range classes {
		// a new method that calls an internal helper only mruby's C side has
		// (__min, __fill_exec, ...) is dropped: the inherited one stays
		var toDrop []MrbSym
		c.mt.each(func(k MrbSym, m Method) {
			if old, had := saved[i][k]; had && !rubyMethod(old) || m.Proc == nil || m.Proc.irep == nil {
				return
			}
			if h := mrb.missingHelper(c, m.Proc.irep); h != "" {
				dropped = append(dropped, c.name+"#"+mrb.Name(k))
				toDrop = append(toDrop, k)
			}
		})
		for _, k := range toDrop {
			c.mt.del(k)
		}
		for k, m := range saved[i] {
			// a gem's own Ruby version of a Ruby method of mrblib stays
			// (Enumerable#any?(pattern) in enum-ext)
			if now, ok := c.mt.get(k); ok && rubyMethod(m) && rubyMethod(now) {
				continue
			}
			mrb.DefineMethodRaw(c, k, m)
		}
	}
}

func rubyMethod(m Method) bool { return m.Proc != nil && m.Proc.irep != nil }

// missingHelper is the first internal helper (a __name method) ir or its
// blocks call that no core class defines (for instances of c, Array, Hash,
// String, Object, or Integer.__ensure), or "".
func (mrb *MrbState) missingHelper(c *RClass, ir *Irep) string {
	for _, sym := range ir.Syms {
		name := mrb.Name(sym)
		if !strings.HasPrefix(name, "__") || name == "__send__" || name == "__id__" || name == "__method__" || name == "__dir__" {
			continue
		}
		found := false
		// on the receiver's class, or on another core class (enum-ext calls
		// x.__svalue on a block's Array), or Integer.__ensure, Enumerable.__grep
		for _, k := range []*RClass{c, mrb.arrayClass, mrb.hashClass, mrb.stringClass, mrb.objectClass, mrb.ClassOf(mrb.integerClass.Value()), mrb.ClassOf(mrb.rangeClass.Value()), mrb.ClassOf(mrb.enumerableModule.Value()), mrb.ClassOf(mrb.kernelModule.Value())} {
			if m, _ := mrb.FindMethod(k, sym); m.Defined() {
				found = true
				break
			}
		}
		if !found {
			return name
		}
	}
	for _, r := range ir.Reps {
		if r != nil {
			if h := mrb.missingHelper(c, r); h != "" {
				return h
			}
		}
	}
	return ""
}
