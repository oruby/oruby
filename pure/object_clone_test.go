package pure

import "testing"

func TestObjectClonePreservesSingletonAndModules(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
module PageScopeMethods
  def total_pages
    42
  end
end

module ActiveRecordPageScope
  include PageScopeMethods
  def limit_and_offset
    :ok
  end
end

class Relation
  def initialize
    @v = [1, 2]
  end
  def initialize_copy(other)
    @v = other.instance_variable_get(:@v).dup
  end
end

r = Relation.new
r.extend(ActiveRecordPageScope)
def r.custom_singleton
  :singleton
end

cloned = r.clone
duped = r.dup
[
  cloned.total_pages,
  cloned.limit_and_offset,
  cloned.custom_singleton,
  duped.respond_to?(:total_pages),
  duped.respond_to?(:custom_singleton),
  cloned.object_id != r.object_id,
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	want := `[42, :ok, :singleton, false, false, true]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestObjectCloneFreezeOption(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
s = +"hello"
s.freeze
[
  s.clone.frozen?,
  s.clone(freeze: false).frozen?,
  (+"abc").clone(freeze: true).frozen?,
  s.dup.frozen?,
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	want := `[true, false, true, false]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
