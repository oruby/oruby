//go:build !oruby_pure

package nethttp_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/stdlib"
)

// TestAbandonedHandshakes: a connect_nonblock that nobody finishes leaves no
// goroutine once its socket is collected
func TestAbandonedHandshakes(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(`require "socket"; require "openssl"; $ctx = OpenSSL::SSL::SSLContext.new; nil`); err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	v, err := mrb.Eval(`
def abandon
  a, b = UNIXSocket.pair
  r = OpenSSL::SSL::SSLSocket.new(a, $ctx).connect_nonblock(exception: false)
  a.close; b.close
  r
end
100.times.map { abandon }.uniq.inspect`)
	if err != nil || v.String() != "[:wait_readable]" {
		t.Fatal(v, err)
	}
	for i := 0; ; i++ {
		if _, err := mrb.Eval("GC.start"); err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		n := runtime.NumGoroutine() - before
		if n < 10 {
			break
		}
		if i == 40 {
			t.Fatalf("%d goroutines left of 100 abandoned handshakes", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
