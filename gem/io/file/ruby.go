package file

import _ "embed"

// The Ruby halves of IO, File and Dir. cgo builds load them through
// gem/rb (bytecode from precompiled.orb), pure builds their .mrb copies.

//go:embed io_rw.rb
var ioRwRb string

//go:embed file_open.rb
var fileOpenRb string

//go:embed dir_glob.rb
var dirGlobRb string
