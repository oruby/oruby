package pure

import (
	"os"
	"path/filepath"
	"testing"
)

// TestInstanceExecMakesNoSingleton: as in MRI, an object that runs a block
// with instance_exec or instance_eval gets a singleton class only when the
// block can define a method; where such methods go stays the same.
func TestInstanceExecMakesNoSingleton(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	run := func(src string) string {
		t.Helper()
		v, err := mrb.LoadIrepBytes(compile(t, src, false))
		if err != nil {
			t.Fatal(err)
		}
		return mrb.String(v)
	}
	run(`class Foo; @@cv = :cv; K = 1; def initialize = @a = 1; def a = @a; def up = :foo; end
class Bar < Foo; def up = instance_exec { [1].map { a } + [super()] }; end
$o = (1..20).map { Bar.new }; nil`)
	for i, c := range []struct {
		src, want string
		single    bool
	}{
		{`$o[0].instance_exec(2) { |x| @a = x; [a, self.class, [3].map { |y| y + a }] }.inspect`, `[2, Bar, [5]]`, false},
		{`$o[1].instance_eval { a }.inspect`, `1`, false},
		{`$o[2].instance_exec { def own = 7; own }.inspect + Bar.method_defined?(:own).inspect`, `7false`, true},
		{`$o[3].instance_exec { 1.times { def own = 8 } }; $o[3].own.inspect + $o[4].respond_to?(:own).inspect`, `8false`, true},
		{`$o[4].instance_exec { send(:eval, "def own = 9") }; $o[4].own.inspect + Bar.method_defined?(:own).inspect`, `9false`, true},
		{`$o[5].instance_exec { 1.times { send(:binding).eval("def own = 10") } }; $o[5].own.inspect + Bar.method_defined?(:own).inspect`, `10false`, true},
		{`$o[6].instance_exec { alias b a; b }.inspect + Bar.method_defined?(:b).inspect`, `1false`, true},
		{`$o[7].up.inspect`, `[1, :foo]`, true},
		{`$o[8].instance_exec($o[8], &:a).inspect`, `1`, false},
		{`5.instance_exec { self + 1 }.inspect + nil.instance_eval { inspect } + :s.instance_exec { to_s }`, `6nils`, false},
		{`Bar.class_exec { def klass = :k }; Bar.instance_exec { def meta = :m }; [Bar.new.klass, Bar.meta].inspect`, `[:k, :m]`, false},
		{`$o[9].instance_exec { K2 = 5 }; Object.const_defined?(:K2).inspect`, `true`, false},
		{`$o[10].instance_exec { lambda { a } }.call.inspect`, `1`, false},
		{`$p = proc { a }; $o[11].instance_exec(&$p); $o[11].instance_exec(&$p).inspect`, `1`, false},
	} {
		if got := run(c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
		if i >= 12 || i == 9 {
			continue
		}
		o := mrb.AryEntry(mrb.GVGet(mrb.Intern("$o")), i)
		if got := mrb.ClassOf(o).tt == MrbTTSClass; got != c.single && i != 10 {
			t.Errorf("%s\nsingleton class: %v, want %v", c.src, got, c.single)
		}
	}
}
