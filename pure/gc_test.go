package pure

import (
	"fmt"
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
		_ = mrb.RangeNew(IntValue(0), IntValue(1), false)
		_ = mrb.HashNew()
		_ = mrb.AryNew()
		_ = mrb.StrNew("temp")
	}
	beforeLen := len(mrb.objs)
	beforeHashLen := mrb.hashLen
	beforeAryLen := mrb.aryLen
	beforeStrLen := mrb.strLen
	mrb.GCArenaRestore(ai)
	mrb.FullGC()
	if len(mrb.objs) >= beforeLen {
		t.Fatalf("expected mrb.objs to compact after FullGC: before=%d after=%d", beforeLen, len(mrb.objs))
	}
	if mrb.hashLen >= beforeHashLen {
		t.Fatalf("expected mrb.hashLen to compact after FullGC: before=%d after=%d", beforeHashLen, mrb.hashLen)
	}
	if mrb.aryLen >= beforeAryLen {
		t.Fatalf("expected mrb.aryLen to compact after FullGC: before=%d after=%d", beforeAryLen, mrb.aryLen)
	}
	if mrb.strLen >= beforeStrLen {
		t.Fatalf("expected mrb.strLen to compact after FullGC: before=%d after=%d", beforeStrLen, mrb.strLen)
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
		_ = mrb.StrNew("recycled-string-longer-than-32-bytes!!")
		_ = mrb.HashNewCapa(8)
		_ = mrb.newObject(cls, 2)
	}
	sentinel := mrb.newObject(cls, 2)
	strSentinel := mrb.StrNew("live-sentinel-string")
	hashSentinel := mrb.HashNew()
	mrb.GCRegister(sentinel)
	mrb.GCRegister(strSentinel)
	mrb.GCRegister(hashSentinel)
	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	if len(mrb.freeStrBufs) < 16 {
		t.Fatalf("expected freeStrBufs >= 16 after FullGC, got %d", len(mrb.freeStrBufs))
	}
	if len(mrb.freeEnts[0]) < 16 {
		t.Fatalf("expected freeEnts[0] >= 16 after FullGC, got %d", len(mrb.freeEnts[0]))
	}
	if len(mrb.hashFree) < 16 {
		t.Fatalf("expected hashFree >= 16 after FullGC, got %d", len(mrb.hashFree))
	}
	if len(mrb.objFree) < 16 {
		t.Fatalf("expected objFree >= 16 after FullGC, got %d", len(mrb.objFree))
	}
	if len(mrb.strFree) < 16 {
		t.Fatalf("expected strFree >= 16 after FullGC, got %d", len(mrb.strFree))
	}
	mrb.GCUnregister(sentinel)
	mrb.GCUnregister(strSentinel)
	mrb.GCUnregister(hashSentinel)

	bin := compile(t, `GC.start`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatalf("GC.start failed: %v", err)
	}
	if len(mrb.freeStrBufs) != 0 || len(mrb.freeEnts[0]) != 0 {
		t.Fatalf("expected GC.start to drop free pools, got strBufs=%d freeEnts[0]=%d",
			len(mrb.freeStrBufs), len(mrb.freeEnts[0]))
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

func TestRStringSlabNoScanAndLayout(t *testing.T) {
	if sz := unsafe.Sizeof(RString{}); sz != 64 {
		t.Fatalf("sizeof(RString) = %d, want 64", sz)
	}
	var checkNoPtr func(rt reflect.Type, path string)
	checkNoPtr = func(rt reflect.Type, path string) {
		switch rt.Kind() {
		case reflect.Ptr, reflect.UnsafePointer, reflect.Slice, reflect.Map, reflect.Func, reflect.Interface, reflect.Chan, reflect.String:
			t.Fatalf("RString contains Go pointer at %s (%v)", path, rt)
		case reflect.Array:
			checkNoPtr(rt.Elem(), path+"[]")
		case reflect.Struct:
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				checkNoPtr(f.Type, path+"."+f.Name)
			}
		}
	}
	checkNoPtr(reflect.TypeOf(RString{}), "RString")

	mrb := Open()
	defer mrb.Close()

	// SSO (0..32), overflow (33+), shrink back to inline.
	sEmpty := mrb.StrNew("")
	if sEmpty.str().bufIdx != 0 || sEmpty.Len() != 0 {
		t.Fatalf("empty string should be inline")
	}
	s32 := mrb.StrNew("0123456789abcdef0123456789abcdef")
	if s32.str().bufIdx != 0 || s32.Len() != 32 {
		t.Fatalf("32-byte string should be inline, got bufIdx=%d len=%d", s32.str().bufIdx, s32.Len())
	}
	mrb.StrCatCstr(s32, "!")
	if s32.str().bufIdx == 0 || s32.Len() != 33 || s32.String() != "0123456789abcdef0123456789abcdef!" {
		t.Fatalf("33-byte string should overflow, got bufIdx=%d len=%d val=%q", s32.str().bufIdx, s32.Len(), s32.String())
	}
	mrb.strSetCopy(mrb.str(s32), []byte("short"))
	if s32.str().bufIdx != 0 || s32.String() != "short" {
		t.Fatalf("shrunk string should return inline, got bufIdx=%d val=%q", s32.str().bufIdx, s32.String())
	}

	// StrSnapshot immutability for inline & overflow, even after GC & slot reuse.
	ai := mrb.GCArenaSave()
	inlineSrc := mrb.StrNew("inline-snapshot")
	snapInline, ok := StrSnapshot(inlineSrc)
	if !ok || snapInline != "inline-snapshot" {
		t.Fatalf("StrSnapshot inline failed: %q %v", snapInline, ok)
	}
	mrb.strSetCopyString(mrb.str(inlineSrc), "mutated-inline!")
	mrb.GCArenaRestore(ai)
	mrb.FullGC()
	for i := 0; i < 64; i++ {
		_ = mrb.StrNew("overwrite-slab-slot-contents!!!!")
	}
	if snapInline != "inline-snapshot" {
		t.Fatalf("inline snapshot corrupted: %q", snapInline)
	}

	ai = mrb.GCArenaSave()
	overSrc := mrb.StrNew("overflow-snapshot-payload-longer-than-32-bytes!!")
	snapOver, ok := StrSnapshot(overSrc)
	if !ok || snapOver != "overflow-snapshot-payload-longer-than-32-bytes!!" {
		t.Fatalf("StrSnapshot overflow failed: %q %v", snapOver, ok)
	}
	mrb.strSetCopyString(mrb.str(overSrc), "mutated-overflow-payload-longer-than-32-bytes!!!")
	mrb.GCArenaRestore(ai)
	mrb.FullGC()
	for i := 0; i < 64; i++ {
		_ = mrb.StrNew("overwrite-overflow-buffer-longer-than-32-bytes!!")
	}
	if snapOver != "overflow-snapshot-payload-longer-than-32-bytes!!" {
		t.Fatalf("overflow snapshot corrupted: %q", snapOver)
	}

	// COW StrByteSubseq (>= 256B), weakFstrings, WeakMap, generic IV on old String across MinorGC, subclass.
	mrb.BeginNursery()
	bin := compile(t, `
class MyStr < String; end
long = "a" * 300 + "tail"
sub = long.byteslice(1, 299)
long.setbyte(1, "X".ord)
raise "cow broken" unless sub.getbyte(0) == "a".ord && long.getbyte(1) == "X".ord

wm = ObjectSpace::WeakMap.new
wk = +"weak-key-str"
wv = +"weak-val-str"
wm[wk] = wv
GC.start
raise "weakmap lost live" unless wm[wk] == "weak-val-str"

old_s = +"old-string-with-iv"
old_s.instance_variable_set(:@tag, "init")
GC.start
10.times { |i| -"dyn_weak_#{i}" }
old_s.instance_variable_set(:@tag, +"nursery-#{123}")
GC.start
raise "old str iv lost" unless old_s.instance_variable_get(:@tag) == "nursery-123"

ms = MyStr.new("hello")
raise "subclass broken" unless ms.is_a?(MyStr) && ms.upcase == "HELLO"
ms
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("RString slab Ruby test failed: %v", err)
	}
	if v.String() != "hello" {
		t.Fatalf("got %q, want %q", v.String(), "hello")
	}
}

func TestInlineIterBreakAndReturn(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
def ary_break(arr)
  hits = []
  res = arr.each do |x|
    hits << x
    break x * 10 if x == 2
  end
  [res, hits]
end

def ary_break_nil(arr)
  arr.each { |x| break if x == 1 }
end

def ary_next(arr)
  out = []
  arr.each do |x|
    next if x == 2
    out << x
  end
  out
end

def ary_ret(arr)
  arr.each do |x|
    return x + 100 if x == 2
  end
  -1
end

def ary_ensure(arr)
  log = []
  res = arr.each do |x|
    begin
      log << x
      break :stopped if x == 2
    ensure
      log << -x
    end
  end
  [res, log]
end

def times_break(n)
  hits = []
  res = n.times do |i|
    hits << i
    break i + 50 if i == 2
  end
  [res, hits]
end

5.times do |iter|
  raise "ary_break #{iter}" unless ary_break([1, 2, 3]) == [20, [1, 2]]
  raise "ary_break_nil #{iter}" unless ary_break_nil([1, 2, 3]).nil?
  raise "ary_next #{iter}" unless ary_next([1, 2, 3]) == [1, 3]
  raise "ary_ret #{iter}" unless ary_ret([1, 2, 3]) == 102
  raise "ary_ensure #{iter}" unless ary_ensure([1, 2, 3]) == [:stopped, [1, -1, 2, -2]]
  raise "times_break #{iter}" unless times_break(5) == [52, [0, 1, 2]]
end
:ok
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("inline iter break test failed: %v", err)
	}
	if v != SymbolValue(mrb.Intern("ok")) {
		t.Fatalf("got %v, want :ok", v)
	}
}

func TestFramelessGetArgsFirstZeroArgs(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	mrb.DefineMethodV(mrb.ObjectClass(), "probe_opt", func(mrb *MrbState, self Value) Value {
		return mrb.GetArgsFirst()
	}, ArgsOpt(1))

	bin := compile(t, `
def wrap(a, b)
  probe_opt
end
5.times do |i|
  got = wrap("caller_arg", 123)
  raise "iter #{i}: got #{got.inspect}, want nil" unless got.nil?
end
:ok
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("TestFramelessGetArgsFirstZeroArgs failed: %v", err)
	}
	if v != SymbolValue(mrb.Intern("ok")) {
		t.Fatalf("got %v, want :ok", v)
	}
}

