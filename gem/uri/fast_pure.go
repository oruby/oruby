//go:build oruby_pure

package uri

import "github.com/oruby/oruby/pure"

// defineFast answers URI::DEFAULT_PARSER.unescape of a String without its
// Ruby code (uri.rb).
func defineFast(mrb *pure.MrbState, mod *pure.RClass) {
	parser := mrb.ClassGetUnder(mod, "RFC3986_Parser")
	mrb.DefineFastMethod(parser, "unescape", pure.ArgsArg(1, 1), func(mrb *pure.MrbState, _ pure.Value, args []pure.Value) (pure.Value, bool) {
		if len(args) == 0 || args[0].Type() != pure.MrbTTString {
			return pure.NilValue(), false
		}
		return mrb.StrNew(unescape(args[0].String(), false)), true
	})
}
