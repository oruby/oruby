package pure

// ActiveRecord relations: steps that cannot change the result, skipped in Go.
//
//   - Relation::Merger#merge walks some twenty value names. The relation
//     merged in mostly sets nothing (a model without default scopes) or only
//     a where clause.
//   - build_where_clause takes column: value through six passes made for
//     dotted names, associations, aggregations and ranges.
//   - Association#find_target builds the association's scope only to ask
//     whether it eager loads, then runs the statement it has cached.
//
// The relations, clauses and Arel nodes are the ones Ruby makes, and nothing
// is kept but which names are plain columns of a model. Whatever is not one of
// these cases runs in Ruby from the start. The classes involved must be as
// ActiveRecord 8.1 defines them, looked at again whenever one changes, and the
// first where of each model, column and kind of value is built by both.
//
// Port of: activerecord 8.1 relation/{merger,query_methods,where_clause,
// predicate_builder}.rb, associations/association.rb.

import (
	"bytes"
	"fmt"
	"os"
	"sync/atomic"
)

const (
	relIdiomName  = "activerecord: Merger#merge, build_where_clause, find_target (plain)"
	relMaxColumns = 8192 // then the table starts over
)

var (
	relSkipped = idiomSkipped(relIdiomName)
	// ORUBY_RELATION_CHECK=1 builds every where clause with both and prints
	// what differs
	relCheckAll = os.Getenv("ORUBY_RELATION_CHECK") == "1"
	// relPatched names a patched class that keeps all of this in Ruby
	relPatched atomic.Value
	relCounts  struct{ merges, wheres, checked, targets, differ atomic.Uint64 }
)

// relColumn: name is a plain column of model for values of kind.
type relColumn struct {
	model *RClass
	name  string
	kind  Type
}

type relColumnSeen struct {
	gen uint32 // relModel.gen
	ok  bool
}

// relModel is what a model's columns were judged by. Rails replaces the
// tables of aliases and associations when one is added; gen counts that.
type relModel struct {
	serial               uint32
	aliases, reflections Value
	naliases, nreflect   int
	gen                  uint32
}

type relClass struct {
	serial uint32
	ok     bool
}

type relState struct {
	init        bool
	constSerial uint32
	ok          bool

	queryMethods, relation, merger, whereClause, builder, metadata, equality, association, collection, singular *RClass
	reflections                                                                                                 [3]*RClass

	watch []urlWatch
	clean bool

	classes map[*RClass]relClass // relations that keep Relation's own methods
	assocs  map[*RClass]relClass // the same for associations
	columns map[relColumn]relColumnSeen
	models  map[*RClass]*relModel
	gen     uint32

	// lazy is the association whose find_target has begun in context lazyIn
	// and will not use the scope it asks for. Its first scope call takes it.
	lazy   Value
	lazyIn *Context

	merge, buildWhere, findTarget, scope, skipCache, whereClauseM, whereClauseSet, extendingValues, values, eqeq,
	klass, scopeAttributes, globalScope, defaultScopes, aliases, reflectionsM, reflectAssoc, reflectAggr, typeFor, aref, newM,
	targetScope, assocScope, violates MrbSym
	ivRelation, ivOther, ivValues, ivLoaded, ivArel, ivNone, ivPredicates, ivModel, ivBuilder, ivTable, ivHandlers, ivArelTable,
	ivKlass, ivLeft, ivRight, ivReflection, ivDisableJoins, ivScope, ivActiveRecord MrbSym
	where, extending, having, asyncKey Value
	attribute                          *RClass // Relation::QueryAttribute
}

