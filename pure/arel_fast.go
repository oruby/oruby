package pure

// Arel to SQL in Go: Arel::Visitors::ToSql#compile(node, collector) for a
// SELECT and the collector a prepared statement uses (Collectors::Composite
// of an SQLString and a Bind).
//
// The walk reads the Arel tree and builds the SQL and the bind list on the
// side. It changes no Ruby object, so at anything it does not know (a node
// class, a visitor method some adapter or gem overrides, an odd value) it
// gives up and the Ruby visitor compiles the query from the start.
//
// Two guards keep the answer Rails' own:
//   - each visit method the walk stands in for must be the one ToSql defines
//     (or one of the few adapter overrides handled here), looked up again
//     when the visitor's class changes, and none of the Arel classes
//     involved may have had a method redefined or a module prepended;
//   - the first query of every shape (the node kinds and the branches taken)
//     is compiled by both, and only a shape for which SQL, binds and flags
//     agreed is compiled by Go alone afterwards. This checks the mechanism,
//     not a cache: every query's SQL is built anew.
//
// Port of: activerecord 8.1 and 8.2 lib/arel/visitors/{visitor,to_sql}.rb and
// lib/arel/collectors/{composite,sql_string,bind}.rb. Other versions of
// ActiveRecord run in Ruby.

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/oruby/oruby/ibis/railsparts"
)

const (
	arelUnknown uint8 = iota
	arelSelect
	arelJoinSource
	arelTable
	arelTableAlias
	arelAttribute
	arelSQLLiteral
	arelBoundSQL
	arelEquality
	arelNotEqual
	arelInfix // left, separator, right
	arelIn
	arelNotIn
	arelHomogeneousIn
	arelNary // children joined by a separator
	arelGrouping
	arelPrefix // text, then the expression
	arelSuffix // the expression, then text
	arelJoin
	arelAggregate
	arelText
	arelBindParam
	arelBindAttr
	arelInteger
	arelArray
)

// arelVisits maps the visit methods the walk knows to what it does.
var arelVisits = map[string]struct {
	kind uint8
	text string
}{
	"visit_Arel_Nodes_SelectStatement": {arelSelect, ""},
	"visit_Arel_Nodes_JoinSource":      {arelJoinSource, ""},
	"visit_Arel_Table":                 {arelTable, ""},
	"visit_Arel_Nodes_TableAlias":      {arelTableAlias, ""},
	"visit_Arel_Attributes_Attribute":  {arelAttribute, ""},
	"visit_Arel_Nodes_SqlLiteral":      {arelSQLLiteral, ""},
	"visit_Arel_Nodes_BoundSqlLiteral": {arelBoundSQL, ""},
	"visit_Arel_Nodes_Equality":        {arelEquality, ""},
	"visit_Arel_Nodes_NotEqual":        {arelNotEqual, ""},
	"visit_Arel_Nodes_As":              {arelInfix, " AS "},
	"visit_Arel_Nodes_Between":         {arelInfix, " BETWEEN "},
	"visit_Arel_Nodes_In":              {arelIn, " IN ("},
	"visit_Arel_Nodes_NotIn":           {arelNotIn, " NOT IN ("},
	"visit_Arel_Nodes_HomogeneousIn":   {arelHomogeneousIn, ""},
	"visit_Arel_Nodes_And":             {arelNary, " AND "},
	"visit_Arel_Nodes_Or":              {arelNary, " OR "},
	"visit_Arel_Nodes_Grouping":        {arelGrouping, ""},
	"visit_Arel_Nodes_On":              {arelPrefix, "ON "},
	"visit_Arel_Nodes_Limit":           {arelPrefix, "LIMIT "},
	"visit_Arel_Nodes_Offset":          {arelPrefix, "OFFSET "},
	"visit_Arel_Nodes_Lock":            {arelPrefix, ""},
	"visit_Arel_Nodes_Group":           {arelPrefix, ""},
	"visit_Arel_Nodes_Ascending":       {arelSuffix, " ASC"},
	"visit_Arel_Nodes_Descending":      {arelSuffix, " DESC"},
	"visit_Arel_Nodes_NullsFirst":      {arelSuffix, " NULLS FIRST"},
	"visit_Arel_Nodes_NullsLast":       {arelSuffix, " NULLS LAST"},
	"visit_Arel_Nodes_InnerJoin":       {arelJoin, "INNER JOIN "},
	"visit_Arel_Nodes_OuterJoin":       {arelJoin, "LEFT OUTER JOIN "},
	"visit_Arel_Nodes_RightOuterJoin":  {arelJoin, "RIGHT OUTER JOIN "},
	"visit_Arel_Nodes_FullOuterJoin":   {arelJoin, "FULL OUTER JOIN "},
	"visit_Arel_Nodes_Count":           {arelAggregate, "COUNT("},
	"visit_Arel_Nodes_Sum":             {arelAggregate, "SUM("},
	"visit_Arel_Nodes_Max":             {arelAggregate, "MAX("},
	"visit_Arel_Nodes_Min":             {arelAggregate, "MIN("},
	"visit_Arel_Nodes_Avg":             {arelAggregate, "AVG("},
	"visit_Arel_Nodes_Distinct":        {arelText, "DISTINCT"},
	"visit_Arel_Nodes_True":            {arelText, "TRUE"},
	"visit_Arel_Nodes_False":           {arelText, "FALSE"},
	"visit_Arel_Nodes_BindParam":       {arelBindParam, ""},
	"visit_ActiveModel_Attribute":      {arelBindAttr, ""},
	"visit_Integer":                    {arelInteger, ""},
	"visit_Array":                      {arelArray, ""},
}

