package pure

import "testing"

// A Symbol#to_proc block is called without its proc's frame (CallProcKw):
// the method gets the rest of the arguments, errors and visibility are the
// method call's.
func TestSymbolProcDirectCall(t *testing.T) {
	bin := compile(t, `
class SP
  def initialize(v) = @v = v
  def v = @v
  def boom = raise(ArgumentError, "boom")
  def secret = 1
  private :secret
  def prot = 2
  protected :prot
end
class MM
  def method_missing(name, *) = [:mm, name]
  def respond_to_missing?(*) = true
  private def hidden = 1
end
r = []
r << %w[a b].each(&:-@).frozen?
r << [1, 2, 3].map(&:to_s)
r << [1, 2, 3].inject(&:+)
r << [SP.new(1), SP.new(2)].sum(&:v)
r << (begin; [SP.new(1)].each(&:boom); rescue ArgumentError => e; e.message; end)
r << (begin; [SP.new(1)].map(&:secret); rescue NoMethodError; :private; end)
r << (begin; :upcase.to_proc.call; rescue ArgumentError => e; e.message; end)
r << :+.to_proc.call(1, 2)
r << [[1, 2]].map(&:first)
r << (begin; [SP.new(1)].map(&:secret); rescue NoMethodError => e; e.message; end)
r << (begin; [SP.new(1)].map(&:prot); rescue NoMethodError => e; e.message; end)
r << [MM.new].map(&:hidden)
r
`, false)
	mrb := Open()
	defer mrb.Close()
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	v, err := mrb.RunIrep(lb.Irep)
	if err != nil {
		t.Fatal(err)
	}
	want := `[false, ["1", "2", "3"], 6, 3, "boom", :private, "no receiver given", 3, [1], "private method 'secret' called for an instance of SP", "protected method 'prot' called for an instance of SP", [[:mm, :hidden]]]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
