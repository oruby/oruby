//go:build !oruby_pure

// Package stdlib registers ORuby's standard-library providers, including
// libraries implemented in Go, Ruby sources, and other ORuby gems.
package stdlib

import (
	"crypto/rand"
	"embed"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/base64"
	_ "github.com/oruby/oruby/gem/bigdecimal"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/coverage"
	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/env"
	_ "github.com/oruby/oruby/gem/erubi"
	_ "github.com/oruby/oruby/gem/etc"
	_ "github.com/oruby/oruby/gem/ffi"
	_ "github.com/oruby/oruby/gem/fiddle"
	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/console"
	_ "github.com/oruby/oruby/gem/io/file"
	_ "github.com/oruby/oruby/gem/io/popen"
	_ "github.com/oruby/oruby/gem/json"
	_ "github.com/oruby/oruby/gem/load"
	_ "github.com/oruby/oruby/gem/marshal"
	_ "github.com/oruby/oruby/gem/objspace"
	_ "github.com/oruby/oruby/gem/process"
	_ "github.com/oruby/oruby/gem/pty"
	_ "github.com/oruby/oruby/gem/racc"
	_ "github.com/oruby/oruby/gem/ractor"
	"github.com/oruby/oruby/gem/rb"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	_ "github.com/oruby/oruby/gem/strscan"
	_ "github.com/oruby/oruby/gem/thread"
	_ "github.com/oruby/oruby/gem/time"
	_ "github.com/oruby/oruby/gem/transcode"
	_ "github.com/oruby/oruby/gem/uri"
	_ "github.com/oruby/oruby/gem/yaml"
	_ "github.com/oruby/oruby/gem/zlib"
)

//go:embed ruby/*.rb
//go:embed ruby/drb/*.rb ruby/drb/LICENSE.txt
//go:embed ruby/matrix/*.rb ruby/matrix/BSDL ruby/matrix/COPYING
//go:embed ruby/mri/*.rb
var rubyFS embed.FS

func load(mrb *oruby.MrbState, name string) {
	src, err := embeddedSource(rubyFS, name)
	if err != nil {
		panic(err)
	}
	rb.LoadRuby(mrb, name+".rb", src)
}

func init() {
	oruby.LazyGem("expect", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "expect")
		return nil
	})
	oruby.LazyGem("drb", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "drb")
		return nil
	})
	for _, feature := range embeddedDirFeatures(rubyFS) {
		oruby.LazyGem(feature, func(mrb *oruby.MrbState) interface{} {
			load(mrb, feature)
			return nil
		})
	}
	// require names of libraries provided by eagerly loaded oruby gems
	oruby.LazyGem("stringio", func(mrb *oruby.MrbState) interface{} {
		// MRI's StringIO is C: as <internal:> code its gets sets the
		// caller's $_ (go-mrb.c svar_start), and backtraces skip its frames
		src, err := rubyFS.ReadFile("ruby/stringio.rb")
		if err != nil {
			panic(err)
		}
		rb.LoadRuby(mrb, "<internal:stringio>", src)
		defineStringIOFast(mrb)
		return nil
	})
	oruby.LazyGem("tempfile", func(mrb *oruby.MrbState) interface{} {
		mrb.Resolve("io/file")
		mrb.Resolve("tmpdir")
		return nil
	})
	for _, name := range []string{"set", "fiber", "enumerator", "rational", "continuation", "thread.rb", "io/nonblock", "io/wait", "English"} {
		oruby.LazyGem(name, func(*oruby.MrbState) interface{} { return nil })
	}
	oruby.LazyGem("prettyprint", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "prettyprint")
		return nil
	})
	oruby.LazyGem("pp", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "pp")
		return nil
	})
	oruby.LazyGem("random/formatter", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "formatter")
		return nil
	})
	oruby.LazyGem("securerandom", func(mrb *oruby.MrbState) interface{} {
		mrb.Require("random/formatter")
		mod := mrb.DefineModule("SecureRandom")
		mod.DefineClassMethod("gen_random", secureBytes, mrb.ArgsReq(1))
		mod.DefineClassMethod("bytes", secureBytes, mrb.ArgsReq(1))
		load(mrb, "securerandom")
		return nil
	})
	for _, name := range []string{"abbrev", "benchmark", "find", "shellwords", "tmpdir"} {
		oruby.LazyGem(name, func(mrb *oruby.MrbState) interface{} {
			load(mrb, name)
			return nil
		})
	}
	oruby.LazyGem("monitor", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "monitor")
		return nil
	})
	oruby.LazyGem("timeout", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "timeout")
		return nil
	})
	oruby.LazyGem("fcntl", func(mrb *oruby.MrbState) interface{} {
		mod := mrb.DefineModule("Fcntl")
		for name, v := range fcntlConstants() {
			mod.Const(name, v)
		}
		mod.Const("VERSION", "1.3.0")
		return nil
	})
	oruby.LazyGem("rbconfig/sizeof", func(mrb *oruby.MrbState) interface{} {
		mrb.Require("rbconfig")
		rb.LoadRuby(mrb, "<internal:rbconfig/sizeof>", []byte(sizeofSource()))
		return nil
	})
	// Reentrant SynchronizedMapBackend for concurrent-ruby (which falls back
	// to a non-reentrant Mutex backend on non-MRI RUBY_ENGINE, deadlocking on
	// Rails's ActiveSupport::Notifications::Fanout nested compute_if_absent).
	oruby.LazyGem("concurrent/collection/map/synchronized_map_backend", func(mrb *oruby.MrbState) interface{} {
		load(mrb, "concurrent_sync_map")
		return nil
	})
}

func secureBytes(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	n, err := rb.Int(mrb, mrb.GetArgsFirst())
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if n < 0 {
		return mrb.Raise(mrb.EArgumentError(), "negative string size (or size too big)")
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return mrb.Raise(mrb.ERuntimeError(), err.Error())
	}
	v := mrb.BytesValue(buf)
	return mrb.Call(v, "force_encoding", mrb.StrNew("ASCII-8BIT"))
}
