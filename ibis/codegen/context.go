package codegen

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// A context record is populated by a proven CurrentAttributes setter after
// authentication. Its query is evaluated after the preceding callbacks.
type contextRecord struct {
	context  snapshot.CurrentContext
	query    *queryPlan
	variable string
	ivar     string
}

type contextBinding struct {
	model       *snapshot.Model
	query       *queryPlan
	expr        string
	association *snapshot.Association
}

// contextGuard is the success path of an early-return authorization callback.
// after identifies how many context lookups preceded the check.
type contextGuard struct {
	terms []contextPredicate
	any   bool
	after int
}

type contextPredicate struct {
	left, right  string
	boolField    string
	boolNullable bool
	query        *queryPlan
}

func guardQueryName(page string, guard, term int) string {
	name := page + "Guard" + strconv.Itoa(guard)
	if term != 0 {
		name += "Term" + strconv.Itoa(term)
	}
	return name
}

func (a *authPlan) records() []contextRecord {
	records := []contextRecord{{context: a.context, query: a.query, variable: "identity"}}
	return append(records, a.lookups...)
}

func (r contextRecord) name() string { return r.context.Name + "." + r.context.Attribute }

func (r contextRecord) associations(snap *snapshot.Snapshot, name string) *snapshot.Association {
	assoc := associationByName(r.query.Model, name)
	if assoc == nil || assoc.Macro != "belongs_to" || !validAssociation(snap, r.query.Model, assoc) {
		return nil
	}
	return assoc
}

func (a *authPlan) bindings(snap *snapshot.Snapshot) map[string]contextBinding {
	result := map[string]contextBinding{}
	for _, r := range a.records() {
		result[r.name()] = contextBinding{model: r.query.Model, query: r.query, expr: r.variable}
		if r.ivar != "" {
			result[r.ivar] = contextBinding{model: r.query.Model, query: r.query, expr: r.variable}
		}
		for _, name := range r.context.Delegates {
			assoc := r.associations(snap, name)
			if assoc != nil {
				result[r.context.Name+"."+name] = contextBinding{model: modelByName(snap, assoc.ClassName), query: r.query, expr: r.variable + "." + goIdent(name), association: assoc}
			}
		}
	}
	if a.wardenScope != "" {
		result["current_"+a.wardenScope] = contextBinding{model: a.query.Model, query: a.query, expr: "identity"}
	}
	for name, alias := range a.aliases {
		result[name] = alias
	}
	return result
}

func (a *authPlan) field(snap *snapshot.Snapshot, path string, typ string) (string, *snapshot.Column) {
	dot := strings.LastIndexByte(path, '.')
	if dot < 0 {
		return "", nil
	}
	b, ok := a.bindings(snap)[path[:dot]]
	if !ok || b.model == nil {
		return "", nil
	}
	field := path[dot+1:]
	// Rails' id accessor denotes the primary key, even for models whose
	// primary key has another name. The current typed id proof is int64.
	if field == "id" && b.model.PrimaryKey != "id" {
		return "", nil
	}
	col := columnByName(b.model, field)
	if col == nil || (snapshot.GoType(col.Type, col.Nullable) != typ && !(typ == "string" && snapshot.GoType(col.Type, col.Nullable) == "sql.NullString")) || !nativeScalarColumns([]snapshot.Column{*col}) {
		return "", nil
	}
	if a.requiredFields == nil {
		a.requiredFields = map[string]map[string]bool{}
	}
	if a.requiredFields[b.model.Name] == nil {
		a.requiredFields[b.model.Name] = map[string]bool{}
	}
	a.requiredFields[b.model.Name][field] = true
	if b.association != nil {
		b.query.association(b.association)
	}
	return b.expr + "." + goIdent(field), col
}

func (a *authPlan) value(snap *snapshot.Snapshot, path string) string {
	value, _ := a.field(snap, path, "int64")
	return value
}

func (a *authPlan) input(snap *snapshot.Snapshot, in queryInput) string {
	return a.value(snap, in.Name)
}

func (a *authPlan) bind(c *pageCompiler) {
	for name, b := range a.bindings(c.snap) {
		c.vars[name] = binding{model: b.model, goExpr: b.expr, related: true}
	}
}