// arelHelpers are the visitor's own methods the walk replaces besides the
// visits: all must be ToSql's (compile, visit and accept Visitor's too).
var arelHelpers = []string{
	"compile", "accept", "visit", "visit_Arel_Nodes_SelectCore", "visit_Arel_Nodes_SelectOptions",
	"collect_nodes_for", "collect_optimizer_hints", "maybe_visit", "inject_join", "unboundable?",
	"aggregate", "quote_table_name", "quote_column_name",
}

// arelClass is what the walk knows of a class it met, while serial holds.
type arelClass struct {
	kind       uint8
	node       bool // Arel.arel_node?
	unbound    bool // responds to unboundable?
	ownNil     bool // has a nil? of its own
	comparison bool // responds to comparison_expression (Rails 8.2)
	serial     uint32
	id         uint32 // in the shape
	text       string
	needsLimit bool // SQLite's SelectStatement: OFFSET without LIMIT adds one
	needsRight bool // PostgreSQL's InnerJoin: CROSS JOIN without a condition
}

type arelState struct {
	init        bool
	constSerial uint32
	version     bool // the build found it to fit, or ActiveRecord 8.1

	toSQL, visitor, composite, sqlString, bind *RClass
	node, attribute, sqlLiteral                *RClass
	pg, sqlite, plainString                    *RClass

	// the visitor class the tables below are for
	cls       *RClass
	clsSerial uint32
	usable    bool
	lastID    uint32
	numbered  bool // $1, $2 (PostgreSQL) instead of ?
	classes   map[*RClass]*arelClass
	shapes    map[uint64]bool // true: Go alone; false: Ruby

	// quoted names of the connection class conn
	conn, connMeta             *RClass
	connSerial, connMetaSerial uint32
	tables, columns            map[string]string

	buf   []byte
	binds []Value
	busy  bool

	compile, unboundable, ivUnboundable, nilQ, casted, procForBinds, castBound, quoteTable, quoteColumn, quoteValue,
	left, right, expr, children, cores, orders, limit, offset, lock, with, expressions, distinct,
	projections, wheres, groups, havings, windows, source, setQuantifier, hints, comment,
	name, tableAlias, relation, attrName, value, retryable, preparable, str, bindIndex, bindsIV, connection,
	placeholders, positional, named, typ, in, bindBlock, comparison, leftName, callName MrbSym
}

const arelMaxShapes = 4096

// arelCounts: queries Go compiled alone, compiled by both, left to Ruby,
// and shapes for which the two disagreed.
var arelCounts struct{ fast, checked, ruby, differ atomic.Uint64 }

// arelStops counts, for the stats file, the node classes walks gave up in.
var arelStops sync.Map // string -> *atomic.Uint64

func noteArelStop(name string) {
	n, _ := arelStops.LoadOrStore(name, new(atomic.Uint64))
	n.(*atomic.Uint64).Add(1)
}

