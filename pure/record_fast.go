package pure

// Records: long chains of small ActiveRecord methods whose answer is one
// lookup.
//
//   - record.association(name), and the readers of belongs_to and has_one
//     when the record is loaded: some twenty methods that return an instance
//     variable.
//   - Reading an attribute. The first read casts the column's value; the cast
//     of Integer, String and Boolean columns is done here, other types cast
//     in Ruby. The value is kept where Rails keeps it.
//   - record.attributes, the same for each column.
//
// Nothing is remembered but the classes: what a record holds is read from its
// own instance variables each time. Whatever is not one of these cases (a
// stale or unloaded association, an attribute that was assigned, a composite
// key, a name the row does not have) runs in Ruby from the start. The classes
// must be as ActiveRecord 8.1 or 8.2 defines them, looked at again whenever
// one changes.
//
// Port of: activerecord 8.1 and 8.2 associations.rb, associations/
// {singular,belongs_to}_association.rb, attribute_methods/read.rb;
// activemodel 8.1 attribute_set/builder.rb (LazyAttributeSet), 8.2
// attribute_set.rb (LazyIndexedAttributeSet: st.slots).

import (
	"sync/atomic"

	"github.com/oruby/oruby/ibis/railsparts"
)

// recordCounts: what Go answered.
var recordCounts struct{ associations, readers, reads, casts, hashes atomic.Uint64 }

type recordState struct {
	init        bool
	constSerial uint32
	ok          bool
	slots       bool // Rails 8.2: railsparts.SlotRows

	associations, read, methods, singular, belongsTo, hasOne, single, set, indexedRow *RClass
	typeInteger, typeString, typeBoolean, typeValue                                   *RClass
	reflections                                                                       [3]*RClass
	uncast, unset                                                                     Value

	guard  classGuard
	types  map[*RClass]recordType
	owners map[*RClass]relClass

	assocCache, attributes, casted, row, ctx, typesIV, indexes, loaded, stale, target, reflection, owner, fkey, name, klass, deprecated,
	values, extraTypes, columnIndexes, deserialize, castM, castValue, readM, readBang MrbSym
}

// recordType is how a type's deserialize is done.
type recordType struct {
	serial uint32
	kind   uint8
}

const (
	castRuby = iota
	castInteger
	castString
	castBoolean
)

