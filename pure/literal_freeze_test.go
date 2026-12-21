package pure

import "testing"

// `"lit".freeze` is rewritten (prism.go) to __oruby_literal_freeze with a
// block that sends #freeze: frozen in place, with no Proc, while
// String#freeze is the builtin; the redefined one is called once it is not.
// (oruby-only helper: not in runTests, which MRI also runs.)
func TestLiteralFreezeHelper(t *testing.T) {
	got, err := run(t, `
a = ::Kernel.__oruby_literal_freeze(+"a") { |s| s.freeze }
p [a, a.frozen?]
class String
  def freeze = "redefined"
end
p ::Kernel.__oruby_literal_freeze(+"b") { |s| s.freeze }
p ::Kernel.__oruby_literal_freeze(+"c")
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `["a", true]
"redefined"
"redefined"
`; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
