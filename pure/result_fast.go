package pure

// ActiveRecord results from PostgreSQL: cast_result without looking up again
// what the columns of a query are.
//
// For each column of each result Rails asks the adapter's type map for a
// type, behind two concurrent maps, and later makes a Hash of the types by
// name and one of the column positions. All of that depends only on the
// columns' names, type OIDs and modifiers, and on the type map. It is worked
// out once, by Rails' own get_oid_type, and then shared, frozen as Rails
// freezes it. The rows are never kept.
//
// The type map empties its cache when a type is registered or the types are
// loaded again (extensions, enums, migrations): the cache of the first
// column's type being the same object as before shows that it has not.
//
// One difference is kept: Rails 8.2 no longer freezes a Result's
// column_indexes. Here it is shared, so it stays frozen; Rails only reads it.
//
// Port of: activerecord 8.1 and 8.2 connection_adapters/postgresql/
// database_statements.rb#cast_result, result.rb#initialize, #column_types,
// #column_indexes.

import (
	"encoding/binary"
	"sync"
	"sync/atomic"

	"github.com/oruby/oruby/ibis/railsparts"
)

const (
	resMaxShapes = 4096 // then the table starts over
)

var (
	resCounts struct{ hits, made atomic.Uint64 }
	resStops  sync.Map // with ORUBY_IDIOM_STATS: why Ruby ran it (string) to *atomic.Uint64
)

// ColumnsResult is a database driver's result that can tell its columns:
// AppendColumns appends their number, and the type OID, modifier and name of
// each, or answers false (a result that is cleared, has no columns, or
// whose names are not Strings).
type ColumnsResult interface {
	AppendColumns(buf []byte) ([]byte, bool)
}

// resShape is what cast_result works out for one list of columns.
type resShape struct {
	columns, types Value // frozen Arrays
	first          Value // the type map's cache for the first column's type
	oid            int64 // that type
	hashes         bool  // byName and indexes are made: at the second use
	byName         Value // Result#column_types
	indexes        Value // Result#column_indexes
}

type resState struct {
	init        bool
	constSerial uint32
	ok          bool
	atOnce      bool // Rails 8.2: railsparts.TypesAtOnce

	statements, adapter, result, typeMap *RClass
	guard                                classGuard
	adapters                             map[*RClass]relClass

	castResult, getOidType, typeMapM, newM, keyQ                     MrbSym
	ivTypeMap, ivCache, ivBackend, ivGoMap                           MrbSym
	ivColumns, ivRows, ivHashRows, ivTypes, ivByName, ivIx, ivAffect MrbSym

	shapes map[string]*resShape // by type map and columns
	keep   Value                // an Array that keeps shapes' objects alive
	buf    []byte
}

func (st *resState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		mrb.internAll([]symName{
			{&st.castResult, "cast_result"}, {&st.getOidType, "get_oid_type"}, {&st.typeMapM, "type_map"}, {&st.newM, "new"}, {&st.keyQ, "key?"},
			{&st.ivTypeMap, "@type_map"}, {&st.ivCache, "@cache"}, {&st.ivBackend, "@backend"}, {&st.ivGoMap, "@__h"},
			{&st.ivColumns, "@columns"}, {&st.ivRows, "@rows"}, {&st.ivHashRows, "@hash_rows"}, {&st.ivTypes, "@column_types"},
			{&st.ivByName, "@types_hash"}, {&st.ivIx, "@column_indexes"}, {&st.ivAffect, "@affected_rows"},
		})
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	st.ok = false
	st.guard.reset()
	variants, ok := railsPart(railsparts.Results, mrb.railsVersion("ActiveRecord::VERSION") == 81)
	if !ok {
		return
	}
	st.atOnce = variants&railsparts.TypesAtOnce != 0
	for _, c := range []struct {
		p **RClass
		n string
	}{
		{&st.statements, "ConnectionAdapters::PostgreSQL::DatabaseStatements"}, {&st.adapter, "ConnectionAdapters::PostgreSQLAdapter"},
		{&st.result, "Result"}, {&st.typeMap, "Type::HashLookupTypeMap"},
	} {
		if *c.p, _ = resolveSnapshotOwner(mrb, "ActiveRecord::"+c.n); *c.p == nil {
			return
		}
		if c.p == &st.adapter {
			st.guard.addMethods(*c.p, st.getOidType, st.typeMapM)
		} else {
			st.guard.add(*c.p)
		}
	}
	st.ok = true
}