func (a *authPlan) project(c *pageCompiler) bool {
	for model, fields := range a.requiredFields {
		for field := range fields {
			c.useField(modelByName(c.snap, model), field)
		}
	}
	// Project referenced delegates and aliases using the same association
	// descriptors as ordinary typed relation loads.
	for _, r := range a.records() {
		for _, name := range r.context.Delegates {
			assoc := r.associations(c.snap, name)
			if assoc != nil && len(c.fields[assoc.ClassName]) != 0 {
				r.query.association(assoc)
			}
		}
	}
	for _, r := range a.records() {
		c.useField(r.query.Model, r.query.Model.PrimaryKey)
		r.query.Columns = selectedColumns(r.query.Model, c.fields[r.query.Model.Name])
		if !nativeScalarColumns(r.query.Columns) || !validQuery(c.snap, r.query) {
			return false
		}
		for i := range r.query.Associations {
			use := &r.query.Associations[i]
			if use.Macro != "belongs_to" {
				return false
			}
			target := modelByName(c.snap, use.ClassName)
			c.useField(target, target.PrimaryKey)
			use.Columns = selectedColumns(target, c.fields[target.Name])
			if !nativeScalarColumns(use.Columns) {
				return false
			}
		}
	}
	return true
}

// downcaseSize recognizes String#downcase and its safe-navigation form.
// The router admits present ASCII strings, so both forms have the same
// success-path semantics.
func (d *decodedMethod) downcaseSize(ops []pure.Insn, reg uint32) int {
	if !d.contextLookup || !d.pathDowncase || len(ops) == 0 {
		return 0
	}
	if d.call(ops[0], reg, "downcase", 0) {
		return 1
	}
	if len(ops) >= 3 && ops[0].Op == pure.OpMOVE && ops[0].A == reg+1 && ops[0].B == uint16(reg) &&
		ops[1].Op == pure.OpJMPNIL && ops[1].A == reg+1 && d.call(ops[2], reg, "downcase", 0) &&
		branchTarget(ops[1]) == ops[2].Next {
		return 3
	}
	return 0
}

// slugExpression recognizes the two-part string interpolation idiom used
// for a tenant/resource slug. Both parts must be plain path parameters;
// the renderer never evaluates a Ruby expression to construct the bind.
func (d *decodedMethod) slugExpression(ops []pure.Insn, reg uint32) (queryInput, int) {
	if !d.contextLookup || !d.pathInterpolation || len(ops) < 11 {
		return queryInput{}, 0
	}
	stringValue := func(op pure.Insn, register uint32) (string, bool) {
		if op.Op != pure.OpSTRING || op.A != register || int(op.B) >= len(d.irep.Pool) {
			return "", false
		}
		pool := d.irep.Pool[op.B]
		if pool.Type != pure.PoolStr && pool.Type != pure.PoolSStr {
			return "", false
		}
		return string(pool.Str), true
	}
	concat := func(pos int) bool { return pos < len(ops) && ops[pos].Op == pure.OpSTRCAT && ops[pos].A == reg }
	empty, ok := stringValue(ops[0], reg)
	first, n := d.parameter(ops[1:], reg+1)
	pos := 1 + n
	if !ok || empty != "" || n == 0 || !concat(pos) || pos+2 >= len(ops) {
		return queryInput{}, 0
	}
	separator, literal := stringValue(ops[pos+1], reg+1)
	if !literal || !concat(pos+2) {
		return queryInput{}, 0
	}
	pos += 3
	second, m := d.parameter(ops[pos:], reg+1)
	pos += m
	if m == 0 || !concat(pos) {
		return queryInput{}, 0
	}
	pos++
	input := queryInput{Name: first, Type: "string", JoinParam: second, Separator: separator}
	if n := d.downcaseSize(ops[pos:], reg); n != 0 {
		input.Lowercase = true
		pos += n
	}
	return input, pos
}

