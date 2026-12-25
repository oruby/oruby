package pure

import (
	"testing"
	"unsafe"
)

// The index of known methods is freed when a server starts; an id asked for
// later is still the one the method has.
func TestSourceMetaIDsAfterDrop(t *testing.T) {
	was := aotLazySrc.active.Load()
	aotLazySrc.active.Store(true)
	defer aotLazySrc.active.Store(was)
	a, b := AotSourceMeta("drop.rb", "a"), AotSourceMeta("drop.rb", "b")
	dropSourceMetaIDs()
	if aotSourceMetas.ids != nil {
		t.Fatal("index kept")
	}
	c := AotSourceMeta("drop.rb", "c")
	if AotSourceMeta("drop.rb", "a") != a || AotSourceMeta("drop.rb", "b") != b || c == a || c == b {
		t.Fatal("ids changed")
	}
	if f := (aotSourceFrame{meta: b, line: 3}).source(); f.file != "drop.rb" || f.label != "b" {
		t.Fatalf("frame %+v", f)
	}
}

// A program has tens of thousands of these.
func TestICExtStaysSmall(t *testing.T) {
	if n := unsafe.Sizeof(aotICExt{}); n > 192 {
		t.Fatalf("aotICExt is %d bytes", n)
	}
}
