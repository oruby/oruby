package pure

import (
	"strconv"
	"testing"
)

func TestCollectAfterRequestThreshold(t *testing.T) {
	for _, tc := range []struct {
		name string
		full int
		want int
	}{
		{"small heap", 131072, 65536},
		{"large heap", 524288, 131072},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mrb := Open()
			defer mrb.Close()
			mrb.BeginNursery()
			mrb.gcThreshold = tc.full
			arena := mrb.GCArenaSave()
			mrb.StrNew("temporary")
			mrb.GCArenaRestore(arena)

			mrb.gcAllocSinceGC = tc.want - 1
			mrb.CollectAfterRequest()
			if mrb.gcAllocSinceGC != tc.want-1 {
				t.Fatal("collected before the request threshold")
			}
			mrb.gcAllocSinceGC++
			mrb.CollectAfterRequest()
			if mrb.gcAllocSinceGC != 0 || len(mrb.objs) != int(mrb.nurseryStart) {
				t.Fatal("expected request collection to reclaim the temporary object")
			}
		})
	}
}

type nurseryReflectBox struct {
	V Value
}

type nurseryCustomBox struct {
	V Value
}

func (b *nurseryCustomBox) gcMark(mark func(Value)) {
	mark(b.V)
}

type nurseryExternalBox struct {
	V Value
}

func (b *nurseryExternalBox) GCMark(mark func(Value)) {
	mark(b.V)
}

