package pure

import (
	"container/list"
	"sync"
	"time"
)

const defaultSharedCacheMaxEntries = 10000

type sharedCacheEntry struct {
	key       string
	val       []byte
	expiresAt time.Time // zero means no expiry
}

// SharedCache is a goroutine-safe bounded LRU + optional TTL cache storing
// immutable byte slices so multiple isolated pure.MrbState workers can share
// cached data without sharing mutable Ruby objects.
type SharedCache struct {
	mu         sync.Mutex
	maxEntries int
	items      map[string]*list.Element
	order      *list.List // front = most recently used
	hits       int64
	misses     int64
	evictions  int64
}

var (
	sharedCacheRegMu sync.Mutex
	sharedCaches     = make(map[string]*SharedCache)
)

// GetSharedCache returns the named process-wide SharedCache, creating it on
// first access. If maxEntries <= 0, defaultSharedCacheMaxEntries (10000) is used.
func GetSharedCache(name string, maxEntries int) *SharedCache {
	if name == "" {
		name = "default"
	}
	if maxEntries <= 0 {
		maxEntries = defaultSharedCacheMaxEntries
	}
	sharedCacheRegMu.Lock()
	defer sharedCacheRegMu.Unlock()
	if c, ok := sharedCaches[name]; ok {
		return c
	}
	c := NewSharedCache(maxEntries)
	sharedCaches[name] = c
	return c
}

// NewSharedCache creates an un-registered SharedCache with maxEntries capacity.
func NewSharedCache(maxEntries int) *SharedCache {
	if maxEntries <= 0 {
		maxEntries = defaultSharedCacheMaxEntries
	}
	return &SharedCache{
		maxEntries: maxEntries,
		items:      make(map[string]*list.Element),
		order:      list.New(),
	}
}

func (c *SharedCache) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		c.misses++
		return nil, false
	}
	ent := el.Value.(*sharedCacheEntry)
	if !ent.expiresAt.IsZero() && time.Now().After(ent.expiresAt) {
		c.order.Remove(el)
		delete(c.items, key)
		c.misses++
		return nil, false
	}
	c.order.MoveToFront(el)
	c.hits++
	out := make([]byte, len(ent.val))
	copy(out, ent.val)
	return out, true
}

func (c *SharedCache) Set(key string, val []byte, ttl time.Duration) {
	cp := make([]byte, len(val))
	copy(cp, val)
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*sharedCacheEntry)
		ent.val = cp
		ent.expiresAt = exp
		c.order.MoveToFront(el)
		return
	}
	for len(c.items) >= c.maxEntries {
		back := c.order.Back()
		if back == nil {
			break
		}
		evicted := back.Value.(*sharedCacheEntry)
		c.order.Remove(back)
		delete(c.items, evicted.key)
		c.evictions++
	}
	ent := &sharedCacheEntry{key: key, val: cp, expiresAt: exp}
	el := c.order.PushFront(ent)
	c.items[key] = el
}

func (c *SharedCache) Delete(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return false
	}
	c.order.Remove(el)
	delete(c.items, key)
	return true
}

func (c *SharedCache) Exist(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return false
	}
	ent := el.Value.(*sharedCacheEntry)
	if !ent.expiresAt.IsZero() && time.Now().After(ent.expiresAt) {
		c.order.Remove(el)
		delete(c.items, key)
		return false
	}
	return true
}

func (c *SharedCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = make(map[string]*list.Element)
	c.order.Init()
}

func (c *SharedCache) Size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

type SharedCacheStats struct {
	Hits      int64
	Misses    int64
	Evictions int64
	Size      int64
}

func (c *SharedCache) Stats() SharedCacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return SharedCacheStats{
		Hits:      c.hits,
		Misses:    c.misses,
		Evictions: c.evictions,
		Size:      int64(len(c.items)),
	}
}

