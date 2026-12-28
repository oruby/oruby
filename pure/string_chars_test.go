package pure

import (
	"bytes"
	"testing"
)

func TestStrByteIndexZeroMakesNoTable(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	v := mrb.StringValue("ž" + string(bytes.Repeat([]byte("x"), 100000)))
	if n := testing.AllocsPerRun(10, func() {
		mrb.strSpans = [4]strSpan{}
		if b, ok := mrb.StrByteIndex(v, 0); b != 0 || !ok {
			t.Fatal(b, ok)
		}
	}); n != 0 {
		t.Errorf("%v allocations for position 0", n)
	}
	if b, ok := mrb.StrByteIndex(v, 1); b != 2 || !ok {
		t.Errorf("position 1 is byte %d, %v", b, ok)
	}
}

// FindMethod's cache answers for a class with many methods, and forgets
// them when the class, an included module or a superclass changes.
func TestFindMethodCacheForgets(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	v, err := mrb.LoadIrepBytes(compile(t, `
module FcM; def m; :mod; end; end
class FcA; 40.times { |i| define_method("x#{i}") { i } }; def a; 1; end; end
class FcB < FcA; include FcM; end
o = FcB.new
40.times { |i| o.__send__("x#{i}") }
out = []
3.times { out << o.__send__(:a) << o.__send__(:m) << o.respond_to?(:late) }
class FcA; def a; 2; end; def late; end; end
module FcM; def m; :mod2; end; end
3.times { out << o.__send__(:a) << o.__send__(:m) << o.respond_to?(:late) }
class FcB; def a; 3; end; undef_method :late; end
out << o.__send__(:a) << o.respond_to?(:late)
class FcB; remove_method :a; end
out << o.__send__(:a)
out.inspect`, false))
	if err != nil {
		t.Fatal(err)
	}
	want := "[1, :mod, false, 1, :mod, false, 1, :mod, false, 2, :mod2, true, 2, :mod2, true, 2, :mod2, true, 3, false, 2]"
	if got := v.String(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
