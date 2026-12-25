package pure

import "testing"

// defined?(@@x) reads the caller's scope, whether or not its call site runs
// the Go method in a frame of its own (Action Dispatch's IntegrationTest).
func TestDefinedCVarInModuleMethod(t *testing.T) {
	got, err := run(t, `
module Behavior
  @@app = nil
  module ClassMethods
    def app
      if defined?(@@app) && @@app
        @@app
      else
        :default
      end
    end
    def app=(app)
      @@app = app
    end
  end
  def app = self.class.app
end
class Case
  include Behavior
  extend Behavior::ClassMethods
end
def try = begin; yield; rescue NameError => e; e.message; end
res = []
3.times { res << try { Case.app } << try { Case.new.app } }
Case.app = 5
3.times { res << try { Case.app } << try { Case.new.app } }
res << try { Case.app }
puts res.inspect
`)
	want := "[:default, :default, :default, :default, :default, :default, 5, 5, 5, 5, 5, 5, 5]\n"
	if err != nil || got != want {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}