func (st *relState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		st.lazy = nilValue
		for _, s := range []struct {
			p *MrbSym
			n string
		}{
			{&st.merge, "merge"}, {&st.buildWhere, "build_where_clause"}, {&st.findTarget, "find_target"}, {&st.scope, "scope"},
			{&st.skipCache, "skip_statement_cache?"}, {&st.whereClauseM, "where_clause"}, {&st.whereClauseSet, "where_clause="},
			{&st.extendingValues, "extending_values"}, {&st.values, "values"}, {&st.eqeq, "=="}, {&st.klass, "klass"},
			{&st.scopeAttributes, "scope_attributes?"}, {&st.globalScope, "global_current_scope"}, {&st.defaultScopes, "default_scopes"},
			{&st.aliases, "attribute_aliases"}, {&st.reflectionsM, "_reflections"}, {&st.reflectAssoc, "_reflect_on_association"}, {&st.reflectAggr, "reflect_on_aggregation"},
			{&st.typeFor, "type_for_attribute"}, {&st.aref, "[]"}, {&st.newM, "new"}, {&st.targetScope, "target_scope"},
			{&st.assocScope, "association_scope"}, {&st.violates, "violates_strict_loading?"},
			{&st.ivRelation, "@relation"}, {&st.ivOther, "@other"}, {&st.ivValues, "@values"}, {&st.ivLoaded, "@loaded"},
			{&st.ivArel, "@arel"}, {&st.ivNone, "@none"}, {&st.ivPredicates, "@predicates"}, {&st.ivModel, "@model"},
			{&st.ivBuilder, "@predicate_builder"}, {&st.ivTable, "@table"}, {&st.ivHandlers, "@handlers"}, {&st.ivArelTable, "@arel_table"},
			{&st.ivKlass, "@klass"}, {&st.ivLeft, "@left"}, {&st.ivRight, "@right"}, {&st.ivReflection, "@reflection"},
			{&st.ivDisableJoins, "@disable_joins"}, {&st.ivScope, "@scope"}, {&st.ivActiveRecord, "@active_record"},
		} {
			*s.p = mrb.Intern(s.n)
		}
		sym := func(n string) Value { return SymbolValue(mrb.Intern(n)) }
		st.where, st.extending, st.having, st.asyncKey = sym("where"), sym("extending"), sym("having"), sym("async")
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	st.ok, st.clean, st.watch = false, false, nil
	get := func(name string) *RClass { c, _ := resolveSnapshotOwner(mrb, name); return c }
	v := get("ActiveRecord::VERSION")
	if v == nil {
		return
	}
	major, _ := v.iv.get(mrb.Intern("MAJOR"))
	minor, _ := v.iv.get(mrb.Intern("MINOR"))
	if !major.IsInt() || major.Int() != 8 || !minor.IsInt() || minor.Int() != 1 {
		return
	}
	const ar = "ActiveRecord::"
	for _, c := range []struct {
		p     **RClass
		n     string
		watch bool
	}{
		{&st.queryMethods, ar + "QueryMethods", true}, {&st.relation, ar + "Relation", true}, {&st.merger, ar + "Relation::Merger", true},
		{&st.whereClause, ar + "Relation::WhereClause", true}, {&st.builder, ar + "PredicateBuilder", true},
		{&st.metadata, ar + "TableMetadata", true}, {&st.equality, "Arel::Nodes::Equality", true},
		{&st.attribute, ar + "Relation::QueryAttribute", false},
		{&st.association, ar + "Associations::Association", true}, {&st.collection, ar + "Associations::CollectionAssociation", true},
		{&st.singular, ar + "Associations::SingularAssociation", true},
		{&st.reflections[0], ar + "Reflection::BelongsToReflection", true}, {&st.reflections[1], ar + "Reflection::HasOneReflection", true},
		{&st.reflections[2], ar + "Reflection::HasManyReflection", true},
	} {
		if *c.p = get(c.n); *c.p == nil {
			return
		}
		if c.watch {
			st.watch = append(st.watch, urlWatch{c: *c.p, serial: (*c.p).serial - 1})
		}
	}
	// not AbstractReflection: Ransack patches its join_scope, which none of
	// this uses
	for _, n := range []string{"PredicateBuilder::BasicObjectHandler", "Reflection::AssociationReflection", "Reflection::MacroReflection"} {
		c := get(ar + n)
		if c == nil {
			return
		}
		st.watch = append(st.watch, urlWatch{c: c, serial: c.serial - 1})
	}
	st.ok = true
}