func (st *arelState) refresh(mrb *MrbState) {
	if !st.init {
		st.init = true
		mrb.internAll([]symName{
			{&st.compile, "compile"}, {&st.unboundable, "unboundable?"}, {&st.ivUnboundable, "@_unboundable"}, {&st.nilQ, "nil?"},
			{&st.casted, "casted_values"}, {&st.procForBinds, "proc_for_binds"}, {&st.castBound, "cast_bound_value"},
			{&st.quoteTable, "quote_table_name"}, {&st.quoteColumn, "quote_column_name"}, {&st.quoteValue, "quote"},
			{&st.left, "@left"}, {&st.right, "@right"}, {&st.expr, "@expr"}, {&st.children, "@children"}, {&st.cores, "@cores"},
			{&st.orders, "@orders"}, {&st.limit, "@limit"}, {&st.offset, "@offset"}, {&st.lock, "@lock"}, {&st.with, "@with"},
			{&st.expressions, "@expressions"}, {&st.distinct, "@distinct"}, {&st.projections, "@projections"}, {&st.wheres, "@wheres"},
			{&st.groups, "@groups"}, {&st.havings, "@havings"}, {&st.windows, "@windows"}, {&st.source, "@source"},
			{&st.setQuantifier, "@set_quantifier"}, {&st.hints, "@optimizer_hints"}, {&st.comment, "@comment"}, {&st.name, "@name"},
			{&st.tableAlias, "@table_alias"}, {&st.relation, "relation"}, {&st.attrName, "name"}, {&st.value, "@value"},
			{&st.retryable, "@retryable"}, {&st.preparable, "@preparable"}, {&st.str, "@str"}, {&st.bindIndex, "@bind_index"},
			{&st.bindsIV, "@binds"}, {&st.connection, "@connection"}, {&st.placeholders, "@sql_with_placeholders"},
			{&st.positional, "@positional_binds"}, {&st.named, "@named_binds"}, {&st.typ, "@type"}, {&st.in, "in"}, {&st.bindBlock, "bind_block"},
			{&st.comparison, "comparison_expression"}, {&st.leftName, "left"}, {&st.callName, "call"},
		})
	}
	if st.constSerial == mrb.constSerial {
		return
	}
	st.constSerial = mrb.constSerial
	get := func(name string) *RClass { c, _ := resolveSnapshotOwner(mrb, name); return c }
	st.toSQL, st.visitor = get("Arel::Visitors::ToSql"), get("Arel::Visitors::Visitor")
	st.composite, st.sqlString, st.bind = get("Arel::Collectors::Composite"), get("Arel::Collectors::SQLString"), get("Arel::Collectors::Bind")
	st.node, st.attribute, st.sqlLiteral = get("Arel::Nodes::Node"), get("Arel::Attributes::Attribute"), get("Arel::Nodes::SqlLiteral")
	st.pg, st.sqlite = get("Arel::Visitors::PostgreSQL"), get("Arel::Visitors::SQLite")
	st.plainString = get("Arel::Collectors::PlainString")
	_, st.version = railsPart(railsparts.Arel, mrb.railsVersion("ActiveRecord::VERSION") == 81)
	st.cls = nil
}

// use prepares the tables for visitor class cls.
func (st *arelState) use(mrb *MrbState, cls *RClass) bool {
	if st.cls == cls && st.clsSerial == cls.serial {
		return st.usable
	}
	st.cls, st.clsSerial, st.usable = cls, cls.serial, false
	st.classes, st.shapes = map[*RClass]*arelClass{}, map[uint64]bool{}
	if !st.version || st.toSQL == nil || st.visitor == nil || st.composite == nil || st.sqlString == nil || st.bind == nil ||
		st.node == nil || st.attribute == nil || st.sqlLiteral == nil {
		return false
	}
	for _, h := range arelHelpers {
		m, owner := mrb.methodIn(cls, mrb.Intern(h))
		if o := realOwner(owner); !m.Defined() || o != st.toSQL && o != st.visitor {
			return false
		}
	}
	_, owner := mrb.methodIn(cls, st.bindBlock)
	switch realOwner(owner) {
	case st.toSQL:
		st.numbered = false
	case st.pg:
		st.numbered = true
	default:
		return false
	}
	st.usable = true
	return true
}

// classOf is what the walk knows of v's class.
func (st *arelState) classOf(mrb *MrbState, v Value) *arelClass {
	cls := mrb.ClassOf(v)
	if c := st.classes[cls]; c != nil && c.serial == cls.serial {
		return c
	}
	if cls.tt == MrbTTSClass && v.Type() == MrbTTObject {
		return &arelClass{} // one object's own methods
	}
	// a number of its own for each class and each state of it: a subclass or
	// a class changed since has not been checked in any shape
	st.lastID++
	c := &arelClass{serial: cls.serial, id: st.lastID}
	c.node = mrb.kindOf(cls, st.node) || mrb.kindOf(cls, st.attribute) || mrb.kindOf(cls, st.sqlLiteral)
	// a private unboundable? (Arel::Predications has one, for its own use)
	// is not one the visitor calls
	um, _ := mrb.FindMethod(cls, st.unboundable)
	c.unbound = mrb.RespondTo(v, st.unboundable) && (!um.Defined() || um.Vis == VisPublic)
	m, _ := mrb.FindMethod(cls, st.nilQ)
	c.ownNil = m.special != methodObjNilP
	c.comparison = mrb.RespondTo(v, st.comparison)
	for _, k := range mrb.Ancestors(realClass(cls)) {
		if strings.HasPrefix(mrb.ClassName(k), "Arel::") && classPatched(k) {
			st.classes[cls] = c
			return c
		}
	}
	// Visitor#visit: the method named after the class, or after its first
	// ancestor that has one
	for _, k := range mrb.Ancestors(realClass(cls)) {
		name := "visit_" + strings.ReplaceAll(mrb.ClassName(k), "::", "_")
		m, owner := mrb.methodIn(st.cls, mrb.Intern(name))
		if !m.Defined() {
			continue
		}
		known, ok := arelVisits[name]
		if !ok {
			break
		}
		switch o := realOwner(owner); {
		case o == st.toSQL:
		case o == st.pg && known.kind == arelJoin && name == "visit_Arel_Nodes_InnerJoin":
			c.needsRight = true
		case o == st.sqlite && known.kind == arelSelect:
			c.needsLimit = true
		default:
			ok = false
		}
		if ok {
			c.kind, c.text = known.kind, known.text
		}
		break
	}
	st.classes[cls] = c
	return c
}

