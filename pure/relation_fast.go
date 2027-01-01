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
//   - AssociationScope#scope wraps an association of one step and one key in
//     chains, proxies and an alias tracker to add one condition.
//
// The relations, clauses and Arel nodes are the ones Ruby makes, and nothing
// is kept but which names are plain columns of a model. Whatever is not one of
// these cases runs in Ruby from the start. The classes involved must be as
// ActiveRecord 8.1 or 8.2 defines them, looked at again whenever one changes, and the
// first where of each model, column and kind of value is built by both.
//
// Port of: activerecord 8.1 and 8.2 relation/{merger,query_methods,
// where_clause,predicate_builder}.rb, associations/association.rb,
// association_route.rb (8.2: st.routes).

import (
	"bytes"
	"fmt"
	"os"
	"sync/atomic"

	"github.com/oruby/oruby/ibis/railsparts"
)

const (
	relMaxColumns = 8192 // then the table starts over
)

var (
	// ORUBY_RELATION_CHECK=1 builds every where clause with both and prints
	// what differs
	relCheckAll = os.Getenv("ORUBY_RELATION_CHECK") == "1"
	// relPatched names a patched class that keeps all of this in Ruby
	relPatched atomic.Value
	relCounts  struct{ merges, wheres, checked, targets, scopes, differ atomic.Uint64 }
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
	routes      bool // Rails 8.2: railsparts.AssociationRoutes

	queryMethods, relation, merger, whereClause, builder, metadata, equality, association, collection, singular *RClass
	scopeBuilder, runtimeRefl                                                                                   *RClass
	reflections                                                                                                 [3]*RClass
	route, reverseRoute, queryPredicates                                                                        *RClass // Rails 8.2

	guard classGuard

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
	polyName, arelTable, buildScope, instanceExec, unscoped, reflType, extensions, joinPK, joinFK, readAttr, ivOwner, instance MrbSym
	otherScopes                                                                                                                map[Value]bool // Procs that scopeConditions is not for
	where, extending, having, limit, includes, unscope, order, asyncKey                                                        Value
	attribute                                                                                                                  *RClass // Relation::QueryAttribute

	// Rails 8.2
	valuesForMerge, hasDefaultScope, isQueryPredicates, routeChain, fixedValues, readAttr82, options, ivReferencePairs, ivConstraintPairs MrbSym
	fallbackOrder, originClass, destinationClass                                                                                          Value
}

