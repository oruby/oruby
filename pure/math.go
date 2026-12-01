// The Math module: Math::DomainError so far (the functions are not ported yet).
// Port of: mrbgems/mruby-math/src/math.c

package pure

func (mrb *MrbState) initMath() {
	mm := mrb.DefineModule("Math")
	mrb.mathDomainError = mrb.DefineClassUnder(mm, "DomainError", mrb.standardError)
}