// lowerContextCallback proves either a primary-key relation lookup assigned
// to a standard CurrentAttributes setter, or a first-level belongs-to alias.
// All inputs must come from callbacks already proved in this request.
func (a *authPlan) lowerContextCallback(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method) bool {
	if !method.TopLevelConstants || !snap.App.NativeQueryParams {
		return false
	}
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 7 {
		return false
	}
	o := d.ops
	root, rhs := o[1], o[2]
	move, set, ret := o[len(o)-3], o[len(o)-2], o[len(o)-1]
	if root.Op != pure.OpGETCONST || rhs.Op != pure.OpGETCONST || rhs.A != root.A+1 ||
		move.Op != pure.OpMOVE || move.A+1 != root.A || move.B != uint16(rhs.A) || ret.Op != pure.OpRETURN || ret.A != move.A {
		return false
	}
	attribute, ok := strings.CutSuffix(d.symbol(set.B), "=")
	if !ok || !d.call(set, root.A, attribute+"=", 1) {
		return false
	}
	var context *snapshot.CurrentContext
	for i := range snap.CurrentContexts {
		c := &snap.CurrentContexts[i]
		if c.Name == d.symbol(root.B) && c.Attribute == attribute {
			context = c
			break
		}
	}
	if context == nil {
		return false
	}
	name := context.Name + "." + context.Attribute
	bindings := a.bindings(snap)
	if _, exists := bindings[name]; exists {
		return false
	}
	// Current.organization = Current.project.organization (or its safe
	// navigation form). The source record is present on every proven path.
	member := 0
	if len(o) == 8 {
		member = 4
	} else if len(o) == 10 && o[4].Op == pure.OpMOVE && o[4].A == rhs.A+1 && o[4].B == uint16(rhs.A) &&
		o[5].Op == pure.OpJMPNIL && o[5].A == o[4].A && branchTarget(o[5]) == move.Addr {
		member = 6
	}
	if member != 0 && d.call(o[3], rhs.A, d.symbol(o[3].B), 0) && d.call(o[member], rhs.A, d.symbol(o[member].B), 0) {
		source, found := bindings[d.symbol(rhs.B)+"."+d.symbol(o[3].B)]
		if !found || source.association != nil {
			return false
		}
		assoc := associationByName(source.model, d.symbol(o[member].B))
		if assoc == nil || assoc.Macro != "belongs_to" || !validAssociation(snap, source.model, assoc) {
			return false
		}
		source.query.association(assoc)
		if a.aliases == nil {
			a.aliases = map[string]contextBinding{}
		}
		a.aliases[name] = contextBinding{model: modelByName(snap, assoc.ClassName), query: source.query, expr: source.expr + "." + goIdent(assoc.Name), association: assoc}
		return true
	}
	plan := &queryPlan{Model: modelByName(snap, d.symbol(rhs.B))}
	ops := o[3 : len(o)-3]
	// Current.account.organizations.find_by!(...) starts from a proved
	// has-many reflection. Capture the same foreign-key constraint on the
	// target Rails relation before compiling its remaining calls.
	if len(ops) >= 3 && d.call(ops[0], rhs.A, d.symbol(ops[0].B), 0) && d.call(ops[1], rhs.A, d.symbol(ops[1].B), 0) {
		sourceName := d.symbol(rhs.B) + "." + d.symbol(ops[0].B)
		source, found := bindings[sourceName]
		if !found {
			return false
		}
		assoc := associationByName(source.model, d.symbol(ops[1].B))
		if assoc == nil || assoc.Macro != "has_many" || !assoc.NativeCollection || assoc.Polymorphic {
			return false
		}
		target := modelByName(snap, assoc.ClassName)
		if target == nil || target.Adapter != source.model.Adapter {
			return false
		}
		fk := columnByName(target, assoc.ForeignKey)
		if fk == nil || snapshot.GoType(fk.Type, fk.Nullable) != "int64" || !nativeScalarColumns([]snapshot.Column{*fk}) {
			return false
		}
		input := queryInput{Name: sourceName + ".id", Type: "int64", Current: true}
		if a.input(snap, input) == "" {
			return false
		}
		plan.Model = target
		plan.Filters = []queryFilter{{Column: assoc.ForeignKey, Value: input}}
		plan.Steps = []relationStep{{Name: "where", Filters: plan.Filters}}
		ops = ops[2:]
	}
	model := plan.Model
	if model == nil || !model.NativeRead || !model.NativeFindBy || model.Adapter != a.query.Model.Adapter {
		return false
	}
	d.contextLookup = true
	d.pathInterpolation = snap.App.NativeStringHelpers
	d.pathDowncase = snap.App.NativeStringDowncase
	d.pathParameters = snap.App.NativePathParams
	d.requestHost = snap.App.NativeRequestHost
	plan = d.lowerRelation(snap, plan, ops, rhs.A)
	if plan == nil || (plan.Param == "" && !plan.UniqueLookup) || plan.Fresh {
		return false
	}
	for _, in := range plan.inputs() {
		if in.Current {
			if a.input(snap, in) == "" {
				return false
			}
		} else if in.Session || !plan.UniqueLookup || (in.Type != "string" && in.Type != "int64") {
			return false
		}
	}
	for _, assoc := range plan.Associations {
		if assoc.Macro != "belongs_to" {
			return false
		}
	}
	a.lookups = append(a.lookups, contextRecord{context: *context, query: plan, variable: "context" + strconv.Itoa(len(a.lookups))})
	return true
}

