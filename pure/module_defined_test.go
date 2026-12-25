package pure

import "testing"

// TestMethodDefinedInherit: method_defined?(name, false) & co. ask for the
// module's own method, and a module may alias a method of Object (both as
// ActiveSupport 8.0 and ActiveModel before 8.1.4 rely on).
func TestMethodDefinedInherit(t *testing.T) {
	src := `
class P; class << self; def cb = 1; private def pv = 1; end; def i; end; protected def pr; end; end
class C < P; end
class D < P; def self.cb = 2; end
module Pre; def i; end; def j; end; end
class Q; prepend Pre; def i; end; def k; end; end
s = C.singleton_class
r = [s.method_defined?(:cb, false), s.method_defined?(:cb), s.method_defined?(:cb, true), P.singleton_class.method_defined?(:cb, false),
  D.singleton_class.method_defined?(:cb, false), C.method_defined?(:i, false), P.method_defined?(:i, false), s.public_method_defined?(:cb, false),
  s.private_method_defined?(:pv, false), s.private_method_defined?(:pv), P.singleton_class.private_method_defined?(:pv, false),
  C.protected_method_defined?(:pr, false), P.protected_method_defined?(:pr, false), Q.method_defined?(:k, false), Q.method_defined?(:j, false)]
C.define_singleton_method(:cb) { 3 }
r << s.method_defined?(:cb, false)
module M; alias had respond_to?; def respond_to?(m, p = false) = m == :zz || super; end
class E1; include M; end
r << E1.new.had(:zz) << E1.new.respond_to?(:zz) << (begin; Module.new { alias a b }; rescue NameError; :error; end)
r.inspect
`
	const want = "[false, true, true, true, true, false, true, false, false, true, true, false, true, true, false, true, false, true, :error]"
	mrb := Open()
	defer mrb.Close()
	v, err := mrb.LoadIrepBytes(compile(t, src, false))
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