func (st *recordState) refresh(mrb *MrbState) bool {
	if st.init && st.constSerial == mrb.constSerial {
		return st.ok
	}
	if !st.init {
		st.init = true
		mrb.internAll([]symName{
			{&st.assocCache, "@association_cache"}, {&st.attributes, "@attributes"}, {&st.casted, "@casted_values"}, {&st.row, "@row"},
			{&st.ctx, "@ctx"}, {&st.typesIV, "@types"}, {&st.indexes, "@indexes"}, {&st.loaded, "@loaded"}, {&st.stale, "@stale_state"},
			{&st.target, "@target"}, {&st.reflection, "@reflection"}, {&st.owner, "@owner"}, {&st.fkey, "@foreign_key"}, {&st.name, "@name"},
			{&st.klass, "@klass"}, {&st.deprecated, "@deprecated"}, {&st.values, "@values"}, {&st.extraTypes, "@additional_types"},
			{&st.columnIndexes, "@column_indexes"}, {&st.deserialize, "deserialize"}, {&st.castM, "cast"}, {&st.castValue, "cast_value"},
			{&st.readM, "_read_attribute"}, {&st.readBang, "_read_attribute!"},
		})
	}
	st.constSerial = mrb.constSerial
	st.ok = false
	st.guard.reset()
	variants, ok := railsPart(railsparts.Records, mrb.railsVersion("ActiveRecord::VERSION") == 81)
	if !ok {
		return false
	}
	st.slots = variants&railsparts.SlotRows != 0
	const ar, am = "ActiveRecord::", "ActiveModel::"
	classes := []struct {
		p *(*RClass)
		n string
	}{
		{&st.read, ar + "AttributeMethods::Read"}, {&st.singular, ar + "Associations::SingularAssociation"},
		{&st.belongsTo, ar + "Associations::BelongsToAssociation"}, {&st.hasOne, ar + "Associations::HasOneAssociation"},
		{&st.reflections[0], ar + "Reflection::BelongsToReflection"}, {&st.reflections[1], ar + "Reflection::HasOneReflection"},
		{&st.reflections[2], ar + "Reflection::HasManyReflection"},
		{&st.typeInteger, am + "Type::Integer"}, {&st.typeString, am + "Type::String"}, {&st.typeBoolean, am + "Type::Boolean"}, {&st.typeValue, am + "Type::Value"},
	}
	get := func(n string) *RClass { c, _ := resolveSnapshotOwner(mrb, n); return c }
	for _, c := range classes {
		if *c.p = get(c.n); *c.p == nil {
			return false
		}
		st.guard.add(*c.p)
	}
	for _, n := range []string{"Associations::Association", "Reflection::AssociationReflection", "Reflection::MacroReflection"} {
		c := get(ar + n)
		if c == nil {
			return false
		}
		st.guard.add(c)
	}
	// modules with much else in them that gems extend
	st.associations, st.methods = get(ar+"Associations"), get(ar+"AttributeMethods")
	deprecation := get(ar + "Associations::Deprecation")
	if st.associations == nil || st.methods == nil || deprecation == nil {
		return false
	}
	sym := mrb.Intern
	st.guard.addMethods(st.associations, sym("association"), sym("association_instance_get"), sym("association_cache"), sym("deprecated_associations_api_guard"))
	st.guard.addMethods(st.methods, sym("attributes"))
	if sc := mrb.ClassOf(deprecation.Value()); sc != nil && sc.tt == MrbTTSClass {
		st.guard.addMethods(sc, sym("guard"))
	}
	if st.slots {
		st.set, st.indexedRow, st.single = get(am+"LazyIndexedAttributeSet"), get(am+"IndexedRow"), get(ar+"Key::Single")
		if st.set == nil || st.indexedRow == nil || st.single == nil {
			return false
		}
		var ok1, ok2 bool
		st.uncast, ok1 = st.set.iv.get(sym("UNCAST"))
		st.unset, ok2 = st.indexedRow.iv.get(sym("UNSET"))
		if !ok1 || !ok2 {
			return false
		}
		st.guard.add(st.single)
	} else {
		st.set, st.indexedRow = get(am+"LazyAttributeSet"), get(ar+"Result::IndexedRow")
		if st.set == nil || st.indexedRow == nil {
			return false
		}
	}
	st.guard.add(st.set, st.indexedRow)
	st.ok = true
	return true
}

// recordsRefresh reports whether the application's Rails is one this file is
// a port of; mrb.record's classes are then set.
func (mrb *MrbState) recordsRefresh() bool { return mrb.record.refresh(mrb) }

func (st *recordState) ready(mrb *MrbState) bool {
	return (st.constSerial == mrb.constSerial && st.ok || st.refresh(mrb)) && st.guard.unpatched()
}

// ---- associations ----

// recordAssociation is record.association(name) for one that was asked for
// before.
func (mrb *MrbState) recordAssociation(rec, name Value) (Value, bool) {
	st := &mrb.record
	if !name.IsSym() || !st.ready(mrb) {
		return nilValue, false
	}
	cache := objIV(rec, st.assocCache)
	if cache.Type() != MrbTTHash {
		return nilValue, false
	}
	a, ok := cache.hash().get(mrb, name)
	if !ok || a.IsNil() {
		return nilValue, false
	}
	recordCounts.associations.Add(1)
	return a, true
}

// recordGuard is deprecated_associations_api_guard(association, name): nil
// for an association that is not deprecated.
func (mrb *MrbState) recordGuard(_, assoc, _ Value) (Value, bool) {
	st := &mrb.record
	if !st.ready(mrb) {
		return nilValue, false
	}
	r := objIV(assoc, st.reflection)
	if r.Type() != MrbTTObject || objIV(r, st.deprecated).Truthy() {
		return nilValue, false
	}
	switch mrb.ClassOf(r) { // not a through association, whose steps may be
	case st.reflections[0], st.reflections[1], st.reflections[2]:
		return nilValue, true
	}
	return nilValue, false
}