// unpatched reports whether the classes still have the methods Rails gave
// them, looked at again when one has changed.
func (st *resState) unpatched(mrb *MrbState) bool {
	if st.guard.changed() {
		if c := st.guard.look(); c != nil {
			resStop(mrb.ClassName(c) + " is patched")
		}
		m, _ := mrb.FindMethod(mrb.ClassOf(st.result.Value()), st.newM)
		st.guard.clean = st.guard.clean && (m.Proc == nil || m.Proc.irep == nil) && m.aot == nil
	}
	return st.guard.clean
}

// resStop counts a result left to Ruby.
func resStop(why string) (Value, bool) {
	if idiomCounting {
		n, _ := resStops.LoadOrStore(why, new(atomic.Uint64))
		n.(*atomic.Uint64).Add(1)
	}
	return nilValue, false
}

// resPickable reports whether cast_result, found on owner, is Rails' own.
func (mrb *MrbState) resPickable(owner *RClass) bool {
	st := &mrb.res
	st.refresh(mrb)
	return st.ok && realOwner(owner) == st.statements
}

// resTypeCache is what the type map tm has cached for a type: an object that
// is a new one once the map has emptied its cache.
func (st *resState) resTypeCache(mrb *MrbState, tm Value, oid int64) Value {
	cache := objIV(tm, st.ivCache)
	backend := objIV(cache, st.ivBackend)
	if backend.IsNil() {
		backend = objIV(cache, st.ivGoMap) // pure's own Concurrent::Map (concurrency.go)
	}
	if backend.Type() != MrbTTHash {
		return nilValue
	}
	// also has the names the types are registered under ("int8", "text")
	if v, ok := backend.hash().get(mrb, IntValue(oid)); ok {
		return v
	}
	return nilValue
}

// resCastCall is adapter.cast_result(res).
func (mrb *MrbState) resCastCall(adapter, res Value) (Value, bool) {
	st := &mrb.res
	st.refresh(mrb)
	if !st.ok || !st.unpatched(mrb) {
		return resStop("a class is patched or missing")
	}
	if adapter.Type() != MrbTTObject || res.Type() != MrbTTCData {
		return resStop("not an adapter and a PG::Result")
	}
	mrb.GCProtect(adapter) // Ruby runs below, and compiled registers are no roots
	mrb.GCProtect(res)
	cr, ok := mrb.DataGetInterface(res).(ColumnsResult)
	if !ok {
		return resStop("another driver's result")
	}
	if !ownMethods(mrb, &st.adapters, mrb.ClassOf(adapter), []*RClass{st.adapter}, st.getOidType, st.typeMapM) {
		return resStop("get_oid_type is not Rails'")
	}
	tm := objIV(adapter, st.ivTypeMap)
	if tm.Type() != MrbTTObject || mrb.ClassOf(tm) != st.typeMap {
		return resStop("another type map")
	}
	key := binary.LittleEndian.AppendUint64(st.buf[:0], uint64(tm))
	key, ok = cr.AppendColumns(key)
	st.buf = key
	if !ok {
		return resStop("no columns, or cleared")
	}
	sh := st.shapes[string(key)]
	if sh != nil && sh.first == st.resTypeCache(mrb, tm, sh.oid) {
		resCounts.hits.Add(1)
		if !sh.hashes {
			st.makeHashes(mrb, sh)
		}
	} else {
		if st.atOnce && !st.typesKnown(mrb, tm, string(key)) {
			return resStop("a type to be loaded")
		}
		var err error
		if sh, err = st.makeShape(mrb, adapter, tm, string(key)); err != nil {
			return mrb.raised(err)
		}
		resCounts.made.Add(1)
	}
	return st.makeResult(mrb, res, sh)
}

// typesKnown reports whether type map tm has all types of key's columns:
// Rails 8.2 loads the missing ones in one query.
func (st *resState) typesKnown(mrb *MrbState, tm Value, key string) bool {
	cols := key[8:]
	n := binary.LittleEndian.Uint32([]byte(cols[:4]))
	cols = cols[4:]
	for range n {
		head := []byte(cols[:12])
		if v, ok := mrb.urlCall(tm, st.keyQ, IntValue(int64(binary.LittleEndian.Uint32(head)))); !ok || !v.Truthy() {
			return false
		}
		cols = cols[12+int(binary.LittleEndian.Uint32(head[8:])):]
	}
	return true
}