func (st *relState) unpatched() bool {
	for i := range st.watch {
		if w := &st.watch[i]; w.serial != w.c.serial {
			st.clean = true
			for j := range st.watch {
				st.watch[j].serial = st.watch[j].c.serial
				if c := st.watch[j].c; arelPatched(c) {
					st.clean = false
					relPatched.Store(c.name)
				}
			}
			break
		}
	}
	return st.clean
}

const (
	relMerge uint8 = iota + 1
	relWhere
	relFindTarget
	relScope
	relSkipCache
)

// relPick names the part of this file that stands in for method mid, found on
// owner for receivers of class cls (0: none).
func (mrb *MrbState) relPick(cls, owner *RClass, mid MrbSym) uint8 {
	st := &mrb.rel
	if st.init && mid != st.merge && mid != st.buildWhere && mid != st.findTarget && mid != st.scope && mid != st.skipCache || idiomsOff || relSkipped {
		return 0
	}
	st.refresh(mrb)
	if !st.ok {
		return 0
	}
	switch ro := realOwner(owner); mid {
	case st.merge:
		if cls == st.merger && ro == cls {
			return relMerge
		}
	case st.buildWhere:
		if ro == st.queryMethods {
			return relWhere
		}
	case st.findTarget:
		if ro == st.association || ro == st.singular {
			return relFindTarget
		}
	case st.scope:
		if ro == st.association || ro == st.collection {
			return relScope
		}
	case st.skipCache:
		if ro == st.association {
			return relSkipCache
		}
	}
	return 0
}

// ownMethods reports whether cls finds each of mids on one of owners.
func ownMethods(mrb *MrbState, seen *map[*RClass]relClass, cls *RClass, owners []*RClass, mids ...MrbSym) bool {
	if c, ok := (*seen)[cls]; ok && c.serial == cls.serial {
		return c.ok
	}
	ok := true
	for _, mid := range mids {
		_, o := mrb.FindMethod(cls, mid)
		o = realOwner(o)
		found := false
		for _, w := range owners {
			found = found || o == w
		}
		ok = ok && o != nil && found
	}
	if *seen == nil || len(*seen) >= 4096 {
		*seen = map[*RClass]relClass{}
	}
	(*seen)[cls] = relClass{cls.serial, ok}
	return ok
}

func (st *relState) plainRelation(mrb *MrbState, r Value) bool {
	return r.Type() == MrbTTObject && ownMethods(mrb, &st.classes, mrb.ClassOf(r), []*RClass{st.queryMethods, st.relation},
		st.whereClauseM, st.whereClauseSet, st.extendingValues, st.values)
}

// predicates are WhereClause c's, or ok false.
func (st *relState) predicates(mrb *MrbState, c Value) ([]Value, bool) {
	if c.Type() != MrbTTObject || mrb.ClassOf(c) != st.whereClause {
		return nil, false
	}
	p := objIV(c, st.ivPredicates)
	if p.Type() != MrbTTArray {
		return nil, false
	}
	return p.ary().a, true
}

func (mrb *MrbState) newWhereClause(preds []Value) Value {
	st := &mrb.rel
	list := mrb.AryNewFrom(preds)
	mrb.GCProtect(list)
	c := mrb.allocObject(st.whereClause)
	mrb.GCProtect(c)
	mrb.ivSetBasic(c.basic(), st.ivPredicates, list)
	return c
}

