package pure

import "testing"

// A method under a name of the catalog is not Rails' because it is an alias of
// another of Rails' methods.
func TestIdiomsLeaveAliasesOfOtherMethods(t *testing.T) {
	ruby, fast := runIdiomParity(t, `
module ActionController
  module RequestForgeryProtection
    def xor_byte_strings(a, b) = "Rails'"
    def other(a, b) = "other " + a + b
  end
end
class Odd; include ActionController::RequestForgeryProtection; alias_method :xor_byte_strings, :other; def go = xor_byte_strings("a", "b"); end
3.times.map { Odd.new.go }.join(" ")
`)
	if ruby != "other ab other ab other ab" || fast != ruby {
		t.Fatalf("ruby %q, fast %q", ruby, fast)
	}
}
