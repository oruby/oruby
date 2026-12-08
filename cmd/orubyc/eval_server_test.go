package main

import (
	"bytes"
	"testing"

	"github.com/oruby/oruby"
)

func TestCompileEvalRegexpLiteral(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	for _, source := range []string{`/foo/`, `/(?u)\w+/`, `/(?u)\w/u`} {
		if _, err := compileEvalBytes(mrb, []byte(source), "(eval)", 1, [][]string{{"local"}}); err != nil {
			t.Errorf("compile eval %s: %v", source, err)
		}
	}
}

func TestCompileEvalPreservesAnonymousForwarding(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	source := []byte(`def forward(...); target(...); end; /foo/`)
	binary, err := compileEvalBytes(mrb, source, "(eval)", 1, [][]string{{"local"}})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(binary, []byte("__oruby_fwd")) {
		t.Fatal("eval sidecar emitted cgo's anonymous-forwarding helper")
	}
}
