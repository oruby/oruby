package pure

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSharedCacheLRUTTLAndConcurrent(t *testing.T) {
	cacheName := fmt.Sprintf("test-cache-%d", time.Now().UnixNano())
	c := GetSharedCache(cacheName, 3)

	// 1. LRU eviction
	c.Set("k1", []byte("v1"), 0)
	c.Set("k2", []byte("v2"), 0)
	c.Set("k3", []byte("v3"), 0)
	if _, ok := c.Get("k1"); !ok { // touch k1 so k2 becomes LRU
		t.Fatal("expected k1")
	}
	c.Set("k4", []byte("v4"), 0) // should evict k2
	if _, ok := c.Get("k2"); ok {
		t.Fatal("expected k2 to be evicted")
	}
	if _, ok := c.Get("k1"); !ok {
		t.Fatal("expected k1 to survive")
	}

	// 2. TTL expiration
	c.Set("ttl", []byte("ephemeral"), 30*time.Millisecond)
	if v, ok := c.Get("ttl"); !ok || string(v) != "ephemeral" {
		t.Fatalf("expected ttl hit, got %q %v", v, ok)
	}
	time.Sleep(50 * time.Millisecond)
	if _, ok := c.Get("ttl"); ok {
		t.Fatal("expected ttl entry to expire")
	}

	// 3. Concurrent Ruby MrbState workers sharing the cache under -race
	sharedName := fmt.Sprintf("ruby-shared-%d", time.Now().UnixNano())
	const workers = 8
	const iters = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			mrb := Open()
			orubyMod := mrb.ModuleGet("ORuby")
			scCls, _ := mrb.ConstGet(orubyMod, mrb.Intern("SharedCache"))
			sc, err := mrb.Funcall(scCls, "new", mrb.StrNew(sharedName), IntValue(100))
			if err != nil {
				errs <- err
				return
			}
			for i := 0; i < iters; i++ {
				k := mrb.StrNew(fmt.Sprintf("k-%d-%d", id, i%10))
				v := mrb.StrNew(fmt.Sprintf("val-%d-%d", id, i))
				if _, err := mrb.Funcall(sc, "set", k, v); err != nil {
					errs <- err
					return
				}
				got, err := mrb.Funcall(sc, "get", k)
				if err != nil || got.IsNil() {
					errs <- fmt.Errorf("worker %d get failed: %v %v", id, got, err)
					return
				}
			}
			// Also test Ruby fetch block
			fk := mrb.StrNew(fmt.Sprintf("fetch-%d", id))
			blk := mrb.ProcNewCFunc(func(mrb *MrbState, _ Value) MrbValue {
				return mrb.StrNew("computed")
			})
			fv, err := mrb.FuncallArgv(sc, mrb.Intern("fetch"), []Value{fk}, blk)
			if err != nil || fv.String() != "computed" {
				errs <- fmt.Errorf("fetch failed: %v %v", fv, err)
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	sc := GetSharedCache(sharedName, 100)
	st := sc.Stats()
	if st.Hits == 0 || st.Size == 0 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}