// arelWalk is one query being compiled.
type arelWalk struct {
	mrb        *MrbState
	st         *arelState
	conn       Value
	buf        []byte
	binds      []Value
	shape      uint64
	retryable  Value
	literal    bool // preparable was set to false
	depth      int
	tables     map[string]string
	columns    map[string]string
	isNumbered bool
	stop       *RClass // the innermost node the walk gave up in
}

func (w *arelWalk) mix(x uint64) { w.shape = (w.shape ^ x) * 1099511628211 }

func (w *arelWalk) mixIf(b bool) bool {
	if b {
		w.mix(3)
	} else {
		w.mix(5)
	}
	return b
}

func (w *arelWalk) iv(o Value, name MrbSym) Value {
	if o.Type() != MrbTTObject {
		return w.mrb.IVGet(o, name)
	}
	v, _ := w.mrb.objIVGet(o, name)
	return v
}

func (w *arelWalk) text(s string) { w.buf = append(w.buf, s...) }

// string appends String v's bytes; false for one a UTF-8 buffer cannot take as is.
func (w *arelWalk) string(v Value) bool {
	if v.Type() != MrbTTString {
		return false
	}
	s := v.str()
	if s.flags&strEncodingMask != 0 {
		return false
	}
	w.buf = append(w.buf, s.bytes()...)
	return true
}

func (w *arelWalk) bind(v Value) {
	w.binds = append(w.binds, v)
	if w.isNumbered {
		w.buf = append(w.buf, '$')
		w.buf = strconv.AppendInt(w.buf, int64(len(w.binds)), 10)
	} else {
		w.buf = append(w.buf, '?')
	}
}

// call calls a method; false (and no exception left) when it raised: the
// Ruby visitor then meets the same error itself.
func (w *arelWalk) call(recv Value, mid MrbSym, args ...Value) (Value, bool) {
	v, err := w.mrb.FuncallArgv(recv, mid, args, nil)
	if err != nil || w.mrb.exc != nil {
		w.mrb.exc = nil
		return nilValue, false
	}
	w.mrb.GCProtect(v)
	return v, true
}

// quoted appends name, a String or Symbol, as the connection quotes it.
func (w *arelWalk) quoted(name Value, cache map[string]string, mid MrbSym) bool {
	var key string
	switch name.Type() {
	case MrbTTString:
		s := name.str()
		if s.flags&strEncodingMask != 0 {
			return false
		}
		if w.mixIf(w.st.classOf(w.mrb, name).node) { // an SqlLiteral stands for itself
			w.buf = append(w.buf, s.bytes()...)
			return true
		}
		if q, ok := cache[string(s.bytes())]; ok {
			w.text(q)
			return true
		}
		key = string(s.bytes())
	case MrbTTSymbol:
		w.mix(5)
		key = w.mrb.Name(name.Sym())
		if q, ok := cache[key]; ok {
			w.text(q)
			return true
		}
	default:
		return false
	}
	v, ok := w.call(w.conn, mid, name)
	if !ok || v.Type() != MrbTTString || v.str().flags&strEncodingMask != 0 {
		return false
	}
	q := string(v.str().bytes())
	if len(cache) < 8192 {
		cache[key] = q
	}
	w.text(q)
	return true
}

// list visits every element with sep between; pre goes before the first.
func (w *arelWalk) list(v Value, pre, sep string) bool {
	if v.Type() != MrbTTArray {
		return false
	}
	if !w.mixIf(len(v.ary().slice()) != 0) {
		return true
	}
	w.text(pre)
	// a run of alike elements counts once: IN lists of any length and
	// column lists have one shape
	outer, last := w.shape, uint64(0)
	for i := 0; i < len(v.ary().slice()); i++ {
		if i > 0 {
			w.text(sep)
		}
		w.shape = 14695981039346656037
		if !w.visit(v.ary().slice()[i]) {
			return false
		}
		if w.shape != last {
			last = w.shape
			outer = (outer ^ last) * 1099511628211
		}
	}
	w.shape = outer
	w.mix(7)
	return true
}

// maybe is maybe_visit: a space and v, unless v is nil.
func (w *arelWalk) maybe(v Value) bool {
	if !w.mixIf(v.Truthy()) {
		return true
	}
	w.buf = append(w.buf, ' ')
	return w.visit(v)
}

// unboundable reports whether v is an infinite bound; ok is false when it
// cannot tell.
func (w *arelWalk) unboundable(v Value, c *arelClass) (yes, ok bool) {
	if !c.unbound {
		return false, true
	}
	if v.Type() == MrbTTObject && c.kind == arelBindAttr {
		if u, found := w.mrb.objIVGet(v, w.st.ivUnboundable); found { // memoized by QueryAttribute
			return u.Truthy(), true
		}
	}
	u, ok := w.call(v, w.st.unboundable)
	return u.Truthy(), ok
}