// relMergeCall is Merger#merge when the relation merged in sets nothing, or
// only conditions.
func (mrb *MrbState) relMergeCall(m Value) (Value, bool) {
	st := &mrb.rel
	st.refresh(mrb)
	if !st.ok || !st.unpatched() || m.Type() != MrbTTObject {
		return nilValue, false
	}
	rel, other, vals := objIV(m, st.ivRelation), objIV(m, st.ivOther), objIV(m, st.ivValues)
	if vals.Type() != MrbTTHash || !st.plainRelation(mrb, rel) || !st.plainRelation(mrb, other) || objIV(other, st.ivNone).Truthy() {
		return nilValue, false
	}
	theirs := nilValue
	for _, e := range vals.hash().ents {
		switch {
		case e.k.IsUndef():
		case e.k == st.extending && e.v.Type() == MrbTTArray && len(e.v.ary().a) == 0:
		case e.k == st.where:
			theirs = e.v
		default:
			return nilValue, false
		}
	}
	mine := objIV(rel, st.ivValues)
	if mine.Type() != MrbTTHash || mine.basic().frozen || objIV(rel, st.ivLoaded).Truthy() || objIV(rel, st.ivArel).Truthy() {
		return nilValue, false
	}
	if _, ok := mine.hash().get(mrb, st.having); ok {
		return nilValue, false
	}
	have, _ := mine.hash().get(mrb, st.where)
	var ours, add []Value
	ok1, ok2 := true, true
	if !have.IsNil() {
		ours, ok1 = st.predicates(mrb, have)
	}
	if !theirs.IsNil() {
		add, ok2 = st.predicates(mrb, theirs)
	}
	if !ok1 || !ok2 {
		return nilValue, false
	}
	// WhereClause#merge: ours without the columns theirs mentions | theirs,
	// where | also drops a repeated predicate
	switch {
	case len(add) == 0 && len(ours) <= 1:
	case len(ours) == 0 && len(add) == 1:
		mrb.HashSet(mine, st.where, mrb.newWhereClause(add))
	case len(add) == 0:
		return nilValue, false
	default:
		if have.IsNil() {
			have = mrb.newWhereClause(nil)
		}
		c, err := mrb.FuncallArgv(have, st.merge, []Value{theirs}, nil)
		if err != nil {
			return mrb.RaiseError(err), true
		}
		mrb.GCProtect(c)
		if p, ok := st.predicates(mrb, c); ok && len(p) > 0 {
			mrb.HashSet(mine, st.where, c)
		}
	}
	relCounts.merges.Add(1)
	return rel, true
}

// plainColumn reports whether name is a column of model that where takes as
// it is: no alias, association or aggregation, and no table in it.
func (st *relState) plainColumn(mrb *MrbState, model Value, name []byte) bool {
	if len(name) == 0 || bytes.IndexByte(name, '.') >= 0 {
		return false
	}
	sym := SymbolValue(mrb.Intern(string(name)))
	al, ok1 := mrb.urlCall(model, st.aliases)
	as, ok2 := mrb.urlCall(model, st.reflectAssoc, sym)
	ag, ok3 := mrb.urlCall(model, st.reflectAggr, sym)
	if !ok1 || !ok2 || !ok3 || al.Type() != MrbTTHash || !as.IsNil() || !ag.IsNil() {
		return false
	}
	s := mrb.StrNewBytes(name)
	mrb.GCProtect(s)
	_, ok := al.hash().get(mrb, s)
	return !ok
}

// modelGen is the number of model's current state (relModel).
func (st *relState) modelGen(mrb *MrbState, model Value) (uint32, bool) {
	al, ok1 := mrb.urlCall(model, st.aliases)
	rf, ok2 := mrb.urlCall(model, st.reflectionsM)
	if !ok1 || !ok2 || al.Type() != MrbTTHash || rf.Type() != MrbTTHash {
		return 0, false
	}
	now := relModel{model.Class().serial, al, rf, al.hash().size(), rf.hash().size(), 0}
	m := st.models[model.Class()]
	if m == nil {
		if st.models == nil || len(st.models) >= 4096 {
			st.models = map[*RClass]*relModel{}
		}
		m = &relModel{}
		st.models[model.Class()] = m
	}
	if now.gen = m.gen; now != *m {
		st.gen++
		now.gen = st.gen
		*m = now
	}
	return m.gen, true
}

