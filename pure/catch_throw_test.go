package pure

import "testing"

// Kernel#throw carries its tag and value in the exception's fields
// (throwTag/throwVal) with a shared message; catch, nesting, ensure and an
// uncaught throw answer as MRI 4.1 does.
func TestCatchThrowFields(t *testing.T) {
	out, err := run(t, `r = []
r << catch(:a) { throw :a, 1; 2 }
r << catch(:a) { catch(:b) { throw :a, 3 }; 4 }
r << catch { |t| throw t, 5 }
r << (begin; throw :nope; rescue UncaughtThrowError => e; e.message; end)
r << catch(:x) { begin; throw :x, 6; ensure; r << :ens; end }
o = Object.new; r << catch(o) { throw o }.inspect
r << catch(:z) { 7 }
puts r.inspect
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[1, 3, 5, \"uncaught throw :nope\", :ens, 6, \"nil\", 7]\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
