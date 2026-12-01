// Package pure is a pure Go (cgo-free) port of mruby's runtime that runs
// mruby bytecode: the RITE 0400 images mruby's mrbc writes.
//
//	mrb := pure.Open()
//	defer mrb.Close()
//	v, err := mrb.LoadIrepFile("app.mrb") // compiled with mrbc
//
// Files are one per type (hash.go holds RHash, hash_methods.go the Ruby
// methods of Hash); MrbState spans state*.go, context.go, vm*.go,
// funcall.go and args.go. Each file names the mruby sources it ports in a
// "Port of:" line. The Go API follows oruby's names (MrbState, Value,
// DefineMethod, Funcall, GetArgs, Raise). See DESIGN.md for the plan.
package pure
