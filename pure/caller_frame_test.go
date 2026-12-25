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

// The class enumEach stops an #each with is held by the state alone: a full
// GC freed it, and the next Enumerable#first or #find used what came to lie
// in its place.
func TestEnumStopClassSurvivesGC(t *testing.T) {
	got, err := run(t, `
class Three
  include Enumerable
  def each
    yield 1
    yield 2
    yield 3
  rescue StandardError
    :never
  end
end
res = []
hold = []
3.times do
  res << Three.new.first << Three.new.find { |x| x == 2 } << Three.new.include?(1)
  GC.start
  hold << Array.new(40_000) { "live" * 2 } # one of them takes a freed slot
end
puts res.inspect
`)
	want := "[1, 2, true, 1, 2, true, 1, 2, true]\n"
	if err != nil || got != want {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}

func TestThreadExitAndKillOfClass(t *testing.T) {
	got, err := run(t, `
res = []
t = Thread.new { begin; res << 1; Thread.exit; res << :no; ensure; res << 2; end }
res << t.join.equal?(t) << t.value
u = Thread.new { sleep }
Thread.pass
res << Thread.kill(u).equal?(u)
u.join
res << u.alive?
res << begin; Thread.kill(1); rescue TypeError => e; e.message; end
puts res.inspect
`)
	want := "[1, 2, true, nil, true, false, \"wrong argument type Integer (expected VM/thread)\"]\n"
	if err != nil || got != want {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}