func TestRArraySlabNoScanAndLayout(t *testing.T) {
	if sz := unsafe.Sizeof(RArray{}); sz != 64 {
		t.Fatalf("sizeof(RArray) = %d, want 64", sz)
	}
	var checkNoPtr func(rt reflect.Type, path string)
	checkNoPtr = func(rt reflect.Type, path string) {
		switch rt.Kind() {
		case reflect.Ptr, reflect.UnsafePointer, reflect.Slice, reflect.Map, reflect.Func, reflect.Interface, reflect.Chan, reflect.String:
			t.Fatalf("RArray contains Go pointer at %s (%v)", path, rt)
		case reflect.Array:
			checkNoPtr(rt.Elem(), path+"[]")
		case reflect.Struct:
			for i := 0; i < rt.NumField(); i++ {
				f := rt.Field(i)
				checkNoPtr(f.Type, path+"."+f.Name)
			}
		}
	}
	checkNoPtr(reflect.TypeOf(RArray{}), "RArray")

	mrb := Open()
	defer mrb.Close()

	// Inline SBO (0..4), overflow (5+), shrink back to inline.
	a := mrb.AryNew()
	if a.ary().bufIdx != 0 || a.Len() != 0 {
		t.Fatalf("empty array should be inline")
	}
	for i := 0; i < 4; i++ {
		mrb.AryPush(a, IntValue(int64(i)))
	}
	if a.ary().bufIdx != 0 || a.Len() != 4 {
		t.Fatalf("4-elem array should be inline, got bufIdx=%d len=%d", a.ary().bufIdx, a.Len())
	}
	mrb.AryPush(a, IntValue(4))
	if a.ary().bufIdx == 0 || a.Len() != 5 {
		t.Fatalf("5-elem array should overflow, got bufIdx=%d len=%d", a.ary().bufIdx, a.Len())
	}
	mrb.arySetCopy(mrb.ary(a), []Value{IntValue(10), IntValue(20)})
	if a.ary().bufIdx != 0 || a.Len() != 2 || a.Array()[1].Int() != 20 {
		t.Fatalf("shrunk array should return inline, got bufIdx=%d len=%d", a.ary().bufIdx, a.Len())
	}

	mrb.BeginNursery()
	bin := compile(t, `
class MyArr < Array; end
a = []
100.times { |i| a.unshift(i) }
raise "unshift len" unless a.length == 100 && a.first == 99 && a.last == 0

old_a = [1, 2]
GC.start
old_a << +"nursery-#{42}"
GC.start
raise "old_a lost nursery elem" unless old_a[2] == "nursery-42"

wm = ObjectSpace::WeakMap.new
wk = [1, 2, 3]
wv = [4, 5, 6]
wm[wk] = wv
GC.start
raise "weakmap lost live array" unless wm[wk] == [4, 5, 6]

ma = MyArr.new([7, 8])
raise "subclass broken" unless ma.is_a?(MyArr) && ma.sum == 15
:ok
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("RArray slab Ruby test failed: %v", err)
	}
	if v != SymbolValue(mrb.Intern("ok")) {
		t.Fatalf("got %v, want :ok", v)
	}
}

func TestRHashSlabNoScanAndLayout(t *testing.T) {
	if sz := unsafe.Sizeof(RHash{}); sz != 128 {
		t.Fatalf("sizeof(RHash) = %d, want 128", sz)
	}
	var checkNoPtr func(typ reflect.Type, path string)
	checkNoPtr = func(typ reflect.Type, path string) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.UnsafePointer, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.Interface, reflect.String:
			t.Fatalf("RHash contains Go pointer field at %s (%s)", path, typ)
		case reflect.Struct:
			for i := 0; i < typ.NumField(); i++ {
				f := typ.Field(i)
				checkNoPtr(f.Type, path+"."+f.Name)
			}
		case reflect.Array:
			checkNoPtr(typ.Elem(), path+"[]")
		}
	}
	checkNoPtr(reflect.TypeOf(RHash{}), "RHash")

	mrb := Open()
	defer mrb.Close()

	// Inline SBO (0..4), overflow (5+), index build, and clear back to inline.
	h := mrb.HashNew()
	if h.hash().entsIdx != 0 || h.hash().ixIdx != 0 || h.hash().size() != 0 {
		t.Fatalf("empty hash should be inline with no index")
	}
	for i := 0; i < hashInlineCap; i++ {
		mrb.HashSet(h, SymbolValue(mrb.Intern(fmt.Sprintf("k%d", i))), IntValue(int64(i)))
	}
	if h.hash().entsIdx != 0 || h.hash().ixIdx != 0 || h.hash().size() != hashInlineCap {
		t.Fatalf("4-entry hash should be inline, got entsIdx=%d ixIdx=%d size=%d", h.hash().entsIdx, h.hash().ixIdx, h.hash().size())
	}
	mrb.HashSet(h, SymbolValue(mrb.Intern("k4")), IntValue(4))
	if h.hash().entsIdx == 0 || h.hash().size() != 5 {
		t.Fatalf("5-entry hash should overflow, got entsIdx=%d size=%d", h.hash().entsIdx, h.hash().size())
	}
	for i := 5; i < hashIndexAt; i++ {
		mrb.HashSet(h, SymbolValue(mrb.Intern(fmt.Sprintf("k%d", i))), IntValue(int64(i)))
	}
	if h.hash().ixIdx == 0 {
		t.Fatalf("%d-entry hash should have an index", hashIndexAt)
	}
	h.hash().clear(mrb)
	if h.hash().entsIdx != 0 || h.hash().ixIdx != 0 || h.hash().size() != 0 || h.hash().elen != 0 {
		t.Fatalf("cleared hash should reset to empty inline")
	}

	mrb.BeginNursery()
	bin := compile(t, `
class MyHash < Hash; end

# Inline and overflow dup
h4 = { a: 1, b: 2, c: 3, d: 4 }
d4 = h4.dup
d4[:e] = 5
raise "dup inline" unless h4.size == 4 && d4.size == 5 && d4[:d] == 4

h10 = {}
10.times { |i| h10[:"k#{i}"] = i }
d10 = h10.dup
d10[:k0] = 99
raise "dup overflow" unless h10[:k0] == 0 && d10[:k0] == 99

# Clear inside each stops iteration safely
seen = []
ch = { a: 1, b: 2, c: 3 }
ch.each { |k, v| seen << k; ch.clear if k == :a }
raise "clear in each: #{seen.inspect}" unless seen == [:a] && ch.empty?

# Default and default_proc survive MinorGC and FullGC
old_h = Hash.new { |hh, k| hh[k] = +"def-#{k}" }
old_h[:x] = +"old"
GC.start
old_h[:y] = +"nursery-val"
old_h[+"nursery-key"] = 777
old_h.default_proc = proc { |hh, k| +"dp-#{k}" }
GC.start
raise "old_h val" unless old_h[:y] == "nursery-val"
raise "old_h key" unless old_h["nursery-key"] == 777
raise "old_h defproc" unless old_h[:missing] == "dp-missing"

old_def = Hash.new(+"dflt")
GC.start
old_def.default = +"new-dflt"
GC.start
raise "old_def" unless old_def[:nope] == "new-dflt"

# Set backed by RHash slabs
s = Set.new([1, 2, 3, 4, 5])
GC.start
raise "set" unless s.include?(3) && s.size == 5

# WeakMap with RHash keys/values
wm = ObjectSpace::WeakMap.new
wk = { k: 1 }
wv = { v: 2 }
wm[wk] = wv
GC.start
raise "weakmap lost live hash" unless wm[wk] == { v: 2 }

# Subclass
mh = MyHash.new
mh[:a] = 42
raise "subclass" unless mh.is_a?(MyHash) && mh[:a] == 42

:ok
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("RHash slab Ruby test failed: %v", err)
	}
	if v != SymbolValue(mrb.Intern("ok")) {
		t.Fatalf("got %v, want :ok", v)
	}
}