func (w *arelWalk) visit(v Value) bool {
	c := w.st.classOf(w.mrb, v)
	w.mix(uint64(c.id))
	if w.depth++; w.depth > 200 {
		return false
	}
	ok := w.visitKind(v, c)
	w.depth--
	if !ok && w.stop == nil {
		w.stop = w.mrb.ClassOf(v)
	}
	return ok
}

func (w *arelWalk) visitKind(v Value, c *arelClass) bool {
	mrb, st := w.mrb, w.st
	switch c.kind {
	case arelSelect:
		return w.selectStatement(v, c)
	case arelJoinSource:
		left, right := w.iv(v, st.left), w.iv(v, st.right)
		if right.Type() != MrbTTArray {
			return false
		}
		if w.mixIf(left.Truthy()) {
			if !w.visit(left) {
				return false
			}
			return w.list(right, " ", " ")
		}
		return w.list(right, "", " ")
	case arelTable:
		name, ok := w.tableName(v)
		if !ok || !w.quoted(name, w.tables, st.quoteTable) {
			return false
		}
		if a := w.iv(v, st.tableAlias); w.mixIf(a.Truthy()) {
			w.buf = append(w.buf, ' ')
			return w.quoted(a, w.tables, st.quoteTable)
		}
		return true
	case arelTableAlias:
		if !w.visit(w.iv(v, st.left)) {
			return false
		}
		w.buf = append(w.buf, ' ')
		return w.quoted(w.iv(v, st.right), w.tables, st.quoteTable)
	case arelAttribute:
		rel := w.iv(v, st.relation)
		relc := st.classOf(mrb, rel)
		w.mix(uint64(relc.id))
		var table Value
		switch relc.kind {
		case arelTable:
			if table = w.iv(rel, st.tableAlias); !w.mixIf(table.Truthy()) {
				var ok bool
				if table, ok = w.tableName(rel); !ok {
					return false
				}
			}
		case arelTableAlias:
			w.mix(9)
			table = w.iv(rel, st.right)
		default:
			return false
		}
		if !w.quoted(table, w.tables, st.quoteTable) {
			return false
		}
		w.buf = append(w.buf, '.')
		return w.quoted(w.iv(v, st.attrName), w.columns, st.quoteColumn)
	case arelSQLLiteral:
		w.literal = true
		if w.retryable.Truthy() {
			w.retryable = w.iv(v, st.retryable)
		}
		return w.string(v)
	case arelBoundSQL:
		return w.boundSQL(v)
	case arelEquality, arelNotEqual:
		right := w.iv(v, st.right)
		rc := st.classOf(mrb, right)
		if inf, ok := w.unboundable(right, rc); !ok || inf {
			return false
		}
		if !w.visit(w.iv(v, st.left)) {
			return false
		}
		null := right.IsNil()
		if !null && rc.ownNil {
			n, ok := w.call(right, st.nilQ)
			if !ok {
				return false
			}
			null = n.Truthy()
		}
		if w.mixIf(null) {
			if c.kind == arelEquality {
				w.text(" IS NULL")
			} else {
				w.text(" IS NOT NULL")
			}
			return true
		}
		if c.kind == arelEquality {
			w.text(" = ")
		} else {
			w.text(" != ")
		}
		return w.visit(right)
	case arelInfix:
		if !w.visit(w.iv(v, st.left)) {
			return false
		}
		w.text(c.text)
		return w.visit(w.iv(v, st.right))
	case arelIn, arelNotIn:
		right := w.iv(v, st.right)
		if w.mixIf(right.Type() == MrbTTArray) {
			w.literal = true
			if len(right.ary().slice()) == 0 {
				w.mix(11)
				if c.kind == arelIn {
					w.text("1=0")
				} else {
					w.text("1=1")
				}
				return true
			}
			for i := 0; i < len(right.ary().slice()); i++ {
				x := right.ary().slice()[i]
				if inf, ok := w.unboundable(x, st.classOf(mrb, x)); !ok || inf {
					return false // Ruby drops it from the list
				}
			}
		}
		if !w.visit(w.iv(v, st.left)) {
			return false
		}
		w.text(c.text)
		if !w.visit(right) {
			return false
		}
		w.buf = append(w.buf, ')')
		return true
	case arelHomogeneousIn:
		return w.homogeneousIn(v)
	case arelNary:
		children := w.iv(v, st.children)
		if children.Type() != MrbTTArray || len(children.ary().slice()) == 0 {
			return false // an empty OR is 1=0 since Rails 8.2
		}
		return w.list(children, "", c.text)
	case arelGrouping:
		e := w.iv(v, st.expr)
		if w.mixIf(st.classOf(mrb, e).kind == arelGrouping) {
			return w.visit(e)
		}
		w.buf = append(w.buf, '(')
		if !w.visit(e) {
			return false
		}
		w.buf = append(w.buf, ')')
		return true
	case arelPrefix:
		w.text(c.text)
		return w.visit(w.iv(v, st.expr))
	case arelSuffix:
		if !w.visit(w.iv(v, st.expr)) {
			return false
		}
		w.text(c.text)
		return true
	case arelJoin:
		right := w.iv(v, st.right)
		if !right.Truthy() {
			return false // CROSS JOIN, or an error
		}
		w.text(c.text)
		if !w.visit(w.iv(v, st.left)) {
			return false
		}
		w.buf = append(w.buf, ' ')
		return w.visit(right)
	case arelAggregate:
		w.text(c.text)
		if w.mixIf(w.iv(v, st.distinct).Truthy()) {
			w.text("DISTINCT ")
		}
		if !w.list(w.iv(v, st.expressions), "", ", ") {
			return false
		}
		w.buf = append(w.buf, ')')
		return true
	case arelText:
		w.text(c.text)
		return true
	case arelBindParam:
		w.bind(w.iv(v, st.value))
		return true
	case arelBindAttr:
		w.bind(v)
		return true
	case arelInteger:
		if !v.IsInt() {
			return false
		}
		w.buf = strconv.AppendInt(w.buf, v.Int(), 10)
		return true
	case arelArray:
		return w.list(v, "", ", ")
	}
	return false
}

