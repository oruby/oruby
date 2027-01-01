package pure

// The same query again: relation.pluck (and pick) when Rails' query cache
// has the answer.
//
// Within a request Rails answers a repeated SELECT from the query cache, but
// it builds the relation's Arel tree, its SQL and binds and the columns'
// types again to find it. All of that depends only on the model, its table,
// the columns asked for and the limit. It is worked out once, by Rails, and
// kept; the rows never are. The connection's own lookup_sql_cache is asked
// for them, which takes its lock, drops outdated entries and tells the
// listeners of sql.active_record, as for any cached query. When it has
// nothing the call is Ruby's from the start.
//
// Only relations with no value but a limit are done here, and columns that
// are Arel.sql literals or Symbols of the model's columns. The first query of
// each shape is Ruby's: Go must find Ruby's entry in the query cache by the
// SQL and binds it kept, and cast it to the same values, or the shape stays
// Ruby's.
//
// Port of: activerecord 8.1 and 8.2 relation/calculations.rb#pluck,
// #type_cast_pluck_values, result.rb#cast_values, query_cache.rb#select_all.

import (
	"encoding/binary"
	"sync/atomic"

	"github.com/oruby/oruby/ibis/railsparts"
)

const (
	pluckMaxShapes = 1024 // then the table starts over
	pluckMaxCols   = 16
)

// pluckCounts: answered from the query cache by Go, shapes learned, calls
// left to Ruby after a lookup found nothing, shapes that differed.
var pluckCounts struct{ hits, learned, missed, differ atomic.Uint64 }

type pluckShape struct {
	ok       bool
	conn     *RClass // the connection's class
	prepared bool    // its prepared_statements
	sql      Value   // frozen
	binds    []Value
	name     string // "Model Pluck"
	attrs    Value  // model.attribute_types, whose types the columns had
	types    []Value
	hits     uint32
	misses   uint32
	skipped  uint32
}

// pluckCall is one call on its way through with_connection.
type pluckCall struct {
	sh     *pluckShape
	res    Value // the Result found; undef: none
	learn  bool
	rel    Value
	cols   []Value
	failed error
}

type pluckState struct {
	init        bool
	constSerial uint32
	ok          bool

	calculations, queryMethods, spawnMethods, relation, sqlLiteral, result, queryCache, statements, valueType, storeKey *RClass

	guard     classGuard
	relations map[*RClass]relClass
	conns     map[*RClass]relClass
	plainType map[*RClass]relClass

	pluck, spawn, arel, arelColumns, selectSet, hasInclude, withConnection, tableName, attributeTypes, toSQL, lookup, selectAll,
	cacheEnabled, queryCacheM, preparedM, deserialize, castM, castValue, aref, newM, name, typeCaster, defaultValue, columnsHash, aliases, castPluck MrbSym
	ivModel, ivTable, ivValues, ivLoaded, ivNone, ivAsync, ivDelegate, ivRows, ivColumns, ivTypes, ivShuffle, ivRetryable MrbSym
	limit, activeRecord                                                                                                   Value

	block *RProc
	cur   *pluckCall

	shapes map[string]*pluckShape
	keep   Value // an Array that keeps shapes' objects, and those in their keys, alive
	buf    []byte
}

