//go:build oruby_pure

package puma_http11_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/goext/puma_http11"
	"github.com/oruby/oruby/pure"
)

// TestPure runs a script through the eval compiler (bin/orubyc) on the pure
// runtime. The expected value is MRI 4.1's result with the gem's own C
// extension.
func TestPure(t *testing.T) {
	orubyc, err := filepath.Abs(filepath.Join("..", "..", "bin", "orubyc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(pureScript, "puma.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != pureWant {
		t.Fatalf("got  %s\nwant %s", got, pureWant)
	}
}

const pureScript = `require "puma/puma_http11"
hp = Puma::HttpParser.new
env = {}
raw = "GET /users/42?a=1&b=2#frag HTTP/1.1\r\nHost: example.com:3000\r\nX-Test: val1\r\nX-Test: val2\r\nContent-Type: text/plain\r\nContent-Length: 5\r\n\r\nhello"
n = hp.execute(env, raw, 0)
r = [n, hp.nread, hp.finished?, hp.error?, hp.body, env.sort]
hp2 = Puma::HttpParser.new
r << (hp2.execute({}, "BAD\r\n\r\n", 0) rescue $!.class)
r.inspect
`

const pureWant = `[136, 136, true, false, "hello", [["CONTENT_LENGTH", "5"], ["CONTENT_TYPE", "text/plain"], ["FRAGMENT", "frag"], ["HTTP_HOST", "example.com:3000"], ["HTTP_X_TEST", "val1, val2"], ["QUERY_STRING", "a=1&b=2"], ["REQUEST_METHOD", "GET"], ["REQUEST_PATH", "/users/42"], ["REQUEST_URI", "/users/42?a=1&b=2"], ["SERVER_PROTOCOL", "HTTP/1.1"]], Puma::HttpParserError]`