func (st *relState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		st.lazy = nilValue
		mrb.internAll([]symName{
			{&st.merge, "merge"}, {&st.buildWhere, "build_where_clause"}, {&st.findTarget, "find_target"}, {&st.scope, "scope"},
			{&st.skipCache, "skip_statement_cache?"}, {&st.whereClauseM, "where_clause"}, {&st.whereClauseSet, "where_clause="},
			{&st.extendingValues, "extending_values"}, {&st.values, "values"}, {&st.eqeq, "=="}, {&st.klass, "klass"},
			{&st.scopeAttributes, "scope_attributes?"}, {&st.globalScope, "global_current_scope"}, {&st.defaultScopes, "default_scopes"},
			{&st.aliases, "attribute_aliases"}, {&st.reflectionsM, "_reflections"}, {&st.reflectAssoc, "_reflect_on_association"}, {&st.reflectAggr, "reflect_on_aggregation"},
			{&st.typeFor, "type_for_attribute"}, {&st.aref, "[]"}, {&st.newM, "new"}, {&st.targetScope, "target_scope"},
			{&st.assocScope, "association_scope"}, {&st.violates, "violates_strict_loading?"},
			{&st.ivRelation, "@relation"}, {&st.ivOther, "@other"}, {&st.ivValues, "@values"}, {&st.ivLoaded, "@loaded"},
			{&st.ivArel, "@arel"}, {&st.ivNone, "@none"}, {&st.ivPredicates, "@predicates"},
			{&st.ivBuilder, "@predicate_builder"}, {&st.ivTable, "@table"}, {&st.ivHandlers, "@handlers"}, {&st.ivArelTable, "@arel_table"},
			{&st.ivKlass, "@klass"}, {&st.ivLeft, "@left"}, {&st.ivRight, "@right"}, {&st.ivReflection, "@reflection"},
			{&st.ivDisableJoins, "@disable_joins"}, {&st.ivScope, "@scope"}, {&st.ivActiveRecord, "@active_record"},
			{&st.unscoped, "unscoped"}, {&st.reflType, "type"}, {&st.extensions, "extensions"}, {&st.joinPK, "join_primary_key"},
			{&st.joinFK, "join_foreign_key"}, {&st.readAttr, "_read_attribute"}, {&st.ivOwner, "@owner"},
			{&st.instance, "INSTANCE"}, {&st.polyName, "polymorphic_name"}, {&st.arelTable, "arel_table"},
			{&st.buildScope, "build_scope"}, {&st.instanceExec, "instance_exec"},
			{&st.valuesForMerge, "values_for_merge"}, {&st.hasDefaultScope, "has_default_scope?"}, {&st.isQueryPredicates, "query_predicates?"},
			{&st.routeChain, "association_route_chain"}, {&st.fixedValues, "destination_fixed_values"}, {&st.readAttr82, "read_attr"},
			{&st.options, "options"}, {&st.ivReferencePairs, "@reference_pairs"}, {&st.ivConstraintPairs, "@constraint_pairs"},
		})
		sym := func(n string) Value { return SymbolValue(mrb.Intern(n)) }
		st.includes, st.unscope, st.order = sym("includes"), sym("unscope"), sym("order")
		st.fallbackOrder, st.originClass, st.destinationClass = sym("fallback_order"), sym("origin_class"), sym("destination_class")
		st.where, st.extending, st.having, st.limit, st.asyncKey = sym("where"), sym("extending"), sym("having"), sym("limit"), sym("async")
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	st.ok = false
	st.guard.reset()
	get := func(name string) *RClass { c, _ := resolveSnapshotOwner(mrb, name); return c }
	variants, ok := railsPart(railsparts.Relations, mrb.railsVersion("ActiveRecord::VERSION") == 81)
	if !ok {
		return
	}
	st.routes = variants&railsparts.AssociationRoutes != 0
	st.ivModel = mrb.Intern("@model")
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
			st.guard.add(*c.p)
		}
	}
	// not AbstractReflection: Ransack patches its join_scope, which none of
	// this uses
	for _, n := range []string{"PredicateBuilder::BasicObjectHandler", "Reflection::AssociationReflection", "Reflection::MacroReflection"} {
		c := get(ar + n)
		if c == nil {
			return
		}
		st.guard.add(c)
	}
	if st.routes {
		st.route, st.reverseRoute, st.queryPredicates = get(ar+"AssociationRoute"), get(ar+"AssociationRoute::Reverse"), get(ar+"Type::QueryPredicates")
		if st.route == nil || st.reverseRoute == nil || st.queryPredicates == nil {
			return
		}
		st.guard.add(st.route, st.reverseRoute, st.queryPredicates)
	}
	// these two switch off only relBuildScope
	st.scopeBuilder, st.runtimeRefl = get(ar+"Associations::AssociationScope"), get(ar+"Reflection::RuntimeReflection")
	st.ok = true
}

func (st *relState) unpatched() bool {
	if st.guard.changed() {
		if c := st.guard.look(); c != nil {
			relPatched.Store(c.name)
		}
	}
	return st.guard.clean
}

// relRefresh reports whether the application's Rails is one this file is a
// port of; mrb.rel's classes are then set.
func (mrb *MrbState) relRefresh() bool {
	mrb.rel.refresh(mrb)
	return mrb.rel.ok
}