// makeResult is Result.new(columns, res.values, types, affected_rows:
// res.cmd_tuples), and clears res.
func (st *resState) makeResult(mrb *MrbState, res Value, sh *resShape) (Value, bool) {
	rows, err := mrb.Funcall(res, "values")
	if err != nil {
		return mrb.raised(err)
	}
	mrb.GCProtect(rows)
	affected, err := mrb.Funcall(res, "cmd_tuples")
	if err != nil {
		return mrb.raised(err)
	}
	mrb.GCProtect(affected)
	r := mrb.allocObject(st.result)
	mrb.GCProtect(r)
	b := r.basic()
	for _, iv := range [...]struct {
		name MrbSym
		v    Value
	}{
		{st.ivColumns, sh.columns}, {st.ivRows, rows}, {st.ivHashRows, nilValue}, {st.ivTypes, sh.types},
		{st.ivByName, sh.byName}, {st.ivIx, sh.indexes}, {st.ivAffect, affected},
	} {
		mrb.ivSetBasic(b, iv.name, iv.v)
	}
	if _, err = mrb.Funcall(res, "clear"); err != nil {
		return mrb.raised(err)
	}
	return r, true
}

// makeShape asks the adapter for each column's type, as cast_result does. An
// unknown type makes the adapter query the database, and so come back here.
func (st *resState) makeShape(mrb *MrbState, adapter, tm Value, key string) (*resShape, error) {
	cols := key[8:]
	n := int(binary.LittleEndian.Uint32([]byte(cols[:4])))
	cols = cols[4:]
	columns, types := mrb.AryNewCapa(n), mrb.AryNewCapa(n)
	mrb.GCProtect(columns)
	mrb.GCProtect(types)
	sh := &resShape{columns: columns, types: types, byName: nilValue, indexes: nilValue}
	for i := range n {
		head := []byte(cols[:12])
		oid := int64(binary.LittleEndian.Uint32(head))
		fmod := int64(int32(binary.LittleEndian.Uint32(head[4:])))
		size := int(binary.LittleEndian.Uint32(head[8:]))
		name, err := mrb.Funcall(mrb.StrNew(cols[12:12+size]), "-@")
		if err != nil {
			return nil, err
		}
		cols = cols[12+size:]
		mrb.AryPush(columns, name)
		typ, err := mrb.FuncallArgv(adapter, st.getOidType, []Value{IntValue(oid), IntValue(fmod), name}, nil)
		if err != nil {
			return nil, err
		}
		mrb.AryPush(types, typ)
		if i == 0 {
			sh.oid, sh.first = oid, st.resTypeCache(mrb, tm, oid)
			mrb.GCProtect(sh.first) // or another could get its id
		}
	}
	columns.basic().frozen, types.basic().frozen = true, true
	if sh.first.IsNil() || sh.first != st.resTypeCache(mrb, tm, sh.oid) {
		return sh, nil // the types were loaded meanwhile: not to be kept
	}
	if st.shapes == nil || len(st.shapes) >= resMaxShapes {
		st.shapes = map[string]*resShape{}
		if st.keep != 0 {
			mrb.GCUnregister(st.keep)
		}
		st.keep = mrb.AryNew()
		mrb.GCRegister(st.keep)
	}
	for _, v := range []Value{columns, types, sh.first, tm} {
		mrb.AryPush(st.keep, v)
	}
	st.shapes[key] = sh
	return sh, nil
}

// makeHashes makes column_types and column_indexes, which each Result
// otherwise makes when first asked for them.
func (st *resState) makeHashes(mrb *MrbState, sh *resShape) {
	sh.hashes = true
	cols, types := sh.columns.ary().slice(), sh.types.ary().slice()
	for _, t := range types {
		if !t.Truthy() {
			return // Type.default_value stands in: left to Ruby
		}
	}
	byName, indexes := mrb.HashNewCapa(2*len(cols)), mrb.HashNewCapa(len(cols))
	mrb.AryPush(st.keep, byName)
	mrb.AryPush(st.keep, indexes)
	for i, name := range cols {
		mrb.HashSet(byName, IntValue(int64(i)), types[i]) // types[name] = types[index] = type
		mrb.HashSet(byName, name, types[i])
		mrb.HashSet(indexes, name, IntValue(int64(i)))
	}
	byName.basic().frozen, indexes.basic().frozen = true, true
	sh.byName, sh.indexes = byName, indexes
}