func (mrb *MrbState) initSharedCache() {
	orubyMod := mrb.DefineModule("ORuby")
	scCls := mrb.DefineClassUnder(orubyMod, "SharedCache", mrb.objectClass)
	MrbSetInstanceTT(scCls, MrbTTCData)

	getSC := func(mrb *MrbState, self Value) *SharedCache {
		sc, _ := mrb.DataGetInterface(self).(*SharedCache)
		if sc == nil {
			sc = GetSharedCache("default", defaultSharedCacheMaxEntries)
			mrb.DataSetInterface(self, sc)
		}
		return sc
	}

	scCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		name := "default"
		maxEntries := defaultSharedCacheMaxEntries
		args := mrb.GetArgs()
		for i, a := range args {
			if a.Type() == MrbTTHash {
				if v, ok := a.hash().get(mrb, SymbolValue(mrb.Intern("max_entries"))); ok && v.IsInt() {
					maxEntries = int(v.Int())
				}
			} else if i == 0 && a.IsString() {
				name = a.String()
			} else if i == 1 && a.IsInt() {
				maxEntries = int(a.Int())
			}
		}
		if kw := mrb.GetArgsKw(); kw.Type() == MrbTTHash {
			if v, ok := kw.hash().get(mrb, SymbolValue(mrb.Intern("max_entries"))); ok && v.IsInt() {
				maxEntries = int(v.Int())
			}
		}
		mrb.DataSetInterface(self, GetSharedCache(name, maxEntries))
		return self
	}, ArgsAny())

	scGet := func(mrb *MrbState, self Value) Value {
		key := mrb.GetArgsFirst().String()
		val, ok := getSC(mrb, self).Get(key)
		if !ok {
			return nilValue
		}
		return mrb.StrNewBytes(val)
	}
	scCls.DefineMethodV("get", scGet, ArgsReq(1))
	mrb.AliasMethod(scCls, mrb.Intern("[]"), mrb.Intern("get"))

	parseTTL := func(v Value) time.Duration {
		switch v.Type() {
		case MrbTTInteger:
			if v.Int() > 0 {
				return time.Duration(v.Int()) * time.Second
			}
		case MrbTTFloat:
			if v.Float() > 0 {
				return time.Duration(v.Float() * float64(time.Second))
			}
		}
		return 0
	}

	scSet := func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		key := args.Item(0).String()
		val := args.Item(1)
		var ttl time.Duration
		if len(args) >= 3 && !args[2].IsNil() {
			ttl = parseTTL(args[2])
		}
		getSC(mrb, self).Set(key, val.Bytes(), ttl)
		return val
	}
	scCls.DefineMethodV("set", scSet, ArgsArg(2, 1))
	mrb.AliasMethod(scCls, mrb.Intern("[]="), mrb.Intern("set"))

	scCls.DefineMethodV("fetch", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		key := args.Item(0).String()
		sc := getSC(mrb, self)
		if val, ok := sc.Get(key); ok {
			return mrb.StrNewBytes(val)
		}
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return nilValue
		}
		res, err := mrb.Yield(blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		var ttl time.Duration
		if len(args) >= 2 && !args[1].IsNil() {
			ttl = parseTTL(args[1])
		}
		sc.Set(key, res.Bytes(), ttl)
		return res
	}, ArgsArg(1, 1))

	scCls.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
		return BoolValue(getSC(mrb, self).Delete(mrb.GetArgsFirst().String()))
	}, ArgsReq(1))

	scExist := func(mrb *MrbState, self Value) Value {
		return BoolValue(getSC(mrb, self).Exist(mrb.GetArgsFirst().String()))
	}
	scCls.DefineMethodV("exist?", scExist, ArgsReq(1))
	mrb.AliasMethod(scCls, mrb.Intern("key?"), mrb.Intern("exist?"))

	scCls.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
		getSC(mrb, self).Clear()
		return self
	}, ArgsNone())

	scCls.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(getSC(mrb, self).Size()))
	}, ArgsNone())

	scCls.DefineMethodV("stats", func(mrb *MrbState, self Value) Value {
		st := getSC(mrb, self).Stats()
		h := mrb.HashNew()
		mrb.HashSet(h, SymbolValue(mrb.Intern("hits")), IntValue(st.Hits))
		mrb.HashSet(h, SymbolValue(mrb.Intern("misses")), IntValue(st.Misses))
		mrb.HashSet(h, SymbolValue(mrb.Intern("evictions")), IntValue(st.Evictions))
		mrb.HashSet(h, SymbolValue(mrb.Intern("size")), IntValue(st.Size))
		return h
	}, ArgsNone())
}