// relWhereCall is rel.build_where_clause(opts, rest) for columns with a
// number, String, Symbol, true, false or nil.
func (mrb *MrbState) relWhereCall(rel, opts, rest Value) (Value, bool) {
	st := &mrb.rel
	st.refresh(mrb)
	if !st.ok || opts.Type() != MrbTTHash || opts.basic().classID != classIDOf(mrb.hashClass) ||
		!rest.IsNil() && (rest.Type() != MrbTTArray || len(rest.ary().a) != 0) || rel.Type() != MrbTTObject || !st.unpatched() {
		return nilValue, false
	}
	n := 0
	for _, e := range opts.hash().ents {
		if e.k.IsUndef() {
			continue
		}
		if n++; n > 8 || !e.k.IsSym() && (e.k.Type() != MrbTTString || e.k.basic().classID != classIDOf(mrb.stringClass)) {
			return nilValue, false
		}
		switch v := e.v; {
		case v.IsNil(), v.IsInt(), v.IsSym(), v == trueValue, v == falseValue:
		case v.Type() == MrbTTString && v.basic().classID == classIDOf(mrb.stringClass):
		default:
			return nilValue, false
		}
	}
	model, builder := objIV(rel, st.ivModel), objIV(rel, st.ivBuilder)
	if n == 0 || model.Type() != MrbTTClass || builder.Type() != MrbTTObject || mrb.ClassOf(builder) != st.builder {
		return nilValue, false
	}
	// PredicateBuilder's own five handlers: a scalar goes to
	// BasicObjectHandler, which is what force_equality? does too
	handlers, meta := objIV(builder, st.ivHandlers), objIV(builder, st.ivTable)
	if handlers.Type() != MrbTTArray || len(handlers.ary().a) != 5 || meta.Type() != MrbTTObject || mrb.ClassOf(meta) != st.metadata ||
		objIV(meta, st.ivKlass) != model {
		return nilValue, false
	}
	table := objIV(meta, st.ivArelTable)
	if table.IsNil() {
		return nilValue, false
	}
	ai := mrb.GCArenaSave()
	give := func() (Value, bool) { mrb.GCArenaRestore(ai); return nilValue, false }
	var room [8]Value
	preds := room[:0]
	mc := model.Class()
	gen, ok := st.modelGen(mrb, model)
	if !ok {
		return give()
	}
	verify := relCheckAll
	var fresh []relColumn
	var pairs [8]urlOpt
	n = 0
	for _, e := range opts.hash().ents {
		if !e.k.IsUndef() {
			pairs[n] = urlOpt{e.k, e.v}
			n++
		}
	}
	for _, p := range pairs[:n] {
		var name string
		key := p.k
		if key.IsSym() {
			name = mrb.SymString(key.Sym())
			key = mrb.StrNew(name)
			mrb.GCProtect(key)
		} else {
			name = string(key.str().b)
		}
		col := relColumn{mc, name, p.v.Type()}
		if p.v.IsNil() {
			col.kind = MrbTTUndef
		}
		seen, known := st.columns[col]
		if !known || seen.gen != gen {
			if !st.plainColumn(mrb, model, []byte(name)) {
				st.sawColumn(col, gen, false)
				return give()
			}
			fresh, verify = append(fresh, col), true
		} else if !seen.ok {
			return give()
		}
		typ, ok1 := mrb.urlCall(table, st.typeFor, key)
		if !ok1 {
			return give()
		}
		attr, ok2 := mrb.urlCall(table, st.aref, key)
		if !ok2 {
			return give()
		}
		bind, ok3 := mrb.urlCall(st.attribute.Value(), st.newM, key, p.v, typ)
		if !ok3 {
			return give()
		}
		eq := mrb.allocObject(st.equality)
		mrb.GCProtect(eq)
		mrb.ivSetBasic(eq.basic(), st.ivLeft, attr)
		mrb.ivSetBasic(eq.basic(), st.ivRight, bind)
		preds = append(preds, eq)
	}
	res := mrb.newWhereClause(preds)
	if verify {
		theirs, err := mrb.FuncallArgv(rel, st.buildWhere, []Value{opts, mrb.AryNewFrom(nil)}, nil)
		if err != nil {
			mrb.GCArenaRestore(ai)
			return mrb.RaiseError(err), true
		}
		mrb.GCProtect(theirs)
		same, ok := mrb.urlCall(res, st.eqeq, theirs)
		ok = ok && same.Truthy()
		for _, col := range fresh {
			st.sawColumn(col, gen, ok)
		}
		relCounts.checked.Add(1)
		if !ok {
			relCounts.differ.Add(1)
			if relCheckAll {
				fmt.Fprintf(os.Stderr, "relation check: Go and Ruby differ for %s.where(%s)\n", mrb.ClassName(mc), mrb.inspectString(opts))
			}
		}
		res = theirs
	} else {
		relCounts.wheres.Add(1)
	}
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(res)
	return res, true
}

