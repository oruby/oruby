package view

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestFragmentCacheLifecycle(t *testing.T) {
	c := NewFragmentCache(2)
	if _, ok := c.Get("a"); ok {
		t.Fatal("expected miss on empty cache")
	}
	c.Set("a", []byte("alpha"), 0)
	c.Set("b", []byte("beta"), 0)
	if got, ok := c.Get("a"); !ok || string(got) != "alpha" {
		t.Fatalf("Get(a) = %q, %v", got, ok)
	}
	// Evict oldest ("a") when exceeding maxSize=2.
	c.Set("c", []byte("gamma"), 0)
	if _, ok := c.Get("a"); ok {
		t.Fatal("expected oldest entry 'a' to be evicted")
	}
	if got, ok := c.Get("c"); !ok || string(got) != "gamma" {
		t.Fatalf("Get(c) = %q, %v", got, ok)
	}

	c.Set("ttl", []byte("ephemeral"), 15*time.Millisecond)
	time.Sleep(25 * time.Millisecond)
	if _, ok := c.Get("ttl"); ok {
		t.Fatal("expected TTL entry to expire")
	}

	hits, misses := c.Stats()
	if hits < 2 || misses < 3 {
		t.Fatalf("unexpected stats hits=%d misses=%d", hits, misses)
	}
}

func TestRenderCachedAndRenderCachedErr(t *testing.T) {
	DefaultFragmentCache.Clear()
	defer DefaultFragmentCache.Clear()

	key := CacheKey("articles", "header", "1")
	calls := 0
	var out bytes.Buffer
	for i := 0; i < 3; i++ {
		out.Reset()
		RenderCached(&out, key, 0, func(b *bytes.Buffer) {
			calls++
			b.WriteString("<h1>Cached</h1>")
		})
		if out.String() != "<h1>Cached</h1>" {
			t.Fatalf("RenderCached = %q", out.String())
		}
	}
	if calls != 1 {
		t.Fatalf("expected 1 render call, got %d", calls)
	}

	errKey := CacheKey("articles", "err", "1")
	errCalls := 0
	out.Reset()
	err := RenderCachedErr(&out, errKey, 0, func(b *bytes.Buffer) error {
		errCalls++
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	out.Reset()
	err = RenderCachedErr(&out, errKey, 0, func(b *bytes.Buffer) error {
		errCalls++
		b.WriteString("ok")
		return nil
	})
	if err != nil || out.String() != "ok" || errCalls != 2 {
		t.Fatalf("RenderCachedErr = %q, %v, calls=%d", out.String(), err, errCalls)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			var b bytes.Buffer
			RenderCached(&b, fmt.Sprintf("conc/%d", id%3), 0, func(buf *bytes.Buffer) {
				buf.WriteString("x")
			})
		}(g)
	}
	wg.Wait()
}