// lowerSlugOrIDContextCallback recognizes a set_organization-style before_action
// that resolves a path parameter (:shortcode or :id) against a unique slug
// column (LOWER(col) = ?) or integer primary key (id = ?), assigns @ivar (and
// optionally Current.<attr>), and raises RecordNotFound if missing.
func (a *authPlan) lowerSlugOrIDContextCallback(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method, requiredParts []string) (string, bool) {
	if !method.TopLevelConstants || !snap.App.NativeQueryParams {
		return "", false
	}
	d, ops := decodeOuterIrepOps(vm, method)
	if d == nil || len(ops) < 10 {
		return "", false
	}
	var ivar string
	var currentAttr string
	var model *snapshot.Model
	syms := map[string]bool{}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return "", false
		case pure.OpSETIV:
			name := d.symbol(op.B)
			if ivar != "" && ivar != name {
				return "", false
			}
			ivar = name
		case pure.OpGETCONST:
			sym := d.symbol(op.B)
			if m := modelByName(snap, sym); m != nil && m.NativeRead && m.NativeFindBy && m.NativeLookup && m.PrimaryKey == "id" && m.Adapter == a.query.Model.Adapter {
				if model != nil && model != m {
					return "", false
				}
				model = m
			}
		case pure.OpSEND, pure.OpSEND0, pure.OpSSEND, pure.OpSSEND0:
			sym := d.symbol(op.B)
			if attr, ok := strings.CutSuffix(sym, "="); ok && attr != "" && op.C == 1 {
				for _, ctx := range snap.CurrentContexts {
					if ctx.Name == "Current" && ctx.Attribute == attr {
						currentAttr = attr
						break
					}
				}
			}
		}
	}
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		syms[sym] = true
		switch sym {
		case "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete", "redirect_to", "render", "head":
			return "", false
		}
	}
	if ivar == "" || model == nil || !syms["find_by"] || !syms["downcase"] {
		return "", false
	}
	var param string
	for _, cand := range []string{"shortcode", "id"} {
		if syms[cand] && containsString(requiredParts, cand) {
			param = cand
			break
		}
	}
	if param == "" {
		return "", false
	}
	var slugCol string
	for _, p := range d.irep.Pool {
		if p.Type != pure.PoolStr && p.Type != pure.PoolSStr {
			continue
		}
		s := string(p.Str)
		if idx := strings.Index(s, "LOWER("); idx >= 0 {
			rest := s[idx+len("LOWER("):]
			if closeIdx := strings.IndexByte(rest, ')'); closeIdx > 0 {
				cand := strings.TrimSpace(rest[:closeIdx])
				if col := columnByName(model, cand); col != nil && (snapshot.GoType(col.Type, false) == "string") && nativeScalarColumns([]snapshot.Column{*col}) {
					slugCol = cand
					break
				}
			}
		}
	}
	if slugCol == "" {
		return "", false
	}
	bindings := a.bindings(snap)
	if _, exists := bindings[ivar]; exists {
		return "", false
	}
	if currentAttr != "" {
		ctxKey := "Current." + currentAttr
		if existing, exists := bindings[ctxKey]; exists {
			if existing.model != model {
				return "", false
			}
			if a.aliases == nil {
				a.aliases = map[string]contextBinding{}
			}
			a.aliases[ivar] = existing
			return "", true
		}
	}
	var ctxSpec snapshot.CurrentContext
	if currentAttr != "" {
		ctxSpec = snapshot.CurrentContext{Name: "Current", Attribute: currentAttr}
	} else {
		ctxSpec = snapshot.CurrentContext{Name: "Ivar", Attribute: strings.TrimPrefix(ivar, "@")}
	}
	slugInput := queryInput{Name: param, Type: "string", Lowercase: true}
	optIDInput := queryInput{Name: param, Type: "int64", OptionalInt64: true}
	limit := int64(2)
	filters := []queryFilter{
		{Column: slugCol, Value: slugInput},
		{Column: "id", Value: optIDInput},
	}
	plan := &queryPlan{
		Model:        model,
		UniqueLookup: true,
		Complex:      true,
		Limit:        &limit,
		Filters:      filters,
		Steps: []relationStep{
			{Name: "where_slug_or_id", Filters: filters},
			{Name: "limit", Value: limit},
		},
	}
	a.lookups = append(a.lookups, contextRecord{
		context:  ctxSpec,
		query:    plan,
		variable: "context" + strconv.Itoa(len(a.lookups)),
		ivar:     ivar,
	})
	if currentAttr != "" {
		return ctxSpec.Name + "." + ctxSpec.Attribute, true
	}
	return "", true
}

