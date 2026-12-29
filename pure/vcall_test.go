package pure

import "testing"

// A missing method called as a variable is MRI's NameError, not a
// NoMethodError. Interpreted only: compiled code raises a NoMethodError.
func TestUndefinedLocal(t *testing.T) {
	got, err := run(t, `def f(a = bbb) = a
class Q; def a = zzz; end
class R; def method_missing(m, *) = m == :qq ? 7 : super; def a = qq; def b = rr; end
def try = yield
[-> { f }, -> { ccc }, -> { self.ccc }, -> { ccc() }, -> { Q.new.a }, -> { R.new.a }, -> { R.new.b }].each { |l|
  begin; p l.call; rescue NameError => e; p [e.class, e.message, e.name]; end
}
`)
	want := `[NameError, "undefined local variable or method 'bbb' for main", :bbb]
[NameError, "undefined local variable or method 'ccc' for main", :ccc]
[NoMethodError, "undefined method 'ccc' for main", :ccc]
[NoMethodError, "undefined method 'ccc' for main", :ccc]
[NameError, "undefined local variable or method 'zzz' for an instance of Q", :zzz]
7
[NameError, "undefined local variable or method 'rr' for an instance of R", :rr]
`
	if err != nil || got != want {
		t.Errorf("error %v, got:\n%s\nwant:\n%s", err, got, want)
	}
}