// recordReader is association.reader of a belongs_to or has_one that is
// loaded and not stale.
func (mrb *MrbState) recordReader(assoc Value) (Value, bool) {
	st := &mrb.record
	if !st.ready(mrb) || !objIV(assoc, st.loaded).Truthy() {
		return nilValue, false
	}
	target, stale, refl := objIV(assoc, st.target), objIV(assoc, st.stale), objIV(assoc, st.reflection)
	// a Promise is asked for its value; a missing class is an error
	if !target.IsNil() && objIV(target, st.attributes).IsNil() {
		return nilValue, false
	}
	if objIV(refl, st.klass).IsNil() {
		return nilValue, false
	}
	if mrb.ClassOf(assoc) == st.belongsTo {
		owner, key, read := objIV(assoc, st.owner), nilValue, st.readM
		if st.slots {
			k := objIV(assoc, st.fkey)
			if k.Type() != MrbTTObject || mrb.ClassOf(k) != st.single {
				return nilValue, false
			}
			key, read = objIV(k, st.name), st.readBang
		} else {
			key = objIV(refl, st.fkey)
		}
		if key.Type() != MrbTTString || !ownMethods(mrb, &st.owners, mrb.ClassOf(owner), []*RClass{st.read}, read) {
			return nilValue, false
		}
		now, ok := st.readName(mrb, objIV(owner, st.attributes), key)
		if !ok || mrb.exc != nil || now != stale && !sameKey(now, stale) {
			return nilValue, false
		}
	} else if !stale.IsNil() {
		return nilValue, false
	}
	recordCounts.readers.Add(1)
	return target, true
}

// sameKey: two values of a foreign key that are not the same object.
func sameKey(a, b Value) bool {
	x, ok1 := plainStr(a)
	y, ok2 := plainStr(b)
	return ok1 && ok2 && string(x) == string(y)
}

// ---- attributes ----

// readName is set.fetch_value(name): the value, with mrb.exc set when its
// type's cast raised, or false when it is Ruby's to find.
func (st *recordState) readName(mrb *MrbState, set, name Value) (Value, bool) {
	if set.Type() != MrbTTObject || mrb.ClassOf(set) != st.set || name.Type() != MrbTTString {
		return nilValue, false
	}
	if !st.slots {
		return st.readHashed(mrb, set, name)
	}
	idx := objIV(set, st.indexes)
	if idx.Type() != MrbTTHash { // columns the model does not have
		return nilValue, false
	}
	i, ok := idx.hash().get(mrb, name)
	if !ok || !i.IsInt() {
		return nilValue, false
	}
	return st.readSlot(mrb, set, int(i.Int()))
}

// readSlot is set.fetch_value_at(i) of Rails 8.2.
func (st *recordState) readSlot(mrb *MrbState, set Value, i int) (Value, bool) {
	casted := objIV(set, st.casted)
	if casted.Type() != MrbTTArray || i < 0 {
		return nilValue, false
	}
	c := casted.ary().slice()
	if i >= len(c) {
		return nilValue, false
	}
	if c[i] != st.uncast {
		recordCounts.reads.Add(1)
		return c[i], true
	}
	if built := objIV(set, st.attributes); !built.IsNil() {
		if built.Type() != MrbTTArray || !aryEntry(built.ary().slice(), i).IsNil() {
			return nilValue, false
		}
	}
	row, types := objIV(set, st.row), objIV(objIV(set, st.ctx), st.typesIV)
	if row.Type() != MrbTTArray || types.Type() != MrbTTArray || i >= len(row.ary().slice()) || i >= len(types.ary().slice()) {
		return nilValue, false
	}
	raw := row.ary().slice()[i]
	if raw == st.unset {
		return nilValue, false
	}
	v, ok := st.cast(mrb, types.ary().slice()[i], raw)
	if ok && mrb.exc == nil {
		// Ruby code of the cast may have changed the set
		if casted = objIV(set, st.casted); casted.Type() == MrbTTArray && i < len(casted.ary().slice()) {
			mrb.arySet(casted.ary(), i, v)
		}
	}
	return v, ok
}