// lowerContextGuard proves a short-circuit early return. Only homogeneous
// AND or OR chains of verified, side-effect-free predicates are admitted.
func (a *authPlan) lowerContextGuard(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method) bool {
	if !method.TopLevelConstants {
		return false
	}
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 7 {
		return false
	}
	o := d.ops
	reg := o[1].A
	end := -1
	for i := 2; i+2 < len(o); i++ {
		if o[i].Op == pure.OpJMPNOT && o[i].A == reg && o[i+1].Op == pure.OpRETNIL &&
			branchTarget(o[i]) == o[i+2].Addr {
			end = i
			break
		}
	}
	if end < 0 {
		return a.lowerCurrentBooleanGuard(d, snap)
	}
	guard := contextGuard{after: len(a.lookups)}
	start := 1
	for i := start; i <= end; i++ {
		if i != end && o[i].Op != pure.OpJMPIF && o[i].Op != pure.OpJMPNOT {
			continue
		}
		if i != end {
			any := o[i].Op == pure.OpJMPIF
			if o[i].A != reg || branchTarget(o[i]) != o[end].Addr || (start != 1 && guard.any != any) {
				return false
			}
			guard.any = any
		}
		term, ok := a.lowerContextPredicate(snap, d, o[start:i], reg)
		if !ok {
			return false
		}
		guard.terms = append(guard.terms, term)
		start = i + 1
	}
	a.guards = append(a.guards, guard)
	return true
}

