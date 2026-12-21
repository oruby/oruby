package codegen

import (
	"encoding/base64"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// queryPlan represents the read-only ActiveRecord idioms that can be lowered
// without evaluating arbitrary Ruby. Identifiers are resolved against the
// captured schema; request values are bound as SQL parameters.
type queryPlan struct {
	Model                   *snapshot.Model
	Assign                  string
	Associations            []associationPlan
	Orders                  []orderTerm
	Filters                 []queryFilter
	Limit, Offset           *int64
	LimitParam, OffsetParam string
	PageLimit               int64
	Fresh                   bool
	Param                   string
	Columns                 []snapshot.Column
	Steps                   []relationStep
	UsesScopes              bool
	Exists                  bool
	ExistsDirect            bool
	UniqueLookup            bool
	Complex                 bool
	DefaultScoped           bool
	Distinct                bool
	Source                  *relationSource
	Joined                  map[string]*snapshot.Model
	JoinAssociations        []string
	Includes                []string
	Aggregate               string
}

type relationSource struct {
	Owner       *snapshot.Model
	Association string
	ID          queryInput
}

type relationStep struct {
	Name    string
	Filters []queryFilter
	Orders  []orderTerm
	Value   any
	Scope   string
	Args    []any
	Joins   []string
}

type associationPlan struct {
	*snapshot.Association
	CountOnly bool
	Columns   []snapshot.Column
}

func (p *queryPlan) association(a *snapshot.Association) *associationPlan {
	for i := range p.Associations {
		if p.Associations[i].Name == a.Name {
			return &p.Associations[i]
		}
	}
	p.Associations = append(p.Associations, associationPlan{Association: a})
	return &p.Associations[len(p.Associations)-1]
}

type queryFilter struct {
	Table  string
	Column string
	Value  any
}

type orderTerm struct {
	Column     string
	Descending bool
}

// queryInput is a scalar request value bound to a prepared query. A paging
// input accepts only canonical nonnegative integers; other Ruby coercions
// remain in Rails.
type queryInput struct {
	Name          string
	Type          string
	Nonnegative   bool
	Session       bool
	Current       bool
	Host          bool
	OptionalInt64 bool
	JoinParam     string
	Separator     string
	Lowercase     bool
}

func (p *queryPlan) inputs() []queryInput {
	var inputs []queryInput
	add := func(in queryInput) {
		for _, existing := range inputs {
			if existing == in {
				return
			}
		}
		inputs = append(inputs, in)
	}
	if p.Source != nil {
		add(p.Source.ID)
	}
	for _, filter := range p.Filters {
		switch v := filter.Value.(type) {
		case queryInput:
			add(v)
		case *queryPlan:
			for _, input := range v.inputs() {
				add(input)
			}
		}
	}
	for _, name := range []string{p.LimitParam, p.OffsetParam} {
		if name != "" {
			add(queryInput{Name: name, Type: "int64", Nonnegative: true})
		}
	}
	return inputs
}

func (p *queryPlan) constrained() bool {
	return p.Source != nil || len(p.Filters) != 0 || p.Complex
}

func (p *queryPlan) readsDB() bool { return p.Model != nil && !p.Fresh }

// postgresBatchSize is the number of independent queries that can be sent
// together. A primary-key lookup can queue the parent and its children at
// once. A collection must first load its parents to determine the child IDs.
func (p *queryPlan) postgresBatchSize() int {
	if !p.readsDB() || p.Model.Adapter != "postgresql" {
		return 0
	}
	children := 0
	for _, association := range p.Associations {
		if association.Macro == "has_many" && !association.CountOnly {
			children++
		}
	}
	if p.Param != "" {
		// A scoped lookup must establish access to the parent before loading
		// its children.
		if children > 0 && !p.constrained() {
			return children + 1
		}
		if children > 1 {
			return children
		}
		return 0
	}
	if children > 1 {
		return children
	}
	return 0
}

func modelByName(snap *snapshot.Snapshot, name string) *snapshot.Model {
	for i := range snap.Models {
		if snap.Models[i].Name == name {
			return &snap.Models[i]
		}
	}
	return nil
}

func columnByName(model *snapshot.Model, name string) *snapshot.Column {
	for i := range model.Columns {
		if model.Columns[i].Name == name {
			return &model.Columns[i]
		}
	}
	return nil
}

func usableAssociationField(model *snapshot.Model, assoc *snapshot.Association) bool {
	field := goIdent(assoc.Name)
	for _, col := range model.Columns {
		if goIdent(col.Name) == field {
			return false
		}
	}
	for _, other := range model.Associations {
		if other.Name != assoc.Name && goIdent(other.Name) == field {
			return false
		}
	}
	return true
}

func validAssociation(snap *snapshot.Snapshot, model *snapshot.Model, assoc *snapshot.Association) bool {
	if assoc.Scoped || assoc.Polymorphic || !usableAssociationField(model, assoc) {
		return false
	}
	target := modelByName(snap, assoc.ClassName)
	if target == nil || !target.NativeRead || target.Adapter != model.Adapter {
		return false
	}
	pk := columnByName(target, target.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" {
		return false
	}
	var fk *snapshot.Column
	switch assoc.Macro {
	case "has_many":
		fk = columnByName(target, assoc.ForeignKey)
	case "belongs_to":
		fk = columnByName(model, assoc.ForeignKey)
	default:
		return false
	}
	return fk != nil && snapshot.GoType(fk.Type, fk.Nullable) == "int64"
}

func associationByName(model *snapshot.Model, name string) *snapshot.Association {
	for i := range model.Associations {
		if model.Associations[i].Name == name {
			return &model.Associations[i]
		}
	}
	return nil
}

type decodedMethod struct {
	vm                *pure.MrbState
	snap              *snapshot.Snapshot
	auth              *authPlan
	irep              *pure.Irep
	ops               []pure.Insn
	scopeBody         bool
	scopeArity        int
	contextLookup     bool
	pathDowncase      bool
	pathInterpolation bool
	pathParameters    bool
	requestHost       bool
}

func readMethod(vm *pure.MrbState, method snapshot.Method) *decodedMethod {
	return readMethodArity(vm, method, 0)
}

func readMethodArity(vm *pure.MrbState, method snapshot.Method, arity int) *decodedMethod {
	if method.Closure || method.RITE == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(method.RITE)
	if err != nil {
		return nil
	}
	binary, err := pure.ReadIrep(vm, data)
	if err != nil || binary.Irep == nil || len(binary.Irep.Reps) != 0 || len(binary.Irep.Catch) != 0 {
		return nil
	}
	d := &decodedMethod{vm: vm, irep: binary.Irep}
	for pc := 0; pc < len(d.irep.Iseq); {
		op := pure.Decode(d.irep.Iseq, pc)
		if op.Invalid {
			return nil
		}
		// ORuby annotates chilled string literals with an OP_DEBUG tag
		// (pure/code.go). A literal bound to SQL is never mutated.
		if op.Op == pure.OpDEBUG && op.B == 0xce && op.C == 0 && len(d.ops) != 0 &&
			d.ops[len(d.ops)-1].Op == pure.OpSTRING && d.ops[len(d.ops)-1].A == op.A {
			pc = op.Next
			continue
		}
		d.ops = append(d.ops, op)
		pc = op.Next
	}
	if len(d.ops) < 2 || d.ops[0].Op != pure.OpENTER || d.ops[0].A != uint32(arity)<<18 {
		return nil
	}
	return d
}

func (d *decodedMethod) symbol(index uint16) string {
	if int(index) >= len(d.irep.Syms) {
		return ""
	}
	return d.vm.Name(d.irep.Syms[index])
}

func (d *decodedMethod) call(op pure.Insn, reg uint32, method string, argSpec uint16) bool {
	return (op.Op == pure.OpSEND || (argSpec == 0 && op.Op == pure.OpSEND0)) && op.A == reg && d.symbol(op.B) == method && op.C == argSpec
}

// lowerQuery recognizes straight-line relation construction and primary-key
// lookup from the captured bytecode, regardless of model/controller names.
func lowerQuery(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method) *queryPlan {
	return lowerQueryWithAuth(vm, snap, method, nil)
}

func lowerQueryWithAuth(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method, auth *authPlan) *queryPlan {
	return lowerQueryCase(vm, snap, method, auth, nil)
}

func lowerQueryCase(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method, auth *authPlan, variant *queryCase) *queryPlan {
	return lowerQueryCaseOps(vm, snap, method, auth, variant, nil)
}

func lowerQueryCaseOps(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method, auth *authPlan, variant *queryCase, overrideOps []pure.Insn) *queryPlan {
	d := readMethod(vm, method)
	if d != nil && len(overrideOps) != 0 {
		d.ops = overrideOps
	}
	if d != nil && variant != nil {
		d.ops = variant.ops
	}
	if d == nil || len(d.ops) < 5 || d.ops[1].Op != pure.OpGETCONST {
		return nil
	}
	d.snap, d.auth = snap, auth
	reg := d.ops[1].A
	assign, ret := d.ops[len(d.ops)-2], d.ops[len(d.ops)-1]
	if assign.Op != pure.OpSETIV || assign.A != reg || ret.Op != pure.OpRETURN || ret.A != reg {
		return nil
	}
	ops := d.ops[1 : len(d.ops)-2]
	plan, n := d.relationRoot(ops, reg)
	if plan == nil {
		return nil
	}
	plan.Assign = d.symbol(assign.B)
	if !strings.HasPrefix(plan.Assign, "@") || len(plan.Assign) < 2 {
		return nil
	}
	return d.lowerRelation(snap, plan, ops[n:], reg)
}

// lowerRelation works on the relation expression independently of where its
// result is assigned. Both controller assigns and request-context setters
// share the same bytecode and schema proof.
func (d *decodedMethod) lowerRelation(snap *snapshot.Snapshot, plan *queryPlan, ops []pure.Insn, reg uint32) *queryPlan {
	d.snap = snap
	model := plan.Model
	if plan.Source == nil && !plan.DefaultScoped && len(ops) == 1 && d.call(ops[0], reg, "new", 0) && model.NativeNew {
		plan.Fresh = true
		return plan
	}
	// A primary-key lookup reads the route parameter. Query-parameter
	// lookups use the relation path below.
	if name, n := d.parameter(ops, reg+1); n != 0 && len(ops) == n+1 && d.call(ops[n], reg, "find", 1) {
		pk := columnByName(model, model.PrimaryKey)
		if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" ||
			(plan.constrained() && !containsString(model.NativeRelationMethods, "find")) {
			return nil
		}
		plan.Param = name
		return plan
	}
	// Compose read-only relation calls from their register operands.
	for len(ops) > 0 {
		if d.contextLookup && model.NativeLookup {
			n := d.lowerPredicates(plan, ops, reg, "find_by!")
			if n == 0 {
				n = d.lowerPredicates(plan, ops, reg, "find_by")
			}
			if n != 0 {
				if n != len(ops) || !compatibleIncludes(snap, plan) || len(plan.Joined) != 0 || plan.Distinct || len(plan.Orders) != 0 || plan.Limit != nil || plan.Offset != nil || plan.LimitParam != "" || plan.OffsetParam != "" {
					return nil
				}
				// The second row detects ambiguous find_by results. Such a
				// request must execute Rails' real record selection.
				limit := int64(2)
				plan.Limit = &limit
				plan.Steps = append(plan.Steps, relationStep{Name: "limit", Value: limit})
				plan.UniqueLookup = true
				return plan
			}
		}
		if name, n := d.parameter(ops, reg+1); n != 0 && len(ops) == n+1 && d.call(ops[n], reg, "find", 1) {
			pk := columnByName(model, model.PrimaryKey)
			if !containsString(model.NativeRelationMethods, "find") || !plan.constrained() || !compatibleIncludes(snap, plan) ||
				pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" ||
				len(plan.Orders) != 0 || plan.Limit != nil || plan.Offset != nil || plan.LimitParam != "" || plan.OffsetParam != "" {
				return nil
			}
			plan.Param = name
			return plan
		}
		if n := d.lowerRelationStep(plan, ops, reg); n != 0 {
			ops = ops[n:]
			continue
		}
		// includes(:first, :second, ...) uses consecutive symbol arguments.
		n := 0
		for n < len(ops) && n < 14 && ops[n].Op == pure.OpLOADSYM && ops[n].A == reg+uint32(n)+1 {
			n++
		}
		if n == 0 || n >= len(ops) {
			return nil
		}
		eager := d.contextLookup && containsString(model.NativeRelationMethods, "eager_load") && d.call(ops[n], reg, "eager_load", uint16(n))
		if !eager && !d.call(ops[n], reg, "includes", uint16(n)) {
			return nil
		}
		for _, op := range ops[:n] {
			assoc := associationByName(model, d.symbol(op.B))
			if assoc == nil || !validAssociation(snap, model, assoc) || (eager && assoc.Macro != "belongs_to") {
				return nil
			}
			plan.association(assoc)
			plan.Includes = append(plan.Includes, assoc.Name)
		}
		ops = ops[n+1:]
	}
	if !compatibleIncludes(snap, plan) {
		return nil
	}
	if len(plan.Orders) == 0 || (plan.Complex && !containsString(model.NativeRelationMethods, "order")) || ((plan.Offset != nil || plan.OffsetParam != "") && plan.Limit == nil && plan.LimitParam == "") {
		return nil
	}

	return plan
}

// parameter recognizes Rails' scalar parameter access through expect or [].
// Runtime dispatch validates the actual request shape before executing SQL.
func (d *decodedMethod) parameter(ops []pure.Insn, reg uint32) (string, int) {
	if d.contextLookup && d.pathParameters && len(ops) >= 4 && d.selfCall(ops[0], reg) && d.symbol(ops[0].B) == "request" &&
		d.call(ops[1], reg, "path_parameters", 0) && ops[2].Op == pure.OpLOADSYM && ops[2].A == reg+1 &&
		(d.call(ops[3], reg, "[]", 1) || (ops[3].Op == pure.OpGETIDX && ops[3].A == reg)) {
		name := d.symbol(ops[2].B)
		if queryParameterName(name) {
			return name, 4
		}
		return "", 0
	}
	if d.scopeBody || len(ops) < 3 || ops[0].A != reg || d.symbol(ops[0].B) != "params" ||
		(ops[0].Op != pure.OpSSEND && ops[0].Op != pure.OpSSEND0) || ops[0].C != 0 ||
		ops[1].Op != pure.OpLOADSYM || ops[1].A != reg+1 {
		return "", 0
	}
	if !(d.call(ops[2], reg, "expect", 1) || d.call(ops[2], reg, "[]", 1) || (ops[2].Op == pure.OpGETIDX && ops[2].A == reg)) {
		return "", 0
	}
	name := d.symbol(ops[1].B)
	if !queryParameterName(name) {
		return "", 0
	}
	return name, 3
}

func queryParameterName(name string) bool {
	if name == "" || name == "controller" || name == "action" || name == "format" || name == "_method" {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func (d *decodedMethod) lowerWhere(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	if !containsString(plan.Model.NativeRelationMethods, "where") {
		return 0
	}
	if len(ops) != 0 && d.call(ops[0], reg, "where", 0) && containsString(plan.Model.NativeRelationMethods, "where_not") {
		if n := d.lowerPredicates(plan, ops[1:], reg, "not"); n != 0 {
			return n + 1
		}
	}
	return d.lowerPredicates(plan, ops, reg, "where")
}

// lowerPredicates proves the hash arguments shared by where, where.not
// and ActiveRecord's direct exists? predicate.
func (d *decodedMethod) lowerPredicates(plan *queryPlan, ops []pure.Insn, reg uint32, method string) int {
	var filters []queryFilter
	seen := map[string]bool{}
	for pos, keys := 0, 0; pos < len(ops) && keys < 14; keys++ {
		keyReg := reg + 1 + uint32(2*keys)
		key := ops[pos]
		if key.Op != pure.OpLOADSYM || key.A != keyReg || pos+1 >= len(ops) {
			return 0
		}
		name := d.symbol(key.B)
		if seen[name] {
			return 0
		}
		seen[name] = true
		pos++
		if col := columnByName(plan.Model, name); col != nil && nativeFilterColumn(*col) {
			value, n := d.lowerFilterValue(ops[pos:], keyReg+1, col)
			if n == 0 {
				return 0
			}
			pos += n
			filters = append(filters, queryFilter{Column: name, Value: value})
		} else if target := plan.Joined[name]; target != nil {
			nested, n := d.lowerJoinedFilters(target, name, ops[pos:], keyReg+1)
			if n == 0 {
				return 0
			}
			pos += n
			filters = append(filters, nested...)
		} else {
			return 0
		}
		if pos < len(ops) && d.call(ops[pos], reg, method, uint16(16*(keys+1))) {
			step := "where"
			if method == "not" {
				step = "where_not"
				plan.Complex = true
			}
			for _, filter := range filters {
				if _, ok := filter.Value.(*queryPlan); ok || filter.Table != "" {
					plan.Complex = true
				}
			}
			plan.Filters = append(plan.Filters, filters...)
			plan.Steps = append(plan.Steps, relationStep{Name: step, Filters: filters})
			return pos + 1
		}
	}
	return 0
}

func (d *decodedMethod) lowerFilterValue(ops []pure.Insn, reg uint32, col *snapshot.Column) (any, int) {
	if len(ops) == 0 {
		return nil, 0
	}
	pos := 0
	var value any
	if input, n := d.hostParameter(ops[pos:], reg); n != 0 {
		if snapshot.GoType(col.Type, false) != "string" {
			return nil, 0
		}
		pos += n
		value = input
	} else if name, n := d.parameter(ops[pos:], reg); n != 0 {
		typ := snapshot.GoType(col.Type, false)
		if typ != "string" && typ != "int64" {
			return nil, 0
		}
		pos += n
		if pos < len(ops) && d.call(ops[pos], reg, "to_i", 0) {
			if typ != "int64" {
				return nil, 0
			}
			pos++
		}
		input := queryInput{Name: name, Type: typ}
		if typ == "string" {
			if n := d.downcaseSize(ops[pos:], reg); n != 0 {
				input.Lowercase = true
				pos += n
			}
		}
		value = input
	} else if input, n := d.slugExpression(ops[pos:], reg); n != 0 {
		if snapshot.GoType(col.Type, false) != "string" {
			return nil, 0
		}
		pos += n
		value = input
	} else if name, n := d.sessionParameter(ops[pos:], reg); n != 0 {
		if snapshot.GoType(col.Type, false) != "int64" {
			return nil, 0
		}
		pos += n
		value = queryInput{Name: name, Type: "int64", Session: true}
	} else if subquery, n := d.lowerSubquery(ops[pos:], reg, *col); n != 0 {
		pos += n
		value = subquery
	} else if name, n := d.currentParameter(ops[pos:], reg); n != 0 {
		if snapshot.GoType(col.Type, false) != "int64" {
			return nil, 0
		}
		pos += n
		value = queryInput{Name: name, Type: "int64", Current: true}
	} else {
		if ops[pos].A != reg {
			return nil, 0
		}
		if d.scopeBody && ops[pos].Op == pure.OpMOVE && ops[pos].B > 0 && int(ops[pos].B) <= d.scopeArity {
			value = scopeArgument{Index: int(ops[pos].B) - 1, Column: *col}
		} else {
			v, ok := d.filterValue(*col, ops[pos])
			if !ok {
				return nil, 0
			}
			value = v
		}
		pos++
	}
	return value, pos
}

func (d *decodedMethod) lowerOrder(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	var orders []orderTerm
	for n := 0; n < len(ops) && n < 14 && ops[n].Op == pure.OpLOADSYM && ops[n].A == reg+uint32(n)+1; n++ {
		name := d.symbol(ops[n].B)
		if columnByName(plan.Model, name) == nil {
			break
		}
		orders = append(orders, orderTerm{Column: name})
		if n+1 < len(ops) && d.call(ops[n+1], reg, "order", uint16(n+1)) {
			plan.Orders = append(plan.Orders, orders...)
			plan.Steps = append(plan.Steps, relationStep{Name: "order", Orders: orders})
			return n + 2
		}
	}
	orders = nil
	for pos := 0; pos+2 < len(ops) && len(orders) < 14; pos += 2 {
		keyReg := reg + 1 + uint32(pos)
		key, direction := ops[pos], ops[pos+1]
		if key.Op != pure.OpLOADSYM || key.A != keyReg || direction.Op != pure.OpLOADSYM || direction.A != keyReg+1 {
			return 0
		}
		col, order := d.symbol(key.B), d.symbol(direction.B)
		if columnByName(plan.Model, col) == nil || (order != "asc" && order != "desc") {
			return 0
		}
		// Duplicate ordering keys within a Ruby hash can change its meaning.
		for _, item := range orders {
			if item.Column == col {
				return 0
			}
		}
		orders = append(orders, orderTerm{Column: col, Descending: order == "desc"})
		if d.call(ops[pos+2], reg, "order", uint16(16*len(orders))) {
			plan.Orders = append(plan.Orders, orders...)
			plan.Steps = append(plan.Steps, relationStep{Name: "order", Orders: orders})
			return pos + 3
		}
	}
	return 0
}

func (d *decodedMethod) lowerPage(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	if len(ops) < 2 {
		return 0
	}
	if n := d.lowerKaminariPage(plan, ops, reg); n != 0 {
		return n
	}
	name, n := d.parameter(ops, reg+1)
	var literal *int64
	if n == 0 {
		value, ok := d.integer(ops[0])
		if ops[0].A != reg+1 || !ok || value < 0 {
			return 0
		}
		literal = &value
		n = 1
	} else if n < len(ops) && d.call(ops[n], reg+1, "to_i", 0) {
		n++
	}
	if n >= len(ops) {
		return 0
	}
	method := d.symbol(ops[n].B)
	if !containsString(plan.Model.NativeRelationMethods, method) || !d.call(ops[n], reg, method, 1) {
		return 0
	}
	switch method {
	case "limit":
		if plan.Limit != nil || plan.LimitParam != "" {
			return 0
		}
		plan.Limit, plan.LimitParam = literal, name
	case "offset":
		if plan.Offset != nil || plan.OffsetParam != "" {
			return 0
		}
		plan.Offset, plan.OffsetParam = literal, name
	default:
		return 0
	}
	var operand any
	if literal != nil {
		operand = *literal
	} else {
		operand = queryInput{Name: name, Type: "int64", Nonnegative: true}
	}
	plan.Steps = append(plan.Steps, relationStep{Name: method, Value: operand})
	return n + 1
}

// lowerKaminariPage recognizes `.page(params[:page]).per(N)` (or `params_page`
// and `params[:per_page] || N`, with 1 <= N <= 100) when no explicit limit/offset
// has been set yet.
func (d *decodedMethod) lowerKaminariPage(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	if plan.Limit != nil || plan.LimitParam != "" || plan.Offset != nil || plan.OffsetParam != "" {
		return 0
	}
	name, n := d.parameter(ops, reg+1)
	if n == 0 && len(ops) >= 1 && d.selfCall(ops[0], reg+1) && d.symbol(ops[0].B) == "params_page" {
		name, n = "page", 1
	}
	if n == 0 {
		return 0
	}
	if n < len(ops) && d.call(ops[n], reg+1, "to_i", 0) {
		n++
	}
	if n+2 >= len(ops) || !d.call(ops[n], reg, "page", 1) {
		return 0
	}
	perIdx := n + 1
	var perVal int64
	var ok bool
	var consumed int
	if perParam, m := d.parameter(ops[perIdx:], reg+1); m != 0 && perIdx+m+2 < len(ops) {
		jmp := ops[perIdx+m]
		litOp := ops[perIdx+m+1]
		perCall := ops[perIdx+m+2]
		perVal, ok = d.integer(litOp)
		if perParam != "" && jmp.Op == pure.OpJMPIF && jmp.A == reg+1 && branchTarget(jmp) == perCall.Addr &&
			litOp.A == reg+1 && ok && perVal >= 1 && perVal <= 100 && d.call(perCall, reg, "per", 1) {
			consumed = perIdx + m + 3
		} else {
			return 0
		}
	} else {
		perOp := ops[perIdx]
		perVal, ok = d.integer(perOp)
		if perOp.A != reg+1 || !ok || perVal < 1 || perVal > 100 {
			return 0
		}
		if !d.call(ops[perIdx+1], reg, "per", 1) {
			return 0
		}
		consumed = perIdx + 2
	}
	plan.Limit = &perVal
	plan.OffsetParam = name
	plan.PageLimit = perVal
	plan.Complex = true
	plan.Steps = append(plan.Steps,
		relationStep{Name: "limit", Value: perVal},
		relationStep{Name: "offset", Value: queryInput{Name: name, Type: "int64", Nonnegative: true}},
	)
	return consumed
}

func (d *decodedMethod) integer(op pure.Insn) (int64, bool) {
	switch op.Op {
	case pure.OpLOADI8:
		return int64(op.B), true
	case pure.OpLOADINEG:
		return -int64(op.B), true
	case pure.OpLOADI__1, pure.OpLOADI_0, pure.OpLOADI_1, pure.OpLOADI_2, pure.OpLOADI_3, pure.OpLOADI_4, pure.OpLOADI_5, pure.OpLOADI_6, pure.OpLOADI_7:
		return int64(op.Op) - int64(pure.OpLOADI_0), true
	case pure.OpLOADI16:
		return int64(int16(op.B)), true
	case pure.OpLOADI32:
		return int64(int32(uint32(op.B)<<16 | uint32(op.C))), true
	}
	return 0, false
}

func (d *decodedMethod) filterValue(col snapshot.Column, op pure.Insn) (any, bool) {
	if !nativeFilterColumn(col) {
		return nil, false
	}
	if op.Op == pure.OpLOADNIL {
		return nil, true
	}
	switch snapshot.GoType(col.Type, false) {
	case "int64":
		return d.integer(op)
	case "string":
		if op.Op == pure.OpSTRING && int(op.B) < len(d.irep.Pool) {
			pool := d.irep.Pool[op.B]
			if pool.Type == pure.PoolStr || pool.Type == pure.PoolSStr {
				return string(pool.Str), true
			}
		}
	case "bool":
		if op.Op == pure.OpLOADTRUE {
			return true, true
		}
		if op.Op == pure.OpLOADFALSE {
			return false, true
		}
	}
	return nil, false
}

func nativeFilterColumn(col snapshot.Column) bool {
	return col.NativeNullFilter || nativeScalarColumns([]snapshot.Column{col}) ||
		(snapshot.GoType(col.Type, false) == "bool" && col.ValueType == "ActiveModel::Type::Boolean")
}

func emptyAction(vm *pure.MrbState, method snapshot.Method) bool {
	d := readMethod(vm, method)
	return d != nil && len(d.ops) == 2 && d.ops[1].Op == pure.OpRETNIL
}
