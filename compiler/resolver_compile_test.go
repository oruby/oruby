package compiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/oruby/oruby"
)

// jumpOverflowSrc jumps over n string literals. Around 5,000 of them the
// jump fits mruby's 16-bit offset only without oruby's per-literal rewrites
// (frozen_string_literal turns each literal into "lit".-@).
func jumpOverflowSrc(n int) string {
	var b strings.Builder
	b.WriteString("# frozen_string_literal: true\nx = if $c\n  [")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%q, ", fmt.Sprintf("s%d", i))
	}
	b.WriteString("]\nend\nx\n")
	return b.String()
}

// TestCompileSourceJumpOverflow: a file whose rewritten code overflows a
// jump compiles without the per-literal rewrites, as the runtime loader
// retries it (aws-sdk-s3's endpoint_provider.rb, marcel/tables.rb).
func TestCompileSourceJumpOverflow(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	r := &DependencyResolver{mrb: mrb}
	irep, err := r.compileSource(jumpOverflowSrc(5500), "big.rb", 0)
	if err != nil {
		t.Fatalf("compileSource: %v", err)
	}
	if len(irep.ISeq()) == 0 {
		t.Fatal("empty irep")
	}
	if _, err := r.compileSource("def broken(", "broken.rb", 0); err == nil {
		t.Fatal("a syntax error must still fail")
	}
}
