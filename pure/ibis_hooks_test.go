package pure

import (
	"testing"
	"time"
)

func TestIbisBootHooksAndTTLTable(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	calls := 0
	RegisterIbisBootHook("test-hook", func(m *MrbState) error {
		calls++
		return nil
	})
	if err := mrb.RunIbisBootHooks(); err != nil {
		t.Fatal(err)
	}
	if err := mrb.RunIbisBootHooks(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("boot hook ran %d times, want 1", calls)
	}

	tbl := NewIbisTTLTable()
	s := mrb.StrNew("cached-branding")
	tbl.Set(mrb, "example.test", s, time.Minute)
	mrb.FullGC()
	got, ok := tbl.Get("example.test")
	if !ok || got.String() != "cached-branding" {
		t.Fatalf("after FullGC: ok=%v got=%v", ok, got)
	}
	tbl.Clear(mrb)
	if _, ok := tbl.Get("example.test"); ok {
		t.Fatal("expected cache miss after Clear")
	}
}

func TestIbisWrapClassMethodCache(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	_, err := mrb.LoadIrepBytes(compile(t, `
class HostModel
  @calls = 0
  @hooks = []
  def self.after_commit(sym)
    @hooks << sym
  end
  def self.trigger_commit
    inst = new
    @hooks.each { |h| inst.send(h) }
  end
  def self.find_by_host(host)
    @calls += 1
    "row:#{host}:#{@calls}"
  end
  def self.calls = @calls
end
`, true))
	if err != nil {
		t.Fatal(err)
	}

	if err := mrb.IbisWrapClassMethodCache("HostModel", "find_by_host", time.Minute, "after_commit"); err != nil {
		t.Fatal(err)
	}

	v, err := mrb.LoadIrepBytes(compile(t, `
a = HostModel.find_by_host("example.test")
b = HostModel.find_by_host(" EXAMPLE.TEST ")
c = HostModel.calls
HostModel.trigger_commit
d = HostModel.find_by_host("example.test")
e = HostModel.calls
[a, b, c, d, e]
`, true))
	if err != nil {
		t.Fatal(err)
	}
	ary := v.Array()
	if ary[0].String() != "row:example.test:1" || ary[1].String() != "row:example.test:1" || ary[2].Int() != 1 {
		t.Fatalf("cache hit failed: %v %v %v", ary[0].String(), ary[1].String(), ary[2].Int())
	}
	if ary[3].String() != "row:example.test:2" || ary[4].Int() != 2 {
		t.Fatalf("after_commit invalidation failed: %v %v", ary[3].String(), ary[4].Int())
	}
}

func TestIbisZeroArgAndFastI18n(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	_, err := mrb.LoadIrepBytes(compile(t, `
class DefaultModel
  @calls = 0
  def self.default
    @calls += 1
    "def:#{@calls}"
  end
  def self.calls = @calls
end

module I18n
  @locale = :en
  @calls = 0
  def self.locale = @locale
  def self.locale=(l); @locale = l; end
  def self.calls = @calls
  def self.reload!
    @calls = 0
  end
  def self.translate(key, **opts)
    @calls += 1
    if opts[:name]
      "hi #{opts[:name]}"
    elsif opts[:default]
      "#{@locale}:#{key}:#{opts[:default]}"
    else
      "#{@locale}:#{key}"
    end
  end
  class << self
    alias t translate
  end
end
`, true))
	if err != nil {
		t.Fatal(err)
	}

	if err := mrb.IbisWrapZeroArgClassMethodCache("DefaultModel", "default", time.Minute, ""); err != nil {
		t.Fatal(err)
	}
	if err := mrb.IbisInstallFastI18n(time.Minute); err != nil {
		t.Fatal(err)
	}

	v, err := mrb.LoadIrepBytes(compile(t, `
d1 = DefaultModel.default
d2 = DefaultModel.default
dc = DefaultModel.calls

t1 = I18n.t(:hello)
t2 = I18n.t(:hello)
t3 = I18n.t(:privacy, default: "Privacy")
t4 = I18n.t(:privacy, default: "Privacy")
t3b = I18n.t(:email, default: [:fallback_sym, "Fallback"])
t4b = I18n.t(:email, default: [:fallback_sym, "Fallback"])
I18n.locale = :sr
t5 = I18n.t(:hello)
t6 = I18n.t(:greet, name: "Ana")
c1 = I18n.calls
I18n.reload!
t7 = I18n.t(:hello)
[d1, d2, dc, t1, t2, t3, t4, t5, t6, c1, t7, t3b, t4b]
`, true))
	if err != nil {
		t.Fatal(err)
	}
	ary := v.Array()
	if ary[0].String() != "def:1" || ary[1].String() != "def:1" || ary[2].Int() != 1 {
		t.Fatalf("0-arg cache failed: %v %v %v", ary[0].String(), ary[1].String(), ary[2].Int())
	}
	if ary[3].String() != "en:hello" || ary[4].String() != "en:hello" ||
		ary[5].String() != "en:privacy:Privacy" || ary[6].String() != "en:privacy:Privacy" ||
		ary[7].String() != "sr:hello" || ary[8].String() != "hi Ana" ||
		ary[9].Int() != 5 || ary[10].String() != "sr:hello" ||
		ary[11].String() != ary[12].String() {
		t.Fatalf("fast i18n mismatch: %q %q %q %q %q %q %d %q %q %q",
			ary[3].String(), ary[4].String(), ary[5].String(), ary[6].String(),
			ary[7].String(), ary[8].String(), ary[9].Int(), ary[10].String(),
			ary[11].String(), ary[12].String())
	}
}

// IbisDefineAttributeMethods defines attribute methods on the concrete
// models in descendants order, skipping abstract ones, past a model that
// raises.
func TestIbisDefineAttributeMethods(t *testing.T) {
	bin := compile(t, `
$log = []
module ActiveRecord
  class Base
    def self.descendants = [Abs, B, Bad, A]
    def self.abstract_class? = false
    def self.define_attribute_methods = $log << name
  end
end
class Abs < ActiveRecord::Base; def self.abstract_class? = true; end
class A < ActiveRecord::Base; end
class Bad < ActiveRecord::Base; def self.define_attribute_methods = raise("db down"); end
class B < ActiveRecord::Base; end
`, true)
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}
	if err := IbisDefineAttributeMethods(mrb); err != nil {
		t.Fatal(err)
	}
	got, err := mrb.Inspect(mrb.GVGet(mrb.Intern("$log")))
	if err != nil || got != `["A", "B"]` {
		t.Fatalf("defined on %s", got)
	}
}

// A boot hook's garbage does not stay in the arena, where it would live and
// be walked by every collection of the process.
func TestIbisBootHookLeavesNoArena(t *testing.T) {
	ibisHooksMu.Lock()
	saved := ibisHooks
	ibisHooks = nil
	ibisHooksMu.Unlock()
	defer func() {
		ibisHooksMu.Lock()
		ibisHooks = saved
		ibisHooksMu.Unlock()
	}()
	mrb := Open()
	defer mrb.Close()
	RegisterIbisBootHook("garbage", func(m *MrbState) error {
		for range 5000 {
			if _, err := m.Funcall(m.StringValue("x"), "+", m.StringValue("y")); err != nil {
				return err
			}
		}
		return nil
	})
	before := len(mrb.gcArena)
	if err := mrb.RunIbisBootHooks(); err != nil {
		t.Fatal(err)
	}
	if n := len(mrb.gcArena); n != before {
		t.Errorf("%d values left in the arena, %d before", n, before)
	}
}