func (st *pluckState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		mrb.internAll([]symName{
			{&st.pluck, "pluck"}, {&st.spawn, "spawn"}, {&st.arel, "arel"}, {&st.arelColumns, "arel_columns"}, {&st.selectSet, "select_values="},
			{&st.hasInclude, "has_include?"}, {&st.withConnection, "with_connection"}, {&st.tableName, "table_name"},
			{&st.attributeTypes, "attribute_types"}, {&st.toSQL, "to_sql_and_binds"}, {&st.lookup, "lookup_sql_cache"},
			{&st.selectAll, "select_all"}, {&st.cacheEnabled, "query_cache_enabled"}, {&st.queryCacheM, "query_cache"},
			{&st.preparedM, "prepared_statements"}, {&st.deserialize, "deserialize"}, {&st.castM, "cast"}, {&st.castValue, "cast_value"},
			{&st.aref, "[]"}, {&st.newM, "new"}, {&st.name, "name"}, {&st.typeCaster, "type_caster"}, {&st.defaultValue, "default_value"},
			{&st.columnsHash, "columns_hash"}, {&st.aliases, "attribute_aliases"}, {&st.castPluck, "type_cast_pluck_values"},
			{&st.ivModel, "@model"}, {&st.ivTable, "@table"}, {&st.ivValues, "@values"}, {&st.ivLoaded, "@loaded"}, {&st.ivNone, "@none"},
			{&st.ivAsync, "@async"}, {&st.ivDelegate, "@delegate_to_model"}, {&st.ivRows, "@rows"}, {&st.ivColumns, "@columns"},
			{&st.ivTypes, "@column_types"}, {&st.ivShuffle, "@shuffle_unordered_selects"}, {&st.ivRetryable, "@retryable"},
		})
		st.limit = SymbolValue(mrb.Intern("limit"))
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	st.ok = false
	st.guard.reset()
	if _, ok := railsPart(railsparts.Repeats, mrb.railsVersion("ActiveRecord::VERSION") == 81); !ok {
		return
	}
	const ar = "ActiveRecord::"
	for _, c := range []struct {
		p    **RClass
		n    string
		only []MrbSym
	}{
		{&st.calculations, ar + "Calculations", []MrbSym{st.pluck, st.hasInclude, st.castPluck}},
		{&st.queryMethods, ar + "QueryMethods", []MrbSym{st.arel, st.arelColumns, st.selectSet}},
		{&st.spawnMethods, ar + "SpawnMethods", []MrbSym{st.spawn}},
		{&st.relation, ar + "Relation", nil},
		{&st.sqlLiteral, "Arel::Nodes::SqlLiteral", nil},
		{&st.result, ar + "Result", nil},
		{&st.queryCache, ar + "ConnectionAdapters::QueryCache", nil},
		{&st.statements, ar + "ConnectionAdapters::DatabaseStatements", []MrbSym{st.toSQL}},
		{&st.valueType, "ActiveModel::Type::Value", nil},
	} {
		if *c.p, _ = resolveSnapshotOwner(mrb, c.n); *c.p == nil {
			return
		}
		if c.only != nil {
			st.guard.addMethods(*c.p, c.only...)
		} else {
			st.guard.add(*c.p)
		}
	}
	module, _ := resolveSnapshotOwner(mrb, "ActiveRecord")
	st.activeRecord = module.Value()
	st.storeKey, _ = resolveSnapshotOwner(mrb, ar+"ConnectionAdapters::QueryCache::Store::Key") // Rails 8.2
	if st.block == nil {
		st.block = mrb.ProcNewFunc((*MrbState).pluckWithConnection)
		mrb.GCRegister(st.block.Value())
	}
	st.ok = true
}

// pluckPickable reports whether pluck, found on owner, is Rails' own.
func (mrb *MrbState) pluckPickable(owner *RClass) bool {
	st := &mrb.pluck
	st.refresh(mrb)
	return st.ok && realOwner(owner) == st.calculations
}

// shapeKey is what the SQL and types of relation r's columns depend on, or
// ok false for a relation or columns that are Ruby's.
func (st *pluckState) shapeKey(mrb *MrbState, r Value, cols []Value) (key []byte, model Value, ok bool) {
	if r.Type() != MrbTTObject || len(cols) == 0 || len(cols) > pluckMaxCols {
		return nil, nilValue, false
	}
	if !ownMethods(mrb, &st.relations, mrb.ClassOf(r), []*RClass{st.calculations, st.queryMethods, st.spawnMethods},
		st.pluck, st.spawn, st.arel, st.arelColumns, st.selectSet, st.hasInclude, st.castPluck) {
		return nil, nilValue, false
	}
	model = objIV(r, st.ivModel)
	table, vals := objIV(r, st.ivTable), objIV(r, st.ivValues)
	if vals.Type() != MrbTTHash || table.Type() != MrbTTObject || model.Type() != MrbTTClass ||
		objIV(r, st.ivLoaded).Truthy() || objIV(r, st.ivNone).Truthy() || objIV(r, st.ivAsync).Truthy() || objIV(r, st.ivDelegate).Truthy() {
		return nil, nilValue, false
	}
	limit := nilValue
	for _, e := range mrb.hashEntries(vals.hash()) {
		if e.k.IsUndef() {
			continue
		}
		if e.k != st.limit || !e.v.IsInt() {
			return nil, nilValue, false
		}
		limit = e.v
	}
	name, ok := mrb.urlCall(model, st.tableName)
	if !ok || name.Type() != MrbTTString {
		return nil, nilValue, false
	}
	le := binary.LittleEndian
	key = le.AppendUint64(st.buf[:0], uint64(model))
	key = le.AppendUint64(key, uint64(mrb.ClassOf(r).Value()))
	key = le.AppendUint64(key, uint64(table))
	key = le.AppendUint64(key, uint64(limit))
	b := name.str().bytes()
	key = append(le.AppendUint32(key, uint32(len(b))), b...)
	for _, c := range cols {
		switch {
		case c.IsSym():
			key = le.AppendUint64(append(key, 1), uint64(c))
		case c.Type() == MrbTTString && mrb.ClassOf(c) == st.sqlLiteral && c.str().flags&strEncodingMask == 0:
			b := c.str().bytes()
			kind := byte(2)
			if mrb.IVGet(c, st.ivRetryable).Truthy() {
				kind = 3
			}
			key = append(le.AppendUint32(append(key, kind), uint32(len(b))), b...)
		default:
			st.buf = key
			return nil, nilValue, false
		}
	}
	st.buf = key
	return key, model, true
}