// readHashed is set.fetch_value(name) of Rails 8.1.
func (st *recordState) readHashed(mrb *MrbState, set, name Value) (Value, bool) {
	built, casted := objIV(set, st.attributes), objIV(set, st.casted)
	if built.Type() != MrbTTHash || casted.Type() != MrbTTHash {
		return nilValue, false
	}
	if a, ok := built.hash().get(mrb, name); ok && a.Truthy() {
		return nilValue, false
	}
	if v, ok := casted.hash().get(mrb, name); ok {
		recordCounts.reads.Add(1)
		return v, true
	}
	raw, ok := st.rawHashed(mrb, objIV(set, st.values), name)
	if !ok {
		return nilValue, false
	}
	t := nilValue
	if extra := objIV(set, st.extraTypes); extra.Type() == MrbTTHash {
		t, ok = extra.hash().get(mrb, name)
	} else {
		return nilValue, false
	}
	if !ok {
		types := objIV(set, st.typesIV)
		if types.Type() != MrbTTHash {
			return nilValue, false
		}
		if t, ok = types.hash().get(mrb, name); !ok {
			return nilValue, false
		}
	}
	v, ok := st.cast(mrb, t, raw)
	if ok && mrb.exc == nil {
		mrb.HashSet(casted, name, v)
	}
	return v, ok
}

// rawHashed is the value of column name in an 8.1 row.
func (st *recordState) rawHashed(mrb *MrbState, values, name Value) (Value, bool) {
	if values.Type() == MrbTTHash {
		return values.hash().get(mrb, name)
	}
	if values.Type() != MrbTTObject || mrb.ClassOf(values) != st.indexedRow {
		return nilValue, false
	}
	idx, row := objIV(values, st.columnIndexes), objIV(values, st.row)
	if idx.Type() != MrbTTHash || row.Type() != MrbTTArray {
		return nilValue, false
	}
	i, ok := idx.hash().get(mrb, name)
	if !ok || !i.IsInt() || i.Int() < 0 || i.Int() >= int64(len(row.ary().slice())) {
		return nilValue, false
	}
	return row.ary().slice()[i.Int()], true
}

// cast is type.deserialize(raw); mrb.exc is set when it raised. False only
// before anything ran.
func (st *recordState) cast(mrb *MrbState, t, raw Value) (Value, bool) {
	if t.Type() != MrbTTObject {
		return nilValue, false
	}
	recordCounts.casts.Add(1)
	switch st.kindOf(mrb, mrb.ClassOf(t)) {
	case castInteger:
		if raw.IsNil() || raw.IsInt() {
			return raw, true
		}
	case castString:
		if raw.IsNil() {
			return raw, true
		}
		if b, ok := plainStr(raw); ok && mrb.ClassOf(raw) == mrb.stringClass {
			v := mrb.StrNewBytes(b)
			mrb.GCProtect(v)
			return v, true
		}
	case castBoolean:
		switch {
		case raw.IsNil(), raw == trueValue, raw == falseValue:
			return raw, true
		case raw.IsInt():
			return BoolValue(raw.Int() != 0), true
		}
	}
	v, err := mrb.FuncallArgv(t, st.deserialize, []Value{raw}, nil)
	if err != nil {
		mrb.RaiseError(err)
		return nilValue, true
	}
	mrb.GCProtect(v)
	return v, true
}