func (a *authPlan) lowerContextPredicate(snap *snapshot.Snapshot, d *decodedMethod, ops []pure.Insn, reg uint32) (contextPredicate, bool) {
	d.snap, d.auth = snap, a
	if len(ops) == 7 && ops[6].Op == pure.OpEQ && ops[6].A == reg && snap.App.NativeIntegerEquality {
		left, n := d.currentParameter(ops, reg)
		right, m := d.currentParameter(ops[3:], reg+1)
		if n == 3 && m == 3 {
			l, r := a.value(snap, left), a.value(snap, right)
			if l != "" && r != "" {
				return contextPredicate{left: l, right: r}, true
			}
		}
	}
	if len(ops) < 2 || ops[0].Op != pure.OpGETCONST || ops[0].A != reg {
		return contextPredicate{}, false
	}
	model := modelByName(snap, d.symbol(ops[0].B))
	if model == nil || !model.NativeRead || !model.NativeExists || model.Adapter != a.query.Model.Adapter {
		return contextPredicate{}, false
	}
	ops = ops[1:]
	plan := &queryPlan{Model: model, Exists: true}
	plan.ExistsDirect = d.lowerPredicates(plan, ops, reg, "exists?") == len(ops)
	if !plan.ExistsDirect {
		// Relation.where(...).scope(...).exists? uses the same proven
		// relation lowering. Only filter chains are eligible here.
		plan = &queryPlan{Model: model, Exists: true}
		if !d.call(ops[len(ops)-1], reg, "exists?", 0) {
			return contextPredicate{}, false
		}
		ops = ops[:len(ops)-1]
		for len(ops) != 0 {
			n := d.lowerRelationStep(plan, ops, reg)
			if n == 0 {
				return contextPredicate{}, false
			}
			ops = ops[n:]
		}
	}
	if len(plan.Filters) == 0 || len(plan.Orders) != 0 || plan.Limit != nil || plan.Offset != nil || plan.LimitParam != "" || plan.OffsetParam != "" {
		return contextPredicate{}, false
	}
	for _, in := range plan.inputs() {
		if !in.Current || a.input(snap, in) == "" {
			return contextPredicate{}, false
		}
	}
	return contextPredicate{query: plan}, true
}

// lowerCurrentBooleanGuard recognizes `unless Current.user&.flag?; redirect_to ...; end`
// (or `return if Current.user&.flag?`), projecting the boolean column onto auth.query.
func (a *authPlan) lowerCurrentBooleanGuard(d *decodedMethod, snap *snapshot.Snapshot) bool {
	o := d.ops
	if len(o) < 7 {
		return false
	}
	reg := o[1].A
	if o[1].Op != pure.OpGETCONST || !d.call(o[2], reg, d.symbol(o[2].B), 0) {
		return false
	}
	contextKey := d.symbol(o[1].B) + "." + d.symbol(o[2].B)
	b, ok := a.bindings(snap)[contextKey]
	if !ok || b.model == nil {
		return false
	}
	pos := 3
	if pos+1 < len(o) && o[pos].Op == pure.OpMOVE && o[pos].A == reg+1 && o[pos].B == uint16(reg) &&
		o[pos+1].Op == pure.OpJMPNIL && o[pos+1].A == reg+1 {
		pos += 2
	}
	if pos+1 >= len(o) {
		return false
	}
	predSym := d.symbol(o[pos].B)
	if !strings.HasSuffix(predSym, "?") || !d.call(o[pos], reg, predSym, 0) {
		return false
	}
	field := strings.TrimSuffix(predSym, "?")
	col := columnByName(b.model, field)
	if col == nil || col.Type != "boolean" || !nativeScalarColumns([]snapshot.Column{*col}) {
		return false
	}
	branch := o[pos+1]
	if branch.A != reg {
		return false
	}
	isNilReturnAt := func(idx int) bool {
		if idx < 0 || idx >= len(o) {
			return false
		}
		if o[idx].Op == pure.OpRETNIL || (o[idx].Op == pure.OpRETURN && o[idx].A == reg) {
			return true
		}
		if o[idx].Op == pure.OpLOADNIL && idx+1 < len(o) {
			next := o[idx+1]
			if next.Op == pure.OpRETURN && next.A == o[idx].A {
				return true
			}
			if next.Op == pure.OpJMP {
				jmpTarget := next.Next + int(int16(next.A))
				for k := idx + 2; k < len(o); k++ {
					if o[k].Addr == jmpTarget && o[k].Op == pure.OpRETURN && o[k].A == o[idx].A {
						return true
					}
				}
			}
		}
		return false
	}
	validReturn := false
	switch branch.Op {
	case pure.OpJMPIF:
		target := branchTarget(branch)
		for i := pos + 2; i < len(o); i++ {
			if o[i].Addr == target {
				validReturn = isNilReturnAt(i)
				break
			}
		}
	case pure.OpJMPNOT:
		validReturn = isNilReturnAt(pos + 2)
	}
	if !validReturn {
		return false
	}
	expr, _ := a.field(snap, contextKey+"."+field, snapshot.GoType(col.Type, col.Nullable))
	if expr == "" {
		return false
	}
	a.guards = append(a.guards, contextGuard{
		after: len(a.lookups),
		terms: []contextPredicate{{boolField: expr, boolNullable: col.Nullable}},
	})
	return true
}