// ownMethods reports whether cls finds each of mids on one of owners.
func ownMethods(mrb *MrbState, seen *map[*RClass]relClass, cls *RClass, owners []*RClass, mids ...MrbSym) bool {
	if c, ok := (*seen)[cls]; ok && c.serial == cls.serial {
		return c.ok
	}
	ok := true
	for _, mid := range mids {
		_, o := mrb.methodIn(cls, mid)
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
	mids := []MrbSym{st.whereClauseM, st.whereClauseSet, st.extendingValues, st.values, st.valuesForMerge}
	if !st.routes {
		mids = mids[:4]
	}
	return r.Type() == MrbTTObject && ownMethods(mrb, &st.classes, mrb.ClassOf(r), []*RClass{st.queryMethods, st.relation}, mids...)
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
	return p.ary().slice(), true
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
	for _, e := range mrb.hashEntries(vals.hash()) {
		switch {
		case e.k.IsUndef():
		case e.k == st.extending && e.v.Type() == MrbTTArray && len(e.v.ary().slice()) == 0:
		case e.k == st.where:
			theirs = e.v
		default:
			return nilValue, false
		}
	}
	mine := objIV(rel, st.ivValues)
	if vals == mine {
		return rel, true // Rails 8.2: merged into itself, and its values are no copy
	}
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
		!rest.IsNil() && (rest.Type() != MrbTTArray || len(rest.ary().slice()) != 0) || rel.Type() != MrbTTObject || !st.unpatched() {
		return nilValue, false
	}
	n := 0
	for _, e := range mrb.hashEntries(opts.hash()) {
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
	if handlers.Type() != MrbTTArray || len(handlers.ary().slice()) != 5 || meta.Type() != MrbTTObject || mrb.ClassOf(meta) != st.metadata ||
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
	for _, e := range mrb.hashEntries(opts.hash()) {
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
			name = string(key.str().bytes())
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
		if st.routes && mrb.kindOf(mrb.ClassOf(typ), st.queryPredicates) {
			// a type that compares by an SQL expression of its own
			if v, ok := mrb.urlCall(typ, st.isQueryPredicates); !ok || v.Truthy() {
				return give()
			}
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
	if st.routes {
		v, ok := mrb.urlCall(objIV(r, st.ivActiveRecord), st.hasDefaultScope)
		return ok && !v.Truthy()
	}
	v, ok := mrb.urlCall(objIV(r, st.ivActiveRecord), st.defaultScopes)
	return ok && v.Type() == MrbTTArray && len(v.ary().slice()) == 0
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

// relBuildScopeCall is AssociationScope#scope for a belongs_to, has_one or
// has_many with one key and no extensions: the model's unscoped relation with
// the conditions of that key, of the type (as:), and of a scope of its own
// that only sets conditions (Active Storage, Action Text).
//
// routes, of Rails 8.2, are the association's one AssociationRoute, or nil.
func (mrb *MrbState) relBuildScopeCall(builder, a, routes Value) (Value, bool) {
	st := &mrb.rel
	st.refresh(mrb)
	if !st.ok || !st.unpatched() || classPatched(st.scopeBuilder) || classPatched(st.runtimeRefl) || a.Type() != MrbTTObject {
		return nilValue, false
	}
	// a statement being cached has placeholders for values: another builder
	if inst, err := mrb.ConstGet(st.scopeBuilder, st.instance); err != nil || inst != builder {
		return nilValue, false
	}
	r, owner := objIV(a, st.ivReflection), objIV(a, st.ivOwner)
	if r.Type() != MrbTTObject {
		return nilValue, false
	}
	own := objIV(r, st.ivScope)
	if !own.IsNil() && (own.Type() != MrbTTProc || st.otherScopes[own]) {
		return nilValue, false
	}
	kind := mrb.ClassOf(r)
	if kind != st.reflections[0] && kind != st.reflections[1] && kind != st.reflections[2] {
		return nilValue, false
	}
	ai := mrb.GCArenaSave()
	give := func() (Value, bool) { mrb.GCArenaRestore(ai); return nilValue, false }
	klass, ok := mrb.urlCall(a, st.klass)
	if !ok || klass.Type() != MrbTTClass {
		return give()
	}
	typeKey, ok := mrb.urlCall(r, st.reflType)
	if !ok || !typeKey.IsNil() && typeKey.Type() != MrbTTString && !typeKey.IsSym() {
		return give()
	}
	if v, ok := mrb.urlCall(r, st.extensions); !ok || v.Type() != MrbTTArray || len(v.ary().slice()) != 0 {
		return give()
	}
	var key, from Value
	fixed := nilValue
	read := st.readAttr
	if st.routes {
		if key, from, fixed, ok = st.oneRoute(mrb, r, klass, owner, routes); !ok {
			return give()
		}
		typeKey, read = nilValue, st.readAttr82 // the type is one of the fixed values
	} else {
		var ok1, ok2 bool
		key, ok1 = mrb.urlCall(r, st.joinPK, klass)
		from, ok2 = mrb.urlCall(r, st.joinFK)
		if !ok1 || !ok2 {
			return give()
		}
	}
	if key.Type() != MrbTTString || from.Type() != MrbTTString && !from.IsSym() {
		return give()
	}
	value, ok := mrb.urlCall(owner, read, from)
	if !ok {
		return give()
	}
	rel, ok := mrb.urlCall(klass, st.unscoped)
	if !ok || !st.plainRelation(mrb, rel) || objIV(rel, st.ivModel) != klass {
		return give()
	}
	vals := objIV(rel, st.ivValues)
	if vals.Type() != MrbTTHash || vals.basic().frozen {
		return give()
	}
	var preds []Value
	if have, _ := vals.hash().get(mrb, st.where); !have.IsNil() { // the type of a subclass
		ours, ok := st.predicates(mrb, have)
		if !ok {
			return give()
		}
		preds = append(preds, ours...)
	}
	add := func(key, value Value) bool {
		opts := mrb.HashNew()
		mrb.GCProtect(opts)
		mrb.HashSet(opts, key, value)
		clause, ok := mrb.relWhereCall(rel, opts, nilValue)
		if !ok || mrb.exc != nil {
			return false
		}
		more, ok := st.predicates(mrb, clause)
		preds = append(preds, more...)
		return ok
	}
	ok = add(key, value)
	if ok && !typeKey.IsNil() {
		var name Value
		if name, ok = mrb.urlCall(mrb.ClassOf(owner).Value(), st.polyName); ok {
			ok = add(typeKey, name)
		}
	}
	if ok && !fixed.IsNil() {
		for _, e := range mrb.hashEntries(fixed.hash()) {
			ok = ok && (e.k.IsUndef() || add(e.k, e.v))
		}
	}
	if mrb.exc != nil {
		mrb.GCArenaRestore(ai)
		return nilValue, true
	}
	if !ok {
		return give()
	}
	if !own.IsNil() {
		more, ok := st.scopeConditions(mrb, r, klass, owner, own)
		if mrb.exc != nil {
			mrb.GCArenaRestore(ai)
			return nilValue, true
		}
		if !ok {
			// Ruby runs it, this time again
			if st.otherScopes == nil || len(st.otherScopes) >= 4096 {
				st.otherScopes = map[Value]bool{}
			}
			st.otherScopes[own] = true
			return give()
		}
		preds = append(preds, more...)
	}
	if !st.routes {
		mrb.HashSet(vals, st.extending, mrb.AryNew())
	}
	mrb.HashSet(vals, st.where, mrb.newWhereClause(preds))
	if !own.IsNil() { // add_constraints sets these, to nothing
		mrb.HashSet(vals, st.includes, mrb.AryNew())
		mrb.HashSet(vals, st.unscope, mrb.AryNew())
		mrb.HashSet(vals, st.order, mrb.AryNew())
		if st.routes {
			mrb.HashSet(vals, st.fallbackOrder, mrb.AryNew())
		}
	}
	if kind != st.reflections[2] {
		mrb.HashSet(vals, st.limit, IntValue(1))
	}
	relCounts.scopes.Add(1)
	if relCheckAll {
		theirs, err := mrb.FuncallArgv(builder, st.scope, []Value{a, routes}[:1+boolInt(st.routes)], nil)
		if err != nil {
			return mrb.raised(err)
		}
		mrb.GCProtect(theirs)
		if same, ok := mrb.urlCall(vals, st.eqeq, objIV(theirs, st.ivValues)); !ok || !same.Truthy() {
			relCounts.differ.Add(1)
			fmt.Fprintf(os.Stderr, "relation check: Go and Ruby differ for the scope of %s\n", mrb.inspectString(r))
		}
	}
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(rel)
	return rel, true
}

// oneRoute reads the route of association reflection r from owner to klass:
// the one pair of columns that ties a record to its owner, and the values
// that its type column must have. Not ok if there is more to it.
func (st *relState) oneRoute(mrb *MrbState, r, klass, owner, routes Value) (key, from, fixed Value, ok bool) {
	if o, found := mrb.urlCall(r, st.options); !found || o.Type() != MrbTTHash || mrb.HashFetch(o, st.fallbackOrder, nilValue).Truthy() {
		return
	}
	if routes.IsNil() {
		kw := mrb.HashNew()
		mrb.GCProtect(kw)
		mrb.HashSet(kw, st.originClass, mrb.ObjClass(owner).Value())
		mrb.HashSet(kw, st.destinationClass, klass)
		v, err := mrb.FuncallArgvKw(r, st.routeChain, nil, kw, nil)
		if err != nil || mrb.exc != nil {
			mrb.exc = nil
			return
		}
		mrb.GCProtect(v)
		routes = v
	}
	if routes.Type() != MrbTTArray || len(routes.ary().slice()) != 1 {
		return
	}
	route := routes.ary().slice()[0]
	if c := mrb.ClassOf(route); c != st.route && c != st.reverseRoute {
		return
	}
	pairs, more := objIV(route, st.ivReferencePairs), objIV(route, st.ivConstraintPairs)
	if pairs.Type() != MrbTTArray || len(pairs.ary().slice()) != 1 || more.Type() != MrbTTArray || len(more.ary().slice()) != 0 {
		return
	}
	pair := pairs.ary().slice()[0]
	if pair.Type() != MrbTTArray || len(pair.ary().slice()) != 2 {
		return
	}
	from, key = pair.ary().slice()[0], pair.ary().slice()[1]
	fixed, ok = mrb.urlCall(route, st.fixedValues)
	return key, from, fixed, ok && fixed.Type() == MrbTTHash
}

// scopeConditions evaluates an association's own scope, as eval_scope does,
// and answers its conditions; not ok if it sets anything else.
func (st *relState) scopeConditions(mrb *MrbState, r, klass, owner, own Value) ([]Value, bool) {
	table, ok := mrb.urlCall(klass, st.arelTable)
	if !ok {
		return nil, false
	}
	item, ok := mrb.urlCall(r, st.buildScope, table, nilValue, klass)
	if !ok {
		return nil, false
	}
	res, err := mrb.FuncallArgv(item, st.instanceExec, []Value{owner}, own.proc())
	if err != nil {
		mrb.RaiseError(err)
		return nil, false
	}
	if res.Truthy() {
		item = res
		mrb.GCProtect(item)
	}
	if !st.plainRelation(mrb, item) || objIV(item, st.ivNone).Truthy() || objIV(item, st.ivModel) != klass {
		return nil, false
	}
	vals := objIV(item, st.ivValues)
	if vals.Type() != MrbTTHash {
		return nil, false
	}
	var preds []Value
	for _, e := range mrb.hashEntries(vals.hash()) {
		if e.k.IsUndef() {
			continue
		}
		if e.k != st.where {
			return nil, false
		}
		if preds, ok = st.predicates(mrb, e.v); !ok {
			return nil, false
		}
	}
	return preds, true
}
