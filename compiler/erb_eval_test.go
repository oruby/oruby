package compiler

import (
	"strings"
	"testing"

	"github.com/oruby/oruby"
)

func TestResolveERBDefinition(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	r := NewDependencyResolver(mrb, nil)
	r.pureRuntime = true
	ev := EvalSource{
		Src:  "def _app_views_test_html_erb__123_456(local_assigns, output_buffer, &_); output_buffer; end",
		File: "/app/views/test.html.erb",
		ERB:  true,
	}
	if _, err := r.resolveEval(ev, 0); err != nil {
		t.Fatal(err)
	}
	reflective := ev
	reflective.Src = strings.Replace(ev.Src, "; output_buffer;", "; __method__;", 1)
	if _, err := r.resolveEval(reflective, 0); err == nil || !strings.Contains(err.Error(), "observes its template method name") {
		t.Fatalf("expected method name reflection to be rejected, got %v", err)
	}
	ev.Src += "\n:extra_code"
	if _, err := r.resolveEval(ev, 0); err == nil || !strings.Contains(err.Error(), "needs a single template method definition") {
		t.Fatalf("expected extra top-level code to be rejected, got %v", err)
	}
}
