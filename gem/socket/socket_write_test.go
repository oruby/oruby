//go:build !oruby_pure

package socket_test

import (
	"testing"

	"github.com/oruby/oruby"
)

// A write to a socket keeps what was read ahead and not taken yet.
func TestSocketWriteKeepsReadAhead(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
require "socket"
%w[write puts syswrite write_nonblock].map { |m|
  a, b = UNIXSocket.pair
  b.write("x\ny\n")
  line = a.gets
  a.__send__(m, "q")
  b.close_write
  r = [line, a.gets]
  a.close
  b.close
  r
}.uniq.inspect`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != `[["x\n", "y\n"]]` {
		t.Errorf("got %s", got)
	}
}