// kindOf tells how class c, a type or an adapter's subclass of one, casts.
func (st *recordState) kindOf(mrb *MrbState, c *RClass) uint8 {
	if k, ok := st.types[c]; ok && k.serial == c.serial {
		return k.kind
	}
	at := func(mid MrbSym) *RClass { _, o := mrb.methodIn(c, mid); return realOwner(o) }
	des, cast, val := at(st.deserialize), at(st.castM), at(st.castValue)
	kind := uint8(castRuby)
	switch {
	case des == st.typeInteger:
		kind = castInteger
	case des == st.typeValue && cast == st.typeValue && val == st.typeString:
		kind = castString
	case des == st.typeValue && cast == st.typeValue && val == st.typeBoolean:
		kind = castBoolean
	}
	if st.types == nil || len(st.types) >= 1024 {
		st.types = map[*RClass]recordType{}
	}
	st.types[c] = recordType{c.serial, kind}
	return kind
}

// recordRead is record._read_attribute(name), and with a "!".
func (mrb *MrbState) recordRead(rec, name Value) (Value, bool) {
	st := &mrb.record
	if !st.ready(mrb) {
		return nilValue, false
	}
	return st.readName(mrb, objIV(rec, st.attributes), name)
}

// recordReadAt is record._read_attribute_at!(slot), which Rails 8.2's
// readers call.
func (mrb *MrbState) recordReadAt(rec, slot Value) (Value, bool) {
	st := &mrb.record
	if !slot.IsInt() || !st.ready(mrb) {
		return nilValue, false
	}
	set := objIV(rec, st.attributes)
	if set.Type() != MrbTTObject || mrb.ClassOf(set) != st.set {
		return nilValue, false
	}
	return st.readSlot(mrb, set, int(slot.Int()))
}

// recordFetch is set.fetch_value(name), and with a "!".
func (mrb *MrbState) recordFetch(set, name Value) (Value, bool) {
	st := &mrb.record
	if !st.ready(mrb) {
		return nilValue, false
	}
	return st.readName(mrb, set, name)
}

// recordAttributes is record.attributes.
func (mrb *MrbState) recordAttributes(rec Value) (Value, bool) {
	st := &mrb.record
	if !st.ready(mrb) {
		return nilValue, false
	}
	return st.toHash(mrb, objIV(rec, st.attributes))
}

// toHash is set.to_hash of a row that has every attribute of the model and
// of which none was assigned or built.
func (st *recordState) toHash(mrb *MrbState, set Value) (Value, bool) {
	if set.Type() != MrbTTObject || mrb.ClassOf(set) != st.set {
		return nilValue, false
	}
	names := nilValue
	if built := objIV(set, st.attributes); st.slots {
		names = objIV(set, st.indexes)
	} else {
		values, types := objIV(set, st.values), objIV(set, st.typesIV)
		if built.Type() != MrbTTHash || built.hash().size() != 0 || types.Type() != MrbTTHash {
			return nilValue, false
		}
		if names = values; values.Type() == MrbTTObject && mrb.ClassOf(values) == st.indexedRow {
			names = objIV(values, st.columnIndexes)
		}
		if names.Type() != MrbTTHash {
			return nilValue, false
		}
		for _, e := range mrb.hashEntries(types.hash()) {
			if e.k.IsUndef() {
				continue
			}
			if _, ok := names.hash().get(mrb, e.k); !ok {
				return nilValue, false
			}
		}
	}
	if names.Type() != MrbTTHash {
		return nilValue, false
	}
	ai := mrb.GCArenaSave()
	n := names.hash().size()
	out := mrb.HashNewCapa(n)
	mrb.GCProtect(out)
	in := mrb.GCArenaSave()
	for i := 0; i < len(mrb.hashEntries(names.hash())); i++ {
		e := mrb.hashEntries(names.hash())[i]
		if e.k.IsUndef() {
			continue
		}
		var v Value
		ok := false
		if !st.slots {
			v, ok = st.readHashed(mrb, set, e.k)
		} else if e.v.IsInt() {
			v, ok = st.readSlot(mrb, set, int(e.v.Int()))
		}
		if !ok {
			mrb.GCArenaRestore(ai)
			return nilValue, false
		}
		if mrb.exc != nil {
			return nilValue, true
		}
		mrb.HashSet(out, e.k, v)
		mrb.GCArenaRestore(in)
	}
	recordCounts.hashes.Add(1)
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(out)
	return out, true
}