func (st *relState) sawColumn(c relColumn, gen uint32, ok bool) {
	if st.columns == nil || len(st.columns) >= relMaxColumns {
		st.columns = map[relColumn]relColumnSeen{}
	}
	st.columns[c] = relColumnSeen{gen, ok}
}

// relLazyScope reports whether association a's find_target will run its
// cached statement whatever the scope holds: skip_statement_cache? without
// building one. A scope that eager loads needs an association, a default or
// a current scope to ask for it.
func (mrb *MrbState) relLazyScope(a Value) bool {
	st := &mrb.rel
	st.refresh(mrb)
	if !st.ok || a.Type() != MrbTTObject || !st.unpatched() || objIV(a, st.ivDisableJoins).Truthy() ||
		!ownMethods(mrb, &st.assocs, mrb.ClassOf(a), []*RClass{st.association, st.collection, st.singular}, st.scope, st.skipCache,
			st.targetScope, st.assocScope, st.violates, st.findTarget) {
		return false
	}
	r := objIV(a, st.ivReflection)
	if r.Type() != MrbTTObject || !objIV(r, st.ivScope).IsNil() {
		return false
	}
	if c := mrb.ClassOf(r); c != st.reflections[0] && c != st.reflections[1] && c != st.reflections[2] {
		return false
	}
	ai := mrb.GCArenaSave()
	defer mrb.GCArenaRestore(ai)
	klass, ok := mrb.urlCall(a, st.klass)
	if !ok || klass.Type() != MrbTTClass {
		return false
	}
	if v, ok := mrb.urlCall(klass, st.scopeAttributes); !ok || v.Truthy() {
		return false
	}
	if v, ok := mrb.urlCall(klass, st.globalScope); !ok || !v.IsNil() {
		return false
	}
	v, ok := mrb.urlCall(objIV(r, st.ivActiveRecord), st.defaultScopes)
	return ok && v.Type() == MrbTTArray && len(v.ary().a) == 0
}

// relFindTargetCall is a.find_target, or a.find_target(async: v) unless v is
// undef, without the unused scope.
func (mrb *MrbState) relFindTargetCall(a, async Value) (Value, bool) {
	st := &mrb.rel
	if !mrb.relLazyScope(a) {
		return nilValue, false
	}
	kw := nilValue
	if !async.IsUndef() {
		kw = mrb.HashNew()
		mrb.GCProtect(kw)
		mrb.HashSet(kw, st.asyncKey, async)
	}
	c := mrb.c
	st.lazy, st.lazyIn = a, c
	res, err := mrb.FuncallArgvKw(a, st.findTarget, nil, kw, nil)
	if st.lazy == a && st.lazyIn == c {
		st.lazy, st.lazyIn = nilValue, nil // it raised first
	}
	if err != nil {
		return mrb.RaiseError(err), true
	}
	mrb.GCProtect(res)
	relCounts.targets.Add(1)
	return res, true
}

