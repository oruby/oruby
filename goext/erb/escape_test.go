//go:build !oruby_pure

package erb_test

import (
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/load"
	_ "github.com/oruby/oruby/gem/transcode"
	_ "github.com/oruby/oruby/goext/erb"
)

func TestHTMLEscape(t *testing.T) {
	mrb, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	defer mrb.Close()
	v, err := mrb.Eval(escapeScript)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != escapeWant {
		t.Fatalf("got  %s\nwant %s", got, escapeWant)
	}
}