// pluckCallGo is relation.pluck(*cols).
func (mrb *MrbState) pluckCallGo(r Value, cols []Value) (Value, bool) {
	st := &mrb.pluck
	st.refresh(mrb)
	if !st.ok {
		return nilValue, false
	}
	if st.guard.changed() {
		st.guard.look()
	}
	if !st.guard.clean {
		return nilValue, false
	}
	ai := mrb.GCArenaSave()
	defer mrb.GCArenaRestore(ai)
	mrb.GCProtect(r)
	key, model, ok := st.shapeKey(mrb, r, cols)
	if !ok {
		return nilValue, false
	}
	sh := st.shapes[string(key)]
	if sh == nil {
		return mrb.pluckLearn(string(key), r, model, cols)
	}
	if !sh.ok {
		return nilValue, false
	}
	// a query mostly asked once per request: seldom worth the lookup
	if sh.misses > 2*sh.hits+8 {
		if sh.skipped++; sh.skipped%16 != 0 {
			return nilValue, false
		}
	}
	if attrs, ok := mrb.urlCall(model, st.attributeTypes); !ok || attrs != sh.attrs {
		delete(st.shapes, string(key))
		return nilValue, false
	}
	mrb.GCProtect(st.keep) // sh's objects, should a listener start the table over
	call := pluckCall{sh: sh, res: undefValue}
	if err := st.withConn(mrb, model, &call); err != nil {
		return mrb.pluckRaised(ai, err)
	}
	if call.res.IsUndef() {
		sh.misses++
		pluckCounts.missed.Add(1)
		return nilValue, false
	}
	sh.hits++
	out, ok, err := st.cast(mrb, sh, call.res)
	if err != nil {
		return mrb.pluckRaised(ai, err)
	}
	if !ok {
		sh.ok = false
		return nilValue, false
	}
	pluckCounts.hits.Add(1)
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(out)
	return out, true
}

func (mrb *MrbState) pluckRaised(ai int32, err error) (Value, bool) {
	mrb.GCArenaRestore(ai)
	return mrb.raised(err)
}

// withConn runs call in model.with_connection { |c| ... }.
func (st *pluckState) withConn(mrb *MrbState, model Value, call *pluckCall) error {
	prev := st.cur
	st.cur = call
	_, err := mrb.FuncallArgv(model, st.withConnection, nil, st.block)
	st.cur = prev
	if err == nil {
		err = call.failed
	}
	if !call.res.IsUndef() {
		mrb.GCProtect(call.res)
	}
	return err
}

// pluckWithConnection is the block given to with_connection.
func (mrb *MrbState) pluckWithConnection(_ Value) Value {
	st := &mrb.pluck
	call, conn := st.cur, mrb.GetArgsFirst()
	if call == nil || conn.Type() != MrbTTObject {
		return nilValue
	}
	mrb.GCProtect(conn)
	if !ownMethods(mrb, &st.conns, mrb.ClassOf(conn), []*RClass{st.queryCache, st.statements},
		st.selectAll, st.lookup, st.toSQL, st.cacheEnabled, st.queryCacheM) {
		return nilValue
	}
	fail := func(err error) Value { call.failed = err; return nilValue }
	on, err := mrb.FuncallArgv(conn, st.cacheEnabled, nil, nil)
	if err != nil {
		return fail(err)
	}
	if !on.Truthy() {
		return nilValue
	}
	// 8.2 can shuffle a query's rows to find code that relies on their order
	if v := mrb.IVGet(st.activeRecord, st.ivShuffle); v.Truthy() {
		return nilValue
	}
	prepared, err := mrb.FuncallArgv(conn, st.preparedM, nil, nil)
	if err != nil {
		return fail(err)
	}
	sh := call.sh
	if call.learn {
		if err := st.learnSQL(mrb, call, conn); err != nil {
			return fail(err)
		}
		sh.conn, sh.prepared = mrb.ClassOf(conn), prepared.Truthy()
		return nilValue
	}
	if mrb.ClassOf(conn) != sh.conn || prepared.Truthy() != sh.prepared {
		return nilValue
	}
	binds := mrb.AryNewFrom(sh.binds)
	mrb.GCProtect(binds)
	name := mrb.StrNew(sh.name)
	mrb.GCProtect(name)
	res, err := mrb.FuncallArgv(conn, st.lookup, []Value{sh.sql, name, binds}, nil)
	if err != nil {
		return fail(err)
	}
	if mrb.ClassOf(res) == st.result {
		call.res = res
	}
	return nilValue
}