func (w *arelWalk) selectStatement(v Value, c *arelClass) bool {
	st := w.st
	cores, orders := w.iv(v, st.cores), w.iv(v, st.orders)
	limit, offset := w.iv(v, st.limit), w.iv(v, st.offset)
	if w.iv(v, st.with).Truthy() || cores.Type() != MrbTTArray || c.needsLimit && offset.Truthy() && !limit.Truthy() {
		return false
	}
	for i := 0; i < len(cores.ary().slice()); i++ {
		if !w.selectCore(cores.ary().slice()[i]) {
			return false
		}
	}
	return w.list(orders, " ORDER BY ", ", ") && w.maybe(limit) && w.maybe(offset) && w.maybe(w.iv(v, st.lock))
}

func (w *arelWalk) selectCore(v Value) bool {
	st := w.st
	if v.Type() != MrbTTObject || w.iv(v, st.hints).Truthy() || w.iv(v, st.comment).Truthy() {
		return false
	}
	if win := w.iv(v, st.windows); win.Type() != MrbTTArray || len(win.ary().slice()) != 0 {
		return false
	}
	w.mix(uint64(st.classOf(w.mrb, v).id))
	w.text("SELECT")
	if !w.maybe(w.iv(v, st.setQuantifier)) || !w.list(w.iv(v, st.projections), " ", ", ") {
		return false
	}
	if src := w.iv(v, st.source); w.mixIf(src.Truthy()) {
		if st.classOf(w.mrb, src).kind != arelJoinSource {
			return false
		}
		joins := w.iv(src, st.right)
		if joins.Type() != MrbTTArray {
			return false
		}
		if w.mixIf(w.iv(src, st.left).Truthy() || len(joins.ary().slice()) != 0) {
			w.text(" FROM ")
			if !w.visit(src) {
				return false
			}
		}
	}
	return w.list(w.iv(v, st.wheres), " WHERE ", " AND ") && w.list(w.iv(v, st.groups), " GROUP BY ", ", ") &&
		w.list(w.iv(v, st.havings), " HAVING ", " AND ")
}

// tableName is an Arel::Table's name. Since Rails 8.2 a model's table has none
// of its own: the method asks the model.
func (w *arelWalk) tableName(table Value) (Value, bool) {
	if n := w.iv(table, w.st.name); !n.IsNil() {
		return n, true
	}
	return w.call(table, w.st.attrName)
}

func (w *arelWalk) homogeneousIn(v Value) bool {
	st := w.st
	w.literal = true
	// left is the attribute; an accessor, so read as Ruby does
	left, ok := w.call(v, st.leftName)
	// an attribute that wraps every value in SQL is Ruby's
	if !ok || st.classOf(w.mrb, left).comparison || !w.visit(left) {
		return false
	}
	if t := w.iv(v, st.typ); w.mixIf(t.IsSym() && t.Sym() == st.in) {
		w.text(" IN (")
	} else {
		w.text(" NOT IN (")
	}
	vals, ok := w.call(v, st.casted)
	if !ok || vals.Type() != MrbTTArray || len(vals.ary().slice()) == 0 {
		return false
	}
	pr, ok := w.call(v, st.procForBinds)
	if !ok || pr.Type() != MrbTTProc {
		return false
	}
	for i := 0; i < len(vals.ary().slice()); i++ {
		b, ok := w.call(pr, st.callName, vals.ary().slice()[i])
		if !ok {
			return false
		}
		if i > 0 {
			w.text(", ")
		}
		w.bind(b)
	}
	w.buf = append(w.buf, ')')
	return true
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z'
}

