//go:build !oruby_pure

package nokogiri

import (
	"testing"

	"github.com/oruby/oruby"
)

// A document's Ruby object must stay alive while any node, node set or
// fragment of it does (a Loofah fragment keeps its document only through
// Go pointers); a collected document crashed the next node lookup.
func TestDocumentOutlivesItsNodesUnderGC(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Resolve("nokogiri"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.Eval(`
	  frags = []
	  400.times do |i|
	    f = Nokogiri::HTML5.fragment("<p>hi #{i} <b>x</b></p>" * 5)
	    set = f.css("b")
	    frags << [f, set]
	    GC.start if i % 5 == 0
	    ("x" * 2000).dup
	  end
	  frags.all? { |f, set| set.size == 5 && set[0].node_type == 1 && f.xml? == false && set[4].parent.name == "p" }
	`)
	if err != nil || !v.Bool() {
		t.Fatalf("got %v, %v; want true, nil", v, err)
	}
}
