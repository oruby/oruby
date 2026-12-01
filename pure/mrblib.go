// Embedded mruby mrblib bytecode and Enumerable.__update_hash.
// Port of: src/enum.c, mrblib/

package pure

import _ "embed"

//go:generate ../mruby/build/host/bin/mrbc -o mrblib.mrb ../mruby/mrblib/10error.rb ../mruby/mrblib/array.rb ../mruby/mrblib/compar.rb ../mruby/mrblib/enum.rb ../mruby/mrblib/hash.rb ../mruby/mrblib/kernel.rb ../mruby/mrblib/numeric.rb ../mruby/mrblib/range.rb ../mruby/mrblib/string.rb ../mruby/mrblib/symbol.rb

//go:embed mrblib.mrb
var mrblibBytes []byte

func (mrb *MrbState) initMrblib() {
	mrb.DefineModuleFunctionV(mrb.enumerableModule, "__update_hash", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		hash := args[0].Int()
		index := args[1].Int()
		hv := args[2].Int()
		hash ^= int64(uint32(hv) << (uint(index) % 16))
		return IntValue(hash)
	}, ArgsReq(3))

	if _, err := mrb.LoadIrepBytes(mrblibBytes); err != nil {
		panic("pure: load mrblib.mrb: " + err.Error())
	}
}