// pathParameter records the type and admitted syntax of a path segment.
type pathParameter struct {
	name, typ string
}

// pathParameters lists the route inputs consumed by proven context and action
// lookups. A conflicting use of the same segment invalidates native dispatch.
func pathParameters(auth *authPlan, plan *queryPlan) ([]pathParameter, bool) {
	var paths []pathParameter
	add := func(name, typ string) bool {
		if name == "" {
			return true
		}
		for i, path := range paths {
			if path.name == name {
				if path.typ == typ {
					return true
				}
				if (path.typ == "string" && typ == "optional_int64") || (path.typ == "optional_int64" && typ == "string") {
					paths[i].typ = "string"
					return true
				}
				return false
			}
		}
		if typ == "optional_int64" {
			typ = "string"
		}
		paths = append(paths, pathParameter{name, typ})
		return true
	}
	if auth != nil {
		for _, lookup := range auth.lookups {
			if !add(lookup.query.Param, "int64") {
				return nil, false
			}
			for _, in := range lookup.query.inputs() {
				if in.Current || in.Host {
					continue
				}
				inType := in.Type
				if in.OptionalInt64 {
					inType = "optional_int64"
				}
				if !add(in.Name, inType) || !add(in.JoinParam, "string") {
					return nil, false
				}
			}
		}
	}
	if !add(plan.Param, "int64") {
		return nil, false
	}
	return paths, true
}

func contextInputName(lookup, index int) string {
	return fmt.Sprintf("context%dInput%d", lookup, index)
}

func contextInputExpression(in queryInput) string {
	expr := "params.Get(" + strconv.Quote(in.Name) + ")"
	if in.JoinParam != "" {
		expr += " + " + strconv.Quote(in.Separator) + " + params.Get(" + strconv.Quote(in.JoinParam) + ")"
	}
	if in.Lowercase {
		expr = "strings.ToLower(" + expr + ")"
	}
	return expr
}

func emitContextInputs(b *bytes.Buffer, page *compiledPage) {
	if page.auth == nil {
		return
	}
	for i, lookup := range page.auth.lookups {
		if lookup.query.Param != "" {
			fmt.Fprintf(b, "contextID%d, err := strconv.ParseInt(params.Get(%q), 10, 64); if err != nil || contextID%d <= 0 { return ibishttp.ErrFallback }\n", i, lookup.query.Param, i)
		}
		for j, in := range lookup.query.inputs() {
			if in.Current {
				continue
			}
			name := contextInputName(i, j)
			if in.Host {
				fmt.Fprintf(b, "%s, ok := ibishttp.RequestHost(r); if !ok { return ibishttp.ErrFallback }\n", name)
			} else if in.OptionalInt64 {
				fmt.Fprintf(b, "var %s int64\nif v, err := strconv.ParseInt(params.Get(%q), 10, 64); err == nil && v > 0 { %s = v }\n", name, in.Name, name)
			} else if in.Type == "int64" {
				fmt.Fprintf(b, "%s, err := strconv.ParseInt(params.Get(%q), 10, 64); if err != nil || %s <= 0 { return ibishttp.ErrFallback }\n", name, in.Name, name)
			} else {
				fmt.Fprintf(b, "%s := %s\n", name, contextInputExpression(in))
			}
		}
	}
}

