package codegen

import (
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// authPlan represents the successful path of a Rails authentication callback.
// Failed or unverifiable authentication executes the original Rails callback.
type authPlan struct {
	cookie  string
	context snapshot.CurrentContext
	query   *queryPlan
}

func (d *decodedMethod) selfCall(op pure.Insn, reg uint32) bool {
	return op.A == reg && (op.Op == pure.OpSSEND || op.Op == pure.OpSSEND0) && op.C == 0
}

func branchTarget(op pure.Insn) int {
	return op.Next + int(int16(op.B))
}

// signedCookie recognizes cookies.signed[:key].
func (d *decodedMethod) signedCookie(ops []pure.Insn, reg uint32) string {
	if len(ops) < 4 || !d.selfCall(ops[0], reg) || d.symbol(ops[0].B) != "cookies" ||
		!d.call(ops[1], reg, "signed", 0) || ops[2].Op != pure.OpLOADSYM || ops[2].A != reg+1 ||
		!(ops[3].Op == pure.OpGETIDX && ops[3].A == reg || d.call(ops[3], reg, "[]", 1)) {
		return ""
	}
	key := d.symbol(ops[2].B)
	if !queryParameterName(key) {
		return ""
	}
	return key
}

func lowerAuthentication(vm *pure.MrbState, snap *snapshot.Snapshot, controller *snapshot.Controller, method snapshot.Method) *authPlan {
	if !snap.Security.NativeSignedCookies || !controller.NativeCookieAccess {
		return nil
	}
	lookup := func(name string) *decodedMethod {
		for _, m := range controller.Methods {
			if m.Name == name && m.TopLevelConstants {
				return readMethod(vm, m)
			}
		}
		return nil
	}
	// A truthy resume result skips the failure path. Rails also commonly
	// emits an explicit early return before a redirect or API error.
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 5 {
		return nil
	}
	o := d.ops
	r := o[1].A
	if !d.selfCall(o[1], r) || o[2].A != r {
		return nil
	}
	switch o[2].Op {
	case pure.OpJMPIF:
		if len(o) != 5 || !d.selfCall(o[3], r) || o[4].Op != pure.OpRETURN ||
			o[4].A != r || branchTarget(o[2]) != o[4].Addr {
			return nil
		}
	case pure.OpJMPNOT:
		if o[3].Op != pure.OpRETNIL || branchTarget(o[2]) != o[4].Addr {
			return nil
		}
	default:
		return nil
	}
	// resume_session: Current.session ||= find_session_by_cookie
	d = lookup(d.symbol(o[1].B))
	if d == nil || len(d.ops) != 10 {
		return nil
	}
	o = d.ops
	r = o[1].A
	if o[1].Op != pure.OpGETCONST || o[2].Op != pure.OpMOVE || o[2].B != uint16(r) {
		return nil
	}
	temp := o[2].A
	attribute := d.symbol(o[3].B)
	if !d.call(o[3], temp, attribute, 0) || o[4].Op != pure.OpMOVE || o[4].B != uint16(temp) ||
		o[5].Op != pure.OpJMPIF || o[5].A != temp || !d.selfCall(o[6], temp) ||
		o[7].Op != pure.OpMOVE || o[7].A != o[4].A || o[7].B != uint16(temp) ||
		temp != r+1 || !d.call(o[8], r, attribute+"=", 1) || o[9].Op != pure.OpRETURN ||
		o[9].A != o[4].A || branchTarget(o[5]) != o[9].Addr {
		return nil
	}
	var current *snapshot.CurrentContext
	for i := range snap.CurrentContexts {
		c := &snap.CurrentContexts[i]
		if c.Name == d.symbol(o[1].B) && c.Attribute == attribute {
			current = c
			break
		}
	}
	if current == nil {
		return nil
	}
	// The lookup can be conditional on cookie presence. Only valid positive
	// cookie IDs enter the generated success path.
	d = lookup(d.symbol(o[6].B))
	if d == nil {
		return nil
	}
	o = d.ops
	guarded := len(o) == 16
	if !guarded && len(o) != 9 {
		return nil
	}
	pos := 1
	r = o[1].A
	if guarded {
		if o[5].Op != pure.OpJMPNOT || o[5].A != r ||
			o[13].Op != pure.OpJMP || o[13].Next+int(int16(o[13].A)) != o[15].Addr ||
			o[14].Op != pure.OpLOADNIL || o[14].A != r || branchTarget(o[5]) != o[14].Addr ||
			o[15].Op != pure.OpRETURN || o[15].A != r {
			return nil
		}
		pos = 6
	} else if o[8].Op != pure.OpRETURN || o[8].A != r {
		return nil
	}
	if o[pos].Op != pure.OpGETCONST || o[pos].A != r ||
		o[pos+1].Op != pure.OpLOADSYM || o[pos+1].A != r+1 ||
		!d.call(o[pos+6], r, "find_by", 16) {
		return nil
	}
	cookie := d.signedCookie(o[pos+2:], r+2)
	if cookie == "" || (guarded && d.signedCookie(o[1:], r) != cookie) {
		return nil
	}
	model := modelByName(snap, d.symbol(o[pos].B))
	if model == nil || !model.NativeRead || !model.NativeFindBy || model.PrimaryKey != d.symbol(o[pos+1].B) ||
		model.PrimaryKey != "id" || (model.Adapter != "sqlite3" && model.Adapter != "postgresql") {
		return nil
	}
	pk := columnByName(model, model.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" || !nativeScalarColumns([]snapshot.Column{*pk}) {
		return nil
	}
	return &authPlan{cookie: cookie, context: *current, query: &queryPlan{Model: model, Param: cookie, Columns: []snapshot.Column{*pk}}}
}

// currentParameter recognizes a qualified integer attribute read. The route
// must separately prove the corresponding CurrentAttributes binding.
func (d *decodedMethod) currentParameter(ops []pure.Insn, reg uint32) (string, int) {
	if d.scopeBody || len(ops) < 3 || ops[0].Op != pure.OpGETCONST || ops[0].A != reg {
		return "", 0
	}
	name := d.symbol(ops[0].B)
	member := d.symbol(ops[1].B)
	if !queryParameterName(name) || !queryParameterName(member) ||
		!d.call(ops[1], reg, member, 0) || !d.call(ops[2], reg, "id", 0) {
		return "", 0
	}
	return name + "." + member + ".id", 3
}

func (a *authPlan) associationFor(snap *snapshot.Snapshot, delegate string) *snapshot.Association {
	if !containsString(a.context.Delegates, delegate) {
		return nil
	}
	assoc := associationByName(a.query.Model, delegate)
	if assoc == nil || assoc.Macro != "belongs_to" || !validAssociation(snap, a.query.Model, assoc) {
		return nil
	}
	target := modelByName(snap, assoc.ClassName)
	if target.PrimaryKey != "id" {
		return nil
	}
	return assoc
}

func (a *authPlan) input(snap *snapshot.Snapshot, in queryInput) string {
	name, ok := strings.CutPrefix(in.Name, a.context.Name+".")
	member, ok2 := strings.CutSuffix(name, ".id")
	if !ok || !ok2 {
		return ""
	}
	if member == a.context.Attribute {
		return "identity.ID"
	}
	assoc := a.associationFor(snap, member)
	if assoc == nil {
		return ""
	}
	a.query.association(assoc)
	return "identity." + goIdent(assoc.Name) + ".ID"
}

// bind exposes verified request-local records to typed ERB expressions.
func (a *authPlan) bind(c *pageCompiler) {
	c.vars[a.context.Name+"."+a.context.Attribute] = binding{model: a.query.Model, goExpr: "identity", related: true}
	for _, name := range a.context.Delegates {
		if assoc := a.associationFor(c.snap, name); assoc != nil {
			target := modelByName(c.snap, assoc.ClassName)
			c.vars[a.context.Name+"."+name] = binding{model: target, goExpr: "identity." + goIdent(name), related: true}
		}
	}
}

func (a *authPlan) project(c *pageCompiler) bool {
	c.useField(a.query.Model, a.query.Model.PrimaryKey)
	a.query.Columns = selectedColumns(a.query.Model, c.fields[a.query.Model.Name])
	for _, name := range a.context.Delegates {
		assoc := a.associationFor(c.snap, name)
		if assoc == nil {
			continue
		}
		target := modelByName(c.snap, assoc.ClassName)
		if len(c.fields[target.Name]) != 0 {
			a.query.association(assoc)
		}
	}
	for i := range a.query.Associations {
		use := &a.query.Associations[i]
		target := modelByName(c.snap, use.ClassName)
		c.useField(target, target.PrimaryKey)
		use.Columns = selectedColumns(target, c.fields[target.Name])
		if !nativeScalarColumns(use.Columns) {
			return false
		}
	}
	return nativeScalarColumns(a.query.Columns) && validQuery(c.snap, a.query)
}
