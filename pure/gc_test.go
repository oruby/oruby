package pure

import (
	"reflect"
	"testing"
	"unsafe"
)

func TestFullGCReclaimsAndPreserves(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	pinned := mrb.StrNew("pinned")
	mrb.GCRegister(pinned)

	before := mrb.gcLive
	for i := 0; i < 500; i++ {
		_ = mrb.StrNew("garbage")
	}
	if mrb.gcLive < before+500 {
		t.Fatalf("expected at least %d live objects, got %d", before+500, mrb.gcLive)
	}

	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	if mrb.gcLive > before+5 {
		t.Fatalf("FullGC did not reclaim garbage: before=%d after=%d", before, mrb.gcLive)
	}
	if len(mrb.gcFree) == 0 {
		t.Fatal("expected freed handle slots in gcFree")
	}
	if pinned.String() != "pinned" {
		t.Fatalf("pinned string corrupted: %q", pinned.String())
	}
	mrb.GCUnregister(pinned)

	// Reusing freed slots works and closures/procEnv stay intact across GC.
	bin := compile(t, `
		closures = []
		i = 0
		while i < 200
			x = "val-#{i}"
			closures << proc { x }
			GC.start if i == 100
			i += 1
		end
		closures.map { |c| c.call }.last
	`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("LoadIrepBytes failed: %v", err)
	}
	if v.String() != "val-199" {
		t.Fatalf("closure result = %q, want %q", v.String(), "val-199")
	}
}

func TestFullGCTracesRDataReflect(t *testing.T) {
	type customBox struct {
		single Value
		list   []Value
		m      map[string]Value
	}
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	cls := mrb.DefineClass("CustomGCBox", mrb.ObjectClass())
	MrbSetInstanceTT(cls, MrbTTCData)

	s1 := mrb.StrNew("keep-single")
	s2 := mrb.StrNew("keep-list")
	s3 := mrb.StrNew("keep-map")
	box := &customBox{
		single: s1,
		list:   []Value{s2},
		m:      map[string]Value{"k": s3},
	}
	obj := mrb.DataWrapInterface(cls, box).Value()
	mrb.GCRegister(obj)

	for i := 0; i < 200; i++ {
		_ = mrb.StrNew("trash")
	}
	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	if s1.String() != "keep-single" || s2.String() != "keep-list" || s3.String() != "keep-map" {
		t.Fatalf("RData children swept: %q %q %q", s1.String(), s2.String(), s3.String())
	}
	mrb.GCUnregister(obj)
}