// pluckLearn runs the Ruby method for a new shape and keeps the SQL, binds
// and types if they lead to the same answer.
func (mrb *MrbState) pluckLearn(key string, r, model Value, cols []Value) (Value, bool) {
	st := &mrb.pluck
	ai := mrb.GCArenaSave()
	list := mrb.AryNewFrom(cols)
	mrb.GCProtect(list)
	cols = list.ary().slice()
	out, err := mrb.FuncallArgv(r, st.pluck, cols, nil)
	if err != nil {
		return mrb.pluckRaised(ai, err)
	}
	mrb.GCProtect(out)
	done := func() (Value, bool) {
		mrb.GCArenaRestore(ai)
		mrb.GCProtect(out)
		return out, true
	}
	sh := &pluckShape{}
	call := pluckCall{sh: sh, res: undefValue, learn: true, rel: r, cols: cols}
	if err := st.withConn(mrb, model, &call); err != nil || sh.conn == nil {
		return done() // no query cache here: tried again
	}
	if st.shapes == nil || len(st.shapes) >= pluckMaxShapes {
		st.shapes = map[string]*pluckShape{}
		if st.keep != 0 {
			mrb.GCUnregister(st.keep)
		}
		st.keep = mrb.AryNew()
		mrb.GCRegister(st.keep)
	}
	if call.res.IsUndef() || !st.columnTypes(mrb, sh, model, cols, call.res) {
		st.rememberShape(mrb, key, sh, r, model)
		return done()
	}
	mine, ok, err := st.cast(mrb, sh, call.res)
	if err != nil {
		return done()
	}
	if ok {
		mrb.GCProtect(mine)
		same, called := mrb.urlCall(mine, mrb.Intern("eql?"), out)
		sh.ok = called && same.Truthy()
	}
	if sh.ok {
		pluckCounts.learned.Add(1)
	} else {
		pluckCounts.differ.Add(1)
	}
	st.rememberShape(mrb, key, sh, r, model)
	return done()
}

func (st *pluckState) rememberShape(mrb *MrbState, key string, sh *pluckShape, r, model Value) {
	for _, v := range append([]Value{model, mrb.ClassOf(r).Value(), objIV(r, st.ivTable), sh.sql, sh.attrs}, append(sh.binds, sh.types...)...) {
		if v != 0 {
			mrb.AryPush(st.keep, v)
		}
	}
	st.shapes[key] = sh
}

// learnSQL asks Rails for the SQL and binds of call's query and finds the
// entry they have in the query cache.
func (st *pluckState) learnSQL(mrb *MrbState, call *pluckCall, conn Value) error {
	sh := call.sh
	var err error
	step := func(recv Value, mid MrbSym, args ...Value) Value {
		if err != nil {
			return nilValue
		}
		var v Value
		if v, err = mrb.FuncallArgv(recv, mid, args, nil); err != nil {
			return nilValue
		}
		mrb.GCProtect(v)
		return v
	}
	rel := step(call.rel, st.spawn)
	list := mrb.AryNewFrom(call.cols)
	mrb.GCProtect(list)
	columns := step(rel, st.arelColumns, list)
	step(rel, st.selectSet, columns)
	parts := step(conn, st.toSQL, step(rel, st.arel))
	name := step(objIV(rel, st.ivModel), st.name)
	if err != nil {
		return err
	}
	if parts.Type() != MrbTTArray || len(parts.ary().slice()) < 2 || name.Type() != MrbTTString {
		return nil
	}
	sql, binds := parts.ary().slice()[0], parts.ary().slice()[1]
	if sql.Type() != MrbTTString || !binds.IsNil() && binds.Type() != MrbTTArray {
		return nil
	}
	key := sql
	if !binds.IsNil() {
		sh.binds = append([]Value(nil), binds.ary().slice()...)
	}
	if len(sh.binds) > 0 {
		if st.storeKey != nil {
			key = step(st.storeKey.Value(), st.newM, sql, binds)
		} else {
			key = mrb.AryNewFrom([]Value{sql, binds})
			mrb.GCProtect(key)
		}
	}
	res := step(step(conn, st.queryCacheM), st.aref, key)
	if err != nil {
		return err
	}
	if mrb.ClassOf(res) != st.result {
		return nil
	}
	sh.sql, sh.name = sql, name.String()+" Pluck"
	call.res = res
	return nil
}