func TestNurseryTruncatesAndPreservesEscapes(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
$old_hash = {}
$old_arr = []
class OldHolder
  attr_accessor :x
end
$old_obj = OldHolder.new
`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}

	reflectCls := mrb.DefineClass("NurseryReflectBox", mrb.ObjectClass())
	reflectBox := &nurseryReflectBox{}
	reflectVal := mrb.DataWrapInterface(reflectCls, reflectBox).Value()
	mrb.DefineGlobalConst("OLD_REFLECT", reflectVal)

	customCls := mrb.DefineClass("NurseryCustomBox", mrb.ObjectClass())
	customBox := &nurseryCustomBox{}
	customVal := mrb.DataWrapInterface(customCls, customBox).Value()
	mrb.DefineGlobalConst("OLD_CUSTOM", customVal)

	mrb.BeginNursery()
	baseLen := len(mrb.objs)

	// 1. Non-escaping request allocations must truncate right back to baseLen.
	reqBin := compile(t, `
100.times { |i| "tmp_#{i}".upcase; [i, i + 1, { a: i }] }
`, false)
	for i := 0; i < 10; i++ {
		ai := mrb.GCArenaSave()
		if _, err := mrb.LoadIrepBytes(reqBin); err != nil {
			t.Fatal(err)
		}
		mrb.GCArenaRestore(ai)
		mrb.MinorGC()
	}
	if after10 := len(mrb.objs); after10 >= int(baseLen)+100 {
		t.Fatalf("expected request objects to be reclaimed: base=%d after10=%d", baseLen, after10)
	}
	after10 := len(mrb.objs)
	for i := 0; i < 10; i++ {
		ai := mrb.GCArenaSave()
		if _, err := mrb.LoadIrepBytes(reqBin); err != nil {
			t.Fatal(err)
		}
		mrb.GCArenaRestore(ai)
		mrb.MinorGC()
	}
	if len(mrb.objs) != after10 {
		var types []Type
		for id := after10; id < len(mrb.objs); id++ {
			if mrb.objs[id] != nil {
				types = append(types, mrb.objs[id].tt)
			}
		}
		t.Fatalf("expected objs to stay flat: after10=%d after20=%d types=%v", after10, len(mrb.objs), types)
	}

	// 2. Escaping allocations into old Hash, Array, Object ivar, RData, and fstrings must survive MinorGC and FullGC.
	escBin := compile(t, `
$old_hash[:k] = "escaped_hash_val"
$old_arr << ["escaped_arr_val"]
$old_obj.x = "escaped_obj_val"
("escaped_fstr_" + "1").-@
`, false)
	ai := mrb.GCArenaSave()
	if _, err := mrb.LoadIrepBytes(escBin); err != nil {
		t.Fatal(err)
	}
	reflectBox.V = mrb.StrNew("escaped_reflect_val")
	customBox.V = mrb.StrNew("escaped_custom_val")
	mrb.GCArenaRestore(ai)
	mrb.MinorGC()

	// Allocate more garbage and run MinorGC + FullGC to verify survivors stay intact.
	ai2 := mrb.GCArenaSave()
	if _, err := mrb.LoadIrepBytes(reqBin); err != nil {
		t.Fatal(err)
	}
	mrb.GCArenaRestore(ai2)
	mrb.MinorGC()
	mrb.FullGC()

	checkBin := compile(t, `p1 = $old_hash[:k]; p2 = $old_arr[0]; p3 = p2[0]; p4 = $old_obj.x; [p1, p3, p4]`, false)
	v, err := mrb.LoadIrepBytes(checkBin)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.inspectString(v); got != `["escaped_hash_val", "escaped_arr_val", "escaped_obj_val"]` {
		t.Fatalf("escaped values corrupted: %s", got)
	}
	if reflectBox.V.String() != "escaped_reflect_val" {
		t.Fatalf("reflectBox.V = %q", reflectBox.V.String())
	}
	if customBox.V.String() != "escaped_custom_val" {
		t.Fatalf("customBox.V = %q", customBox.V.String())
	}
}

func TestNurserySoundnessRegressions(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	boot := compile(t, `
$old_str = +"old_str"
$old_h = {}
$old_a = []
$old_h_def = {}
$old_h_proc = {}
$old_a_rep = []
class OldDynClass
end
OLD_CONST = "old_const_root"
def lookup_new_const
  NEW_CONST
end
`, false)
	if _, err := mrb.LoadIrepBytes(boot); err != nil {
		t.Fatal(err)
	}

	rdataCls := mrb.DefineClass("NurseryIvarData", mrb.ObjectClass())
	rdataVal := mrb.DataWrapInterface(rdataCls, &nurseryCustomBox{}).Value()
	mrb.DefineGlobalConst("OLD_IVAR_DATA", rdataVal)

	mrb.BeginNursery()

	mutate := compile(t, `
Thread.current[:req_key] = "thread_val_" + "1"
Fiber[:fib_key] = "fiber_val_" + "1"
OLD_IVAR_DATA.instance_variable_set(:@tag, "data_ivar_" + "1")
$old_str.instance_variable_set(:@tag, "str_ivar_" + "1")
$old_h.instance_variable_set(:@tag, "hash_ivar_" + "1")
$old_a.instance_variable_set(:@tag, "ary_ivar_" + "1")
OldDynClass.define_method(:dyn_greet) { "hello_" + "dyn" }
NEW_CONST = "new_const_" + "val"
lookup_new_const
$old_a.concat(["cat_" + "1"])
$old_a_rep.replace(["rep_" + "1"])
$old_h_def.default = "def_" + "val"
$old_h_proc.default_proc = proc { |h, k| "proc_#{k}" }
`, false)
	ai := mrb.GCArenaSave()
	if _, err := mrb.LoadIrepBytes(mutate); err != nil {
		t.Fatal(err)
	}
	mrb.GCArenaRestore(ai)
	mrb.MinorGC()

	// Churn nursery allocations and run MinorGC again to ensure nothing live was swept.
	churn := compile(t, `80.times { |i| "churn_#{i}" + "_x"; [i, { k: i }] }`, false)
	for i := 0; i < 3; i++ {
		ai2 := mrb.GCArenaSave()
		if _, err := mrb.LoadIrepBytes(churn); err != nil {
			t.Fatal(err)
		}
		mrb.GCArenaRestore(ai2)
		mrb.MinorGC()
	}

	verify := compile(t, `
[
  Thread.current[:req_key],
  Fiber[:fib_key],
  OLD_IVAR_DATA.instance_variable_get(:@tag),
  $old_str.instance_variable_get(:@tag),
  $old_h.instance_variable_get(:@tag),
  $old_a.instance_variable_get(:@tag),
  OldDynClass.new.dyn_greet,
  lookup_new_const,
  $old_a[0],
  $old_a_rep[0],
  $old_h_def[:missing],
  $old_h_proc[:x],
]
`, false)
	v, err := mrb.LoadIrepBytes(verify)
	if err != nil {
		t.Fatal(err)
	}
	want := `["thread_val_1", "fiber_val_1", "data_ivar_1", "str_ivar_1", "hash_ivar_1", "ary_ivar_1", "hello_dyn", "new_const_val", "cat_1", "rep_1", "def_val", "proc_x"]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestNurseryFreeReuseWithEscapedTail(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	if _, err := mrb.LoadIrepBytes(compile(t, `$escape = []`, false)); err != nil {
		t.Fatal(err)
	}
	mrb.BeginNursery()

	// Allocate garbage first, then one escaping object at the tail so lastLive > start.
	iter0 := compile(t, `100.times { |i| "g_#{i}" + "_x"; [i] }; $escape << ("tail_" + "1")`, false)
	ai := mrb.GCArenaSave()
	if _, err := mrb.LoadIrepBytes(iter0); err != nil {
		t.Fatal(err)
	}
	mrb.GCArenaRestore(ai)
	mrb.MinorGC()
	lenAfterEscape := len(mrb.objs)
	if len(mrb.nurseryFree) == 0 {
		t.Fatalf("expected dead slots before tail survivor to populate nurseryFree")
	}

	// Subsequent iterations must reuse nurseryFree slots so len(mrb.objs) stays flat.
	churn := compile(t, `80.times { |i| "c_#{i}" + "_x"; [i, i + 1] }`, false)
	for i := 0; i < 20; i++ {
		ai2 := mrb.GCArenaSave()
		if _, err := mrb.LoadIrepBytes(churn); err != nil {
			t.Fatal(err)
		}
		mrb.GCArenaRestore(ai2)
		mrb.MinorGC()
	}
	if len(mrb.objs) != lenAfterEscape {
		t.Fatalf("expected len(mrb.objs) to stay flat at %d, got %d", lenAfterEscape, len(mrb.objs))
	}

	v, err := mrb.LoadIrepBytes(compile(t, `$escape[0]`, false))
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "tail_1" {
		t.Fatalf("tail survivor = %q, want tail_1", v.String())
	}
}

func TestNurseryExternalGCMarker(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	cls := mrb.DefineClass("NurseryExternalBox", mrb.ObjectClass())
	box := &nurseryExternalBox{}
	val := mrb.DataWrapInterface(cls, box).Value()
	mrb.DefineGlobalConst("OLD_EXT_BOX", val)

	mrb.BeginNursery()
	if len(mrb.oldDataReflect) != 0 {
		t.Fatalf("expected 0 oldDataReflect entries for GCMarker, got %d", len(mrb.oldDataReflect))
	}

	ai := mrb.GCArenaSave()
	box.V = mrb.StrNew("escaped_ext_val")
	mrb.GCArenaRestore(ai)
	mrb.MinorGC()

	churn := compile(t, `50.times { |i| "x_#{i}" + "_y" }`, false)
	ai2 := mrb.GCArenaSave()
	if _, err := mrb.LoadIrepBytes(churn); err != nil {
		t.Fatal(err)
	}
	mrb.GCArenaRestore(ai2)
	mrb.MinorGC()

	if box.V.String() != "escaped_ext_val" {
		t.Fatalf("box.V = %q, want escaped_ext_val", box.V.String())
	}
}

func TestNurseryEnvWriteBarrierAndCallCache(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	_, err := mrb.LoadIrepBytes(compile(t, `
		def make_cell
			x = nil
			[->(v) { x = v }, -> { x }]
		end
		$setter, $getter = make_cell
		def call_target(obj)
			obj.ping
		end
	`, false))
	if err != nil {
		t.Fatal(err)
	}

	mrb.BeginNursery()

	// Mutate old REnv (via $setter) to hold a young string, then trigger MinorGC.
	_, err = mrb.LoadIrepBytes(compile(t, `
		$setter.call("young_" + "value")
		c = Class.new { def ping; "pong"; end }
		$yobj = c.new
		call_target($yobj)
	`, false))
	if err != nil {
		t.Fatal(err)
	}
	mrb.MinorGC()

	// Churn nursery and verify $getter and call_target($yobj) (with cached young class) still work.
	v, err := mrb.LoadIrepBytes(compile(t, `
		100.times { |i| "churn_#{i}" + "_z" }
		[$getter.call, call_target($yobj)]
	`, false))
	if err != nil {
		t.Fatal(err)
	}
	mrb.MinorGC()

	ary := v.Array()
	if len(ary) != 2 || ary[0].String() != "young_value" || ary[1].String() != "pong" {
		t.Fatalf("got %v, want [young_value pong]", v)
	}
}

func TestNurseryMidVMMinorGC(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	mrb.DefineModuleFunctionV(mrb.KernelModule(), "test_minor_gc", func(mrb *MrbState, self Value) Value {
		mrb.MinorGC()
		return nilValue
	}, ArgsNone())

	mrb.BeginNursery()

	v, err := mrb.LoadIrepBytes(compile(t, `
		def helper(i)
			"item_#{i}"
		end
		out = []
		50.times do |i|
			out << helper(i)
			test_minor_gc if i % 10 == 0
		end
		out.last
	`, false))
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "item_49" {
		t.Fatalf("got %q, want item_49", v.String())
	}
}

func TestNurseryRubyBeginNursery(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	v, err := mrb.LoadIrepBytes(compile(t, `
		GC.begin_nursery
		def make_str(i)
			"s_#{i}"
		end
		out = []
		30.times { |i| out << make_str(i) }
		out.last
	`, false))
	if err != nil {
		t.Fatal(err)
	}
	if mrb.nurseryStart == 0 {
		t.Fatalf("expected nurseryStart != 0 after GC.begin_nursery")
	}
	if v.String() != "s_29" {
		t.Fatalf("got %q, want s_29", v.String())
	}
}

func TestNurseryProcEnvLambdaRecycling(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.BeginNursery()

	v, err := mrb.LoadIrepBytes(compile(t, `
		def make_pair(&b)
			[b, lambda(&b)]
		end
		kept = nil
		200.times do |i|
			x = i * 2
			pair = make_pair { |y| x + y }
			kept = pair if i == 199
		end
		GC.start
		kept[0].call(1) + kept[1].call(2)
	`, false))
	if err != nil {
		t.Fatal(err)
	}
	// 199*2 + 1 + 199*2 + 2 = 399 + 400 = 799
	if !v.IsInt() || v.Int() != 799 {
		t.Fatalf("got %v, want 799", v)
	}
}

func TestNurseryStringAndArrayBufferRecycling(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.BeginNursery()

	// Create temporary mutable strings and arrays, let them die, and verify
	// recycled buffers neither alias live CoW strings nor corrupt live arrays.
	liveFrozen := mrb.StrNewFrozen("hello_cow_source")
	liveCow := mrb.Call(liveFrozen, "+@")
	liveDup := mrb.Call(liveCow, "dup")
	liveAry := mrb.AryNewFromValues(mrb.StrNew("keep_me"))
	mrb.SetGV("$keep_cow", liveCow)
	mrb.SetGV("$keep_dup", liveDup)
	mrb.SetGV("$keep_ary", liveAry)

	for i := 0; i < 64; i++ {
		s := mrb.StrNew("temporary_buffer_payload_0123456789")
		_ = mrb.Call(s, "<<", mrb.StrNew("_more"))
		a := mrb.AryNewCapa(8)
		mrb.AryPush(a, s)
	}
	mrb.MinorGC()

	// Allocate fresh strings and arrays that reuse recycled buffers.
	s2 := mrb.StrNew("fresh_payload")
	a2 := mrb.AryNewCapa(4)
	mrb.AryPush(a2, s2)
	if string(s2.str().bytes()) != "fresh_payload" {
		t.Fatalf("recycled string got %q", string(s2.str().bytes()))
	}
	if string(mrb.GetGV("$keep_cow").str().bytes()) != "hello_cow_source" ||
		string(mrb.GetGV("$keep_dup").str().bytes()) != "hello_cow_source" {
		t.Fatalf("live CoW string corrupted")
	}
	if string(mrb.AryEntry(mrb.GetGV("$keep_ary"), 0).str().bytes()) != "keep_me" {
		t.Fatalf("live array corrupted")
	}
}

// Objects of 5 to 8 instance variables are recycled as the smaller ones: a
// reused one starts empty, also when its last user had outgrown it.
func TestNurseryRecyclesEightSlotObjects(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	cls := mrb.DefineClass("EightSlots", mrb.ObjectClass())
	syms := make([]MrbSym, 10)
	for i := range syms {
		syms[i] = mrb.Intern("@v" + string(rune('a'+i)))
	}
	mrb.BeginNursery()
	keep := mrb.newObject(cls, 8)
	mrb.SetGV("$keep_eight", keep)
	mrb.IVSet(keep, syms[0], IntValue(7))
	ai := mrb.GCArenaSave()
	for _, n := range []int{6, 10} {
		o := mrb.newObject(cls, 8)
		for i := 0; i < n; i++ {
			mrb.IVSet(o, syms[i], IntValue(int64(i)))
		}
	}
	mrb.GCArenaRestore(ai)
	mrb.MinorGC()
	if mrb.objLen != mrb.objNurseryStart+1 {
		t.Fatalf("objLen = %d, want compacted to objNurseryStart+1 = %d", mrb.objLen, mrb.objNurseryStart+1)
	}
	if n := len(mrb.objIVExtFree); n != 2 {
		t.Fatalf("%d overflow buffers kept for reuse, want 2", n)
	}
	for range 2 {
		o := mrb.newObject(cls, 8)
		for _, s := range syms {
			if v := mrb.IVGet(o, s); !v.IsNil() {
				t.Fatalf("a reused object has %s = %v", mrb.Name(s), v.Int())
			}
		}
	}
	if len(mrb.objIVExtFree) != 0 {
		t.Fatal("dead overflow buffers were not reused")
	}
	if v := mrb.IVGet(keep, syms[0]); v.Int() != 7 {
		t.Fatal("a live object changed")
	}
}

// Many objects that survive several minor collections in a row become old
// ones; the next time it takes twice as many collections, and fewer objects
// than that stay in the nursery.
func TestNurserySurvivorsPromoted(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.BeginNursery()
	keep := func(name string, n int) {
		ai := mrb.GCArenaSave()
		ary := mrb.AryNew()
		mrb.GVSet(mrb.Intern(name), ary)
		for i := range n {
			mrb.AryPush(ary, mrb.StrNew("kept "+strconv.Itoa(i)))
		}
		mrb.GCArenaRestore(ai)
	}
	collections := func(limit int) int {
		major := mrb.gcMajor
		for i := 1; i <= limit; i++ {
			ai := mrb.GCArenaSave()
			for range 100 {
				mrb.StrNew("garbage")
			}
			mrb.GCArenaRestore(ai)
			mrb.MinorGC()
			if mrb.gcMajor != major {
				return i
			}
		}
		return 0
	}
	keep("$few", nurseryPromoteLive/2)
	if n := collections(3 * nurseryPromoteAfter); n != 0 {
		t.Fatalf("a few survivors were promoted after %d collections", n)
	}
	keep("$many", nurseryPromoteLive)
	if n := collections(100); n != nurseryPromoteAfter {
		t.Fatalf("promoted after %d collections, want %d", n, nurseryPromoteAfter)
	}
	if v := mrb.GVGet(mrb.Intern("$many")); mrb.isNurseryVal(v) || mrb.isNurseryVal(v.ary().slice()[0]) {
		t.Fatal("a survivor is still in the nursery")
	}
	// an old object keeps a new one alive
	young := mrb.StrNew("young")
	mrb.AryPush(mrb.GVGet(mrb.Intern("$many")), young)
	keep("$more", nurseryPromoteLive)
	if n := collections(100); n != 2*nurseryPromoteAfter {
		t.Fatalf("promoted again after %d collections, want %d", n, 2*nurseryPromoteAfter)
	}
	for name, n := range map[string]int{"$few": nurseryPromoteLive / 2, "$many": nurseryPromoteLive + 1, "$more": nurseryPromoteLive} {
		a := mrb.GVGet(mrb.Intern(name)).ary().slice()
		if len(a) != n {
			t.Fatalf("%s has %d elements, want %d", name, len(a), n)
		}
		for i, v := range a {
			if want := "kept " + strconv.Itoa(i); v.String() != want && (i != nurseryPromoteLive || v.String() != "young") {
				t.Fatalf("%s[%d] = %q, want %q", name, i, v.String(), want)
			}
		}
	}
}

// An old Hash given an old, unfrozen String key keeps a young copy of it: the
// copy needs the write barrier, not the key it was made from.
// (Without the tag gc_verify it passes with or without the write barrier.)
func TestNurseryKeepsCopiedHashKeys(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(compile(t, `
$key = "a key kept by the program".dup
$strs, $mixed, $wide, $set = {}, {1 => 1, nil => 2}, {}, {}.compare_by_identity
20.times { |i| $wide["k#{i}"] = i }
`, false)); err != nil {
		t.Fatal(err)
	}
	mrb.BeginNursery()
	use := compile(t, `
$strs[$key] = 1
$mixed[$key] = 1
$wide.store($key, 1)
$set[$key] = 1
50.times { |i| "junk #{i} that is long enough" }
`, false)
	junk := compile(t, `200.times { |i| ["other #{i} string, also long", i.to_s * 9] }`, false)
	check := compile(t, `
$ok = [$strs, $mixed, $wide, $set].all? { |h| h.keys.last == "a key kept by the program" && h[$key] == 1 }
$strs.clear; $mixed.delete($key); $wide.delete($key); $set.clear
`, false)
	for i := 0; i < 5; i++ {
		for _, bin := range [][]byte{use, junk, check} {
			ai := mrb.GCArenaSave()
			if _, err := mrb.LoadIrepBytes(bin); err != nil {
				t.Fatal(err)
			}
			mrb.GCArenaRestore(ai)
			mrb.MinorGC()
		}
		if ok := mrb.GVGet(mrb.Intern("$ok")); !ok.Bool() {
			t.Fatalf("round %d: a hash lost the copy of its key", i)
		}
	}
}