// boundSQL is a literal with ? or :name placeholders and their values.
func (w *arelWalk) boundSQL(v Value) bool {
	st := w.st
	w.retryable = falseValue
	text := w.iv(v, st.placeholders)
	if text.Type() != MrbTTString || text.str().flags&strEncodingMask != 0 {
		return false
	}
	sql := string(text.str().bytes())
	if pos := w.iv(v, st.positional); w.mixIf(pos.Truthy()) {
		if pos.Type() != MrbTTArray {
			return false
		}
		for n := 0; ; n++ {
			i := strings.IndexByte(sql, '?')
			if i < 0 {
				w.text(sql)
				return true
			}
			w.text(sql[:i])
			sql = sql[i+1:]
			if n >= len(pos.ary().slice()) || !w.boundValue(pos.ary().slice()[n]) {
				return false
			}
		}
	}
	named := w.iv(v, st.named)
	for i := 0; i < len(sql); {
		if sql[i] != ':' {
			j := strings.IndexByte(sql[i:], ':')
			if j < 0 {
				w.text(sql[i:])
				return true
			}
			w.text(sql[i : i+j])
			i += j
			continue
		}
		// /:(?<!::)([a-zA-Z]\w*)/
		j := i + 1
		if j < len(sql) && (i == 0 || sql[i-1] != ':') && sql[j]|0x20 >= 'a' && sql[j]|0x20 <= 'z' {
			for j < len(sql) && isWordByte(sql[j]) {
				j++
			}
			if j < len(sql) && sql[j] >= 0x80 || named.Type() != MrbTTHash {
				return false // \w may go on with a letter that is not ASCII
			}
			x, ok := named.hash().get(w.mrb, SymbolValue(w.mrb.Intern(sql[i+1:j])))
			if !ok || !w.boundValue(x) {
				return false
			}
			i = j
			continue
		}
		w.buf = append(w.buf, ':')
		i++
	}
	return true
}

func (w *arelWalk) boundValue(v Value) bool {
	st := w.st
	if w.mixIf(st.classOf(w.mrb, v).node) {
		return w.visit(v)
	}
	if !w.mixIf(w.mrb.IsKindOf(v, w.mrb.arrayClass)) {
		b, ok := w.call(w.conn, st.castBound, v)
		if ok {
			w.bind(b)
		}
		return ok
	}
	if len(v.ary().slice()) == 0 {
		return false
	}
	for i := 0; i < len(v.ary().slice()); i++ {
		x := v.ary().slice()[i]
		if st.classOf(w.mrb, x).node {
			return false
		}
		b, ok := w.call(w.conn, st.castBound, x)
		if !ok {
			return false
		}
		if i > 0 {
			w.text(", ")
		}
		w.bind(b)
	}
	return true
}

// arelPickable reports whether compile, found on owner for receiver class
// cls, is the method arelCompile stands in for.
func (mrb *MrbState) arelPickable(owner *RClass) bool {
	st := &mrb.arel
	st.refresh(mrb)
	return st.version && st.toSQL != nil && realOwner(owner) == st.toSQL
}

// arelCheckAll (ORUBY_AREL_CHECK=1) compiles every query with both and
// prints the ones for which they differ: a check of the walk on an app's own
// queries.
var arelCheckAll = os.Getenv("ORUBY_AREL_CHECK") == "1"