// columnTypes finds the columns' types as type_cast_pluck_values does; nil
// for one that the Result or the default type decides.
func (st *pluckState) columnTypes(mrb *MrbState, sh *pluckShape, model Value, cols []Value, res Value) bool {
	names := objIV(res, st.ivColumns)
	attrs, ok := mrb.urlCall(model, st.attributeTypes)
	if !ok || attrs.Type() != MrbTTHash || names.Type() != MrbTTArray || len(names.ary().slice()) != len(cols) {
		return false
	}
	sh.attrs = attrs
	for i, c := range cols {
		name := names.ary().slice()[i]
		if c.IsSym() {
			// a column of the model, by its own name
			field := mrb.StrNew(mrb.SymString(c.Sym()))
			mrb.GCProtect(field)
			known, ok1 := mrb.urlCall(model, st.columnsHash)
			aliases, ok2 := mrb.urlCall(model, st.aliases)
			if !ok1 || !ok2 || known.Type() != MrbTTHash || aliases.Type() != MrbTTHash {
				return false
			}
			if _, ok := known.hash().get(mrb, field); !ok {
				return false
			}
			if _, ok := aliases.hash().get(mrb, field); ok {
				return false
			}
			name = field
		} else if mrb.RespondTo(c, st.typeCaster) {
			return false
		}
		t, ok := attrs.hash().get(mrb, name)
		if !ok {
			if c.IsSym() {
				return false
			}
			t = nilValue
		}
		sh.types = append(sh.types, t)
	}
	return true
}

// cast is result.cast_values with sh's types; false for a Result of another
// form.
func (st *pluckState) cast(mrb *MrbState, sh *pluckShape, res Value) (Value, bool, error) {
	rows, theirs := objIV(res, st.ivRows), objIV(res, st.ivTypes)
	if rows.Type() != MrbTTArray {
		return nilValue, false, nil
	}
	var types [pluckMaxCols]Value // nil: the value is as it is
	for i, t := range sh.types {
		if t.IsNil() && theirs.Type() == MrbTTArray && i < len(theirs.ary().slice()) {
			t = theirs.ary().slice()[i]
		} else if t.IsNil() && theirs.Type() == MrbTTHash {
			t, _ = theirs.hash().get(mrb, IntValue(int64(i)))
		}
		// no type, or Type::Value itself: deserialize returns its argument
		if t.Truthy() && !(mrb.ClassOf(t) == st.valueType && ownMethods(mrb, &st.plainType, st.valueType, []*RClass{st.valueType}, st.deserialize, st.castM, st.castValue)) {
			types[i] = t
		} else {
			types[i] = nilValue
		}
	}
	n := len(sh.types)
	out := mrb.AryNewCapa(len(rows.ary().slice()))
	mrb.GCProtect(out)
	value := func(i int, v Value) (Value, error) {
		if types[i].IsNil() {
			return v, nil
		}
		return mrb.FuncallArgv(types[i], st.deserialize, []Value{v}, nil)
	}
	for ri := 0; ri < len(rows.ary().slice()); ri++ {
		row := rows.ary().slice()[ri]
		if row.Type() != MrbTTArray || len(row.ary().slice()) != n {
			return nilValue, false, nil
		}
		if n == 1 {
			v, err := value(0, row.ary().slice()[0])
			if err != nil {
				return nilValue, false, err
			}
			mrb.AryPush(out, v)
			continue
		}
		vals := mrb.AryNewCapa(n)
		mrb.AryPush(out, vals)
		for i := range n {
			v, err := value(i, row.ary().slice()[i])
			if err != nil {
				return nilValue, false, err
			}
			mrb.AryPush(vals, v)
		}
	}
	return out, true, nil
}