func emitContextLoads(b *bytes.Buffer, snap *snapshot.Snapshot, page *compiledPage, adapter string) {
	emitGuards := func(after int) {
		for i, guard := range page.auth.guards {
			if guard.after != after {
				continue
			}
			result := page.name + "Guard" + strconv.Itoa(i) + "OK"
			fmt.Fprintf(b, "%s := %t\n", result, !guard.any)
			for j, term := range guard.terms {
				condition := result
				if guard.any {
					condition = "!" + result
				}
				fmt.Fprintf(b, "if %s {\n", condition)
				if term.boolField != "" {
					if term.boolNullable {
						fmt.Fprintf(b, "%s = %s.Valid && %s.Bool\n", result, term.boolField, term.boolField)
					} else {
						fmt.Fprintf(b, "%s = %s\n", result, term.boolField)
					}
				} else if term.query == nil {
					fmt.Fprintf(b, "%s = %s == %s\n", result, term.left, term.right)
				} else {
					name := guardQueryName(page.name, i, j)
					args := ""
					for _, in := range term.query.inputs() {
						args += ", " + page.auth.input(snap, in)
					}
					if adapter == "postgresql" {
						fmt.Fprintf(b, "%s, err = %sCheck(r.Context(), db%s)\n", result, name, args)
					} else {
						fmt.Fprintf(b, "%s, err = %sCheck(r.Context(), %sStmt%s)\n", result, name, name, args)
					}
					b.WriteString("if err != nil { return ibishttp.ErrFallback }\n")
				}
				b.WriteString("}\n")
			}
			fmt.Fprintf(b, "if !%s { return ibishttp.ErrFallback }\n", result)
		}
	}
	emitGuards(0)
	for i, lookup := range page.auth.lookups {
		name := page.name + "Context" + strconv.Itoa(i)
		args := ", 0"
		if lookup.query.Param != "" {
			args = fmt.Sprintf(", contextID%d", i)
		}
		for j, input := range lookup.query.inputs() {
			if input.Current {
				args += ", " + page.auth.input(snap, input)
			} else {
				args += ", " + contextInputName(i, j)
			}
		}
		if adapter == "postgresql" {
			fmt.Fprintf(b, "%sRows, err := %sLoad(r.Context(), db%s)\n", name, name, args)
		} else {
			fmt.Fprintf(b, "%sRows, err := %sLoad(r.Context(), db, %sStmt, nil%s)\n", name, name, name, args)
		}
		fmt.Fprintf(b, "if err != nil || len(%sRows) != 1 { return ibishttp.ErrFallback }; %s := %sRows[0]\n", name, lookup.variable, name)
		emitGuards(i + 1)
	}
}

// emitExistenceCheck uses Rails' captured constant projection. It does not
// construct model records just to decide whether an authorized row exists.
func emitExistenceCheck(b *bytes.Buffer, snap *snapshot.Snapshot, name string, plan *queryPlan) {
	sql, args, _ := railsQuery(snap, plan)
	fmt.Fprintf(b, "const %sSQL = %q\n", name, sql)
	fmt.Fprintf(b, "func %sCheck(ctx context.Context, ", name)
	if plan.Model.Adapter == "postgresql" {
		b.WriteString("db *ibisdb.Pool")
	} else {
		b.WriteString("stmt *sql.Stmt")
	}
	for i, input := range plan.inputs() {
		fmt.Fprintf(b, ", input%d %s", i, input.Type)
	}
	b.WriteString(") (bool, error) {\n")
	if plan.Model.Adapter == "postgresql" {
		fmt.Fprintf(b, "rows, err := db.Query(ctx, %sSQL%s); if err != nil { return false, err }; found := rows.Next(); rows.Close(); return found, rows.Err()\n", name, args)
	} else {
		fmt.Fprintf(b, "rows, err := stmt.QueryContext(ctx%s); if err != nil { return false, err }; found := rows.Next(); if err := rows.Close(); err != nil { return false, err }; return found, rows.Err()\n", args)
	}
	b.WriteString("}\n")
}

// hostParameter recognizes the Rails request host as a live SQL input.
// Dispatch restricts this path to canonical direct HTTP hostnames.
func (d *decodedMethod) hostParameter(ops []pure.Insn, reg uint32) (queryInput, int) {
	if !d.contextLookup || !d.requestHost || len(ops) < 2 ||
		!d.selfCall(ops[0], reg) || d.symbol(ops[0].B) != "request" || !d.call(ops[1], reg, "host", 0) {
		return queryInput{}, 0
	}
	n := 2
	if d.pathDowncase && len(ops) > n && d.call(ops[n], reg, "downcase", 0) {
		n++
	}
	return queryInput{Name: "host", Type: "string", Host: true}, n
}