// relScopeCall is find_target's scope: nil, which only its
// skip_statement_cache? sees (a scope is never nil otherwise).
func (mrb *MrbState) relScopeCall(a Value) (Value, bool) {
	st := &mrb.rel
	if st.lazyIn == nil || st.lazyIn != mrb.c || st.lazy != a {
		return nilValue, false
	}
	st.lazy, st.lazyIn = nilValue, nil
	return nilValue, true
}

func (mrb *MrbState) relSkipCacheCall(scope Value) (Value, bool) {
	return falseValue, scope.IsNil()
}

func pickRelation(mrb *MrbState, s *idiomSite) invoker {
	switch mrb.relPick(s.cls, s.owner, s.mid) {
	case relMerge:
		if s.argc == 0 {
			return invokeRelMerge
		}
	case relWhere:
		if s.argc == 1 || s.argc == 2 {
			return invokeRelWhere
		}
	case relFindTarget:
		if s.argc == 0 || s.argc == 1<<4 {
			return invokeRelFindTarget
		}
	case relScope:
		if s.argc == 0 {
			return invokeRelScope
		}
	case relSkipCache:
		if s.argc == 1 {
			return invokeRelSkipCache
		}
	}
	return nil
}

// relDone ends an invoker: v, if ok, else the Ruby method.
func relDone(mrb *MrbState, cc *callCache, a int, recv, v Value, ok bool) int {
	if ok {
		if mrb.exc != nil {
			return stRaise
		}
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = v
		return stNext
	}
	return fallbackErbInvoker(mrb, cc, a, recv)
}

func invokeRelMerge(mrb *MrbState, cc *callCache, a int, recv Value) int {
	v, ok := mrb.relMergeCall(recv)
	return relDone(mrb, cc, a, recv, v, ok)
}

func invokeRelWhere(mrb *MrbState, cc *callCache, a int, recv Value) int {
	regs := mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a:]
	rest := nilValue
	if cc.argc == 2 {
		rest = regs[2]
	}
	v, ok := mrb.relWhereCall(recv, regs[1], rest)
	return relDone(mrb, cc, a, recv, v, ok)
}

func invokeRelScope(mrb *MrbState, cc *callCache, a int, recv Value) int {
	v, ok := mrb.relScopeCall(recv)
	return relDone(mrb, cc, a, recv, v, ok)
}

func invokeRelSkipCache(mrb *MrbState, cc *callCache, a int, recv Value) int {
	v, ok := mrb.relSkipCacheCall(mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a+1])
	return relDone(mrb, cc, a, recv, v, ok)
}

func invokeRelFindTarget(mrb *MrbState, cc *callCache, a int, recv Value) int {
	regs := mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a:]
	if cc.argc == 0 {
		v, ok := mrb.relFindTargetCall(recv, undefValue)
		return relDone(mrb, cc, a, recv, v, ok)
	}
	if regs[1] == mrb.rel.asyncKey {
		if v, ok := mrb.relFindTargetCall(recv, regs[2]); ok {
			return relDone(mrb, cc, a, recv, v, true)
		}
	}
	return invokeKwFallback(mrb, cc, a)
}

// invokeKwFallback is fallbackErbInvoker for a site with literal keywords.
func invokeKwFallback(mrb *MrbState, cc *callCache, a int) int {
	if idiomCounting {
		mrb.countIdiomFallback()
	}
	kind := sendNormal
	if cc.m.Vis != VisPublic {
		kind = sendSelf
	}
	return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), false, nil, cc)
}
