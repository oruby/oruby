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
	tbl.Set(mrb, "ducien.com", s, time.Minute)
	mrb.FullGC()
	got, ok := tbl.Get("ducien.com")
	if !ok || got.String() != "cached-branding" {
		t.Fatalf("after FullGC: ok=%v got=%v", ok, got)
	}
	tbl.Clear(mrb)
	if _, ok := tbl.Get("ducien.com"); ok {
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
a = HostModel.find_by_host("ducien.com")
b = HostModel.find_by_host(" DUCIEN.COM ")
c = HostModel.calls
HostModel.trigger_commit
d = HostModel.find_by_host("ducien.com")
e = HostModel.calls
[a, b, c, d, e]
`, true))
	if err != nil {
		t.Fatal(err)
	}
	ary := v.Array()
	if ary[0].String() != "row:ducien.com:1" || ary[1].String() != "row:ducien.com:1" || ary[2].Int() != 1 {
		t.Fatalf("cache hit failed: %v %v %v", ary[0].String(), ary[1].String(), ary[2].Int())
	}
	if ary[3].String() != "row:ducien.com:2" || ary[4].Int() != 2 {
		t.Fatalf("after_commit invalidation failed: %v %v", ary[3].String(), ary[4].Int())
	}
}