func TestFullGCPurgesWeakFstrings(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	bin := compile(t, `
def make_interned
  ("dyn_" + "abc").-@
end
make_interned
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil || v.String() != "dyn_abc" {
		t.Fatalf("initial intern = (%v, %v)", v, err)
	}

	// Drop all references and sweep: weakFstrings must be purged.
	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	// Allocate 500 arrays to reuse freed handle IDs.
	for i := 0; i < 500; i++ {
		_ = mrb.AryNew()
	}

	v2, err := mrb.Funcall(mrb.TopSelf(), "make_interned")
	if err != nil || v2.Type() != MrbTTString || v2.String() != "dyn_abc" {
		t.Fatalf("post-GC intern = (%v, type=%v, %v), want dyn_abc", v2, v2.Type(), err)
	}
}

func TestFullGCCompactsTrailingObjs(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	for i := 0; i < 5000; i++ {
		_ = mrb.StrNew("temp")
	}
	beforeLen := len(mrb.objs)
	mrb.GCArenaRestore(ai)
	mrb.FullGC()
	if len(mrb.objs) >= beforeLen {
		t.Fatalf("expected mrb.objs to compact after FullGC: before=%d after=%d", beforeLen, len(mrb.objs))
	}
	// Verify subsequent allocations and GC work cleanly after compaction.
	s := mrb.StrNew("after")
	mrb.GCRegister(s)
	mrb.FullGC()
	if s.String() != "after" {
		t.Fatalf("got %q, want after", s.String())
	}
	mrb.GCUnregister(s)
}

func TestLoopTriggersFullGCAndBoundsArena(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"times", `200_000.times { x = []; x }`},
		{"while", `i = 0; while i < 200_000; x = []; i += 1; end`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mrb := Open()
			defer mrb.Close()
			bin := compile(t, tc.src, false)
			if _, err := mrb.LoadIrepBytes(bin); err != nil {
				t.Fatalf("LoadIrepBytes failed: %v", err)
			}
			if mrb.gcMajor == 0 {
				t.Fatalf("expected FullGC to run during %s loop, got gcMajor=0", tc.name)
			}
			if mrb.gcLive >= 150_000 {
				t.Fatalf("expected gcLive bounded well below 200k, got %d", mrb.gcLive)
			}
			if len(mrb.gcArena) >= 1000 {
				t.Fatalf("expected gcArena bounded, got %d", len(mrb.gcArena))
			}
		})
	}
}

func TestFullGCRecyclesAndGCStartDrops(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	cls := mrb.DefineClass("Obj2PoolTest", mrb.ObjectClass())
	ai := mrb.GCArenaSave()
	for i := 0; i < 16; i++ {
		_ = mrb.StrNew("recycled")
		_ = mrb.HashNew()
		_ = mrb.newObject(cls, 2)
	}
	sentinel := mrb.newObject(cls, 2)
	mrb.GCRegister(sentinel)
	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	if len(mrb.freeStrs) < 16 {
		t.Fatalf("expected freeStrs >= 16 after FullGC, got %d", len(mrb.freeStrs))
	}
	if len(mrb.freeHashes) < 16 {
		t.Fatalf("expected freeHashes >= 16 after FullGC, got %d", len(mrb.freeHashes))
	}
	if len(mrb.objFree) < 16 {
		t.Fatalf("expected objFree >= 16 after FullGC, got %d", len(mrb.objFree))
	}
	mrb.GCUnregister(sentinel)

	bin := compile(t, `GC.start`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatalf("GC.start failed: %v", err)
	}
	if len(mrb.freeStrs) != 0 || len(mrb.freeHashes) != 0 {
		t.Fatalf("expected GC.start to drop free pools, got strs=%d hashes=%d",
			len(mrb.freeStrs), len(mrb.freeHashes))
	}
}

func TestStrCatFixnumFastPath(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
a = [0, 42, -98765, (1 << 62) - 1, -(1 << 62)].map { |i| "v#{i}" }
a
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("interpolation failed: %v", err)
	}
	want := []string{"v0", "v42", "v-98765", "v4611686018427387903", "v-4611686018427387904"}
	got := v.Array()
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].String() != w {
			t.Fatalf("got[%d] = %q, want %q", i, got[i].String(), w)
		}
	}

	// Monkey-patch Integer#to_s and verify fallback is taken.
	bin2 := compile(t, `
class Integer
  alias __orig_to_s to_s
  def to_s(base = 10)
    "(#{__orig_to_s(base)})"
  end
end
"v#{42}"
`, false)
	v2, err := mrb.LoadIrepBytes(bin2)
	if err != nil {
		t.Fatalf("monkey-patched interpolation failed: %v", err)
	}
	if v2.String() != "v(42)" {
		t.Fatalf("got %q, want %q", v2.String(), "v(42)")
	}
}

func TestRObjectSlabNoScanAndLayout(t *testing.T) {
	if sz := unsafe.Sizeof(RObject{}); sz != 64 {
		t.Fatalf("sizeof(RObject) = %d, want 64", sz)
	}
	var checkNoPtr func(rt reflect.Type, path string)
	checkNoPtr = func(rt reflect.Type, path string) {
		switch rt.Kind() {
		case reflect.Ptr, reflect.UnsafePointer, reflect.Slice, reflect.Map, reflect.Func, reflect.Interface, reflect.Chan, reflect.String:
			t.Fatalf("RObject contains Go pointer at %s (%v)", path, rt)
		case reflect.Array:
			checkNoPtr(rt.Elem(), path+"[]")
		case reflect.Struct:
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				checkNoPtr(f.Type, path+"."+f.Name)
			}
		}
	}
	checkNoPtr(reflect.TypeOf(RObject{}), "RObject")

	mrb := Open()
	defer mrb.Close()
	bin := compile(t, `
class Box
  def initialize(n)
    n.times { |i| instance_variable_set(:"@v#{i}", "val-#{i}") }
  end
  def vals(n)
    n.times.map { |i| instance_variable_get(:"@v#{i}") }
  end
end
out = []
[0, 2, 4, 5, 10].each do |n|
  b = Box.new(n)
  id0 = b.object_id
  d = b.dup
  GC.start
  raise "id mismatch" unless b.object_id == id0
  raise "vals mismatch #{n}" unless b.vals(n) == d.vals(n)
  if n > 0
    b.remove_instance_variable(:@v0)
    raise "remove failed" if b.instance_variable_defined?(:@v0)
  end
  out << [n, d.vals(n).size, b.inspect.include?("Box")]
end
wm = ObjectSpace::WeakMap.new
k = Box.new(6)
wm[k] = Box.new(3)
GC.start
out << (wm[k].vals(3) == ["val-0", "val-1", "val-2"])
out
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("RObject slab test failed: %v", err)
	}
	if got := len(v.Array()); got != 6 {
		t.Fatalf("len(out) = %d, want 6", got)
	}
}