// arelCompile is visitor.compile(node, collector) in Go; false leaves the
// call to Ruby, with nothing changed.
func (mrb *MrbState) arelCompile(visitor, node, collector Value) (Value, bool) {
	st := &mrb.arel
	st.refresh(mrb)
	vc := mrb.ClassOf(visitor)
	if st.busy || visitor.Type() != MrbTTObject || collector.Type() != MrbTTObject || !st.use(mrb, vc) ||
		mrb.ClassOf(collector) != st.composite || classPatched(st.toSQL) || classPatched(st.visitor) || classPatched(vc) ||
		classPatched(st.composite) || classPatched(st.sqlString) || classPatched(st.plainString) || classPatched(st.bind) {
		return nilValue, false
	}
	ivs := func(o Value, name MrbSym) Value { v, _ := mrb.objIVGet(o, name); return v }
	left, right := ivs(collector, st.left), ivs(collector, st.right)
	if left.Type() != MrbTTObject || mrb.ClassOf(left) != st.sqlString || right.Type() != MrbTTObject || mrb.ClassOf(right) != st.bind {
		return nilValue, false
	}
	str, binds, index := ivs(left, st.str), ivs(right, st.bindsIV), ivs(left, st.bindIndex)
	if str.Type() != MrbTTString || len(str.str().bytes()) != 0 || binds.Type() != MrbTTArray || len(binds.ary().slice()) != 0 ||
		!index.IsInt() || index.Int() != 1 {
		return nilValue, false // not a new collector
	}
	conn := ivs(visitor, st.connection)
	cc := mrb.ObjClass(conn)
	if cc == nil {
		return nilValue, false
	}
	meta := mrb.ClassOf(cc.Value())
	if mrb.ClassOf(conn) != st.conn || st.conn.serial != st.connSerial || meta != st.connMeta || meta.serial != st.connMetaSerial {
		st.conn, st.connMeta = mrb.ClassOf(conn), meta
		st.connSerial, st.connMetaSerial = st.conn.serial, meta.serial
		st.tables, st.columns = map[string]string{}, map[string]string{}
	}

	if idiomStatsPath != "" {
		idiomDumpOnce.Do(startIdiomStatsWriter)
	}
	ai := mrb.GCArenaSave()
	mrb.GCProtect(visitor)
	mrb.GCProtect(node)
	mrb.GCProtect(collector)
	st.busy = true
	defer func() { st.busy = false }()
	w := arelWalk{mrb: mrb, st: st, conn: conn, buf: st.buf[:0], binds: st.binds[:0], shape: 14695981039346656037,
		retryable: ivs(collector, st.retryable), tables: st.tables, columns: st.columns, isNumbered: st.numbered}
	ok := w.visit(node)
	st.busy = false
	st.buf, st.binds = w.buf, w.binds
	defer func() { clear(st.binds[:cap(st.binds)]) }()
	// a call from the walk may have changed the visitor
	if !ok || st.cls != vc || vc.serial != st.clsSerial {
		if idiomStatsPath != "" && w.stop != nil {
			noteArelStop(mrb.ClassName(realClass(w.stop)))
		}
		mrb.GCArenaRestore(ai)
		arelCounts.ruby.Add(1)
		return nilValue, false
	}
	trusted, seen := st.shapes[w.shape]
	if !trusted || arelCheckAll {
		if seen && !trusted || len(st.shapes) >= arelMaxShapes {
			mrb.GCArenaRestore(ai)
			arelCounts.ruby.Add(1)
			return nilValue, false
		}
		preparable := ivs(collector, st.preparable)
		if w.literal {
			preparable = falseValue
		}
		sql, want := bytes.Clone(w.buf), append([]Value(nil), w.binds...)
		res, err := mrb.FuncallArgv(visitor, st.compile, []Value{node, collector}, nil)
		if err != nil {
			mrb.GCArenaRestore(ai)
			return mrb.RaiseError(err), true
		}
		mrb.GCProtect(res)
		same := w.agrees(res, collector, sql, want, preparable)
		if st.cls == vc && vc.serial == st.clsSerial {
			st.shapes[w.shape] = same
		}
		arelCounts.checked.Add(1)
		if !same {
			arelCounts.differ.Add(1)
			if arelCheckAll {
				ruby := ""
				if pair := RArraySlice(res); len(pair) == 2 && pair[0].Type() == MrbTTString {
					ruby = fmt.Sprintf("%s %d binds", pair[0].str().bytes(), len(RArraySlice(pair[1])))
				}
				fmt.Fprintf(os.Stderr, "arel check: Go and Ruby differ\n  go:   %s %d binds\n  ruby: %s\n", sql, len(want), ruby)
			}
		}
		mrb.GCArenaRestore(ai)
		mrb.GCProtect(res)
		return res, true
	}
	sql := mrb.StrNew(unsafe.String(unsafe.SliceData(w.buf), len(w.buf)))
	mrb.GCProtect(sql)
	list := mrb.AryNewFrom(w.binds)
	mrb.GCProtect(list)
	// leave the collector as the Ruby visitor does
	set := func(o Value, name MrbSym, v Value) bool { return mrb.IVSet(o, name, v) == nil }
	done := set(left, st.str, sql) && set(left, st.bindIndex, IntValue(int64(len(w.binds)+1))) && set(right, st.bindsIV, list)
	if done && w.retryable != ivs(collector, st.retryable) {
		done = set(left, st.retryable, w.retryable) && set(right, st.retryable, w.retryable) && set(collector, st.retryable, w.retryable)
	}
	if done && w.literal {
		done = set(collector, st.preparable, falseValue)
	}
	if !done { // a frozen collector: the exception IVSet left is Ruby's too
		mrb.GCArenaRestore(ai)
		return nilValue, true
	}
	res := mrb.AryNewFromValues(sql, list)
	mrb.GCArenaRestore(ai)
	mrb.GCProtect(res)
	arelCounts.fast.Add(1)
	return res, true
}

// agrees compares the walk's result with res and collector, as the Ruby
// visitor left them.
func (w *arelWalk) agrees(res, collector Value, sql []byte, binds []Value, preparable Value) bool {
	mrb, st := w.mrb, w.st
	pair := RArraySlice(res)
	if len(pair) != 2 || pair[0].Type() != MrbTTString || !bytes.Equal(pair[0].str().bytes(), sql) || pair[0].str().flags&strEncodingMask != 0 ||
		pair[1].Type() != MrbTTArray || len(pair[1].ary().slice()) != len(binds) {
		return false
	}
	eq := mrb.Intern("==")
	for i, b := range binds {
		r := pair[1].ary().slice()[i]
		if r.Identical(b) {
			continue
		}
		if mrb.ObjClass(r) != mrb.ObjClass(b) {
			return false
		}
		if v, ok := w.call(r, eq, b); !ok || !v.Truthy() {
			return false
		}
	}
	if w.iv(collector, st.retryable).Truthy() != w.retryable.Truthy() {
		return false
	}
	return w.iv(collector, st.preparable) == preparable
}
