package codegen

import (
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// authPlan represents the successful path of a Rails authentication callback.
// Failed or unverifiable authentication executes the original Rails callback.
type authPlan struct {
	cookie                 string
	wardenScope            string
	wardenPasswordNullable bool
	resume                 string
	browserOnly            bool
	browserCache           string
	context                snapshot.CurrentContext
	query                  *queryPlan
	lookups                []contextRecord
	aliases                map[string]contextBinding
	guards                 []contextGuard
	requiredFields         map[string]map[string]bool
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

// authenticationResumeName proves that a successful resume skips every
// instruction in the rejected-authentication branch.
func authenticationResumeName(vm *pure.MrbState, method snapshot.Method) string {
	// A truthy resume result skips the failure path. Rails also commonly
	// emits an explicit early return before a redirect or API error.
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 5 {
		return ""
	}
	o := d.ops
	r := o[1].A
	if !d.selfCall(o[1], r) || o[2].A != r {
		return ""
	}
	switch o[2].Op {
	case pure.OpJMPIF:
		if len(o) != 5 || !d.selfCall(o[3], r) || o[4].Op != pure.OpRETURN ||
			o[4].A != r || branchTarget(o[2]) != o[4].Addr {
			return ""
		}
	case pure.OpJMPNOT:
		if o[3].Op != pure.OpRETNIL || branchTarget(o[2]) != o[4].Addr {
			return ""
		}
	default:
		return ""
	}
	return d.symbol(o[1].B)
}

func controllerMethod(vm *pure.MrbState, controller *snapshot.Controller, name string) *decodedMethod {
	for _, m := range controller.Methods {
		if m.Name == name && m.TopLevelConstants {
			return readMethod(vm, m)
		}
	}
	return nil
}

func memoizedResume(d *decodedMethod) (string, string, string) {
	if d == nil || len(d.ops) != 10 {
		return "", "", ""
	}
	o := d.ops
	r := o[1].A
	if o[1].Op != pure.OpGETCONST || o[2].Op != pure.OpMOVE || o[2].B != uint16(r) {
		return "", "", ""
	}
	temp := o[2].A
	attribute := d.symbol(o[3].B)
	if !d.call(o[3], temp, attribute, 0) || o[4].Op != pure.OpMOVE || o[4].B != uint16(temp) ||
		o[5].Op != pure.OpJMPIF || o[5].A != temp || !d.selfCall(o[6], temp) ||
		o[7].Op != pure.OpMOVE || o[7].A != o[4].A || o[7].B != uint16(temp) ||
		temp != r+1 || !d.call(o[8], r, attribute+"=", 1) || o[9].Op != pure.OpRETURN ||
		o[9].A != o[4].A || branchTarget(o[5]) != o[9].Addr {
		return "", "", ""
	}
	return d.symbol(o[1].B), attribute, d.symbol(o[6].B)
}

func lowerAuthentication(vm *pure.MrbState, snap *snapshot.Snapshot, controller *snapshot.Controller, method snapshot.Method) *authPlan {
	if !snap.Security.NativeSignedCookies || !controller.NativeCookieAccess {
		return nil
	}
	resume := authenticationResumeName(vm, method)
	if resume == "" {
		// A prepended resume callback also admits its successful cookie path.
		resume = method.Name
	}
	d := controllerMethod(vm, controller, resume)
	contextName, attribute, finder := memoizedResume(d)
	browserOnly := false
	var browserCache string
	if finder == "" {
		contextName, attribute, finder, browserCache = conditionalResume(vm, controller, d)
		browserOnly = finder != ""
	}
	if finder == "" {
		return nil
	}
	var current *snapshot.CurrentContext
	for i := range snap.CurrentContexts {
		c := &snap.CurrentContexts[i]
		if c.Name == contextName && c.Attribute == attribute {
			current = c
			break
		}
	}
	if current == nil {
		return nil
	}
	// The lookup can be conditional on cookie presence. Only valid positive
	// cookie IDs enter the generated success path.
	d = controllerMethod(vm, controller, finder)
	if d == nil {
		return nil
	}
	o := d.ops
	guarded := len(o) == 16
	if !guarded && len(o) != 9 {
		return nil
	}
	pos := 1
	r := o[1].A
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
	if model == nil || !model.NativeRead || !model.NativeFindBy || (browserOnly && !model.NativePresent) || model.PrimaryKey != d.symbol(o[pos+1].B) ||
		model.PrimaryKey != "id" || (model.Adapter != "sqlite3" && model.Adapter != "postgresql") {
		return nil
	}
	pk := columnByName(model, model.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" || !nativeScalarColumns([]snapshot.Column{*pk}) {
		return nil
	}
	return &authPlan{cookie: cookie, resume: resume, browserOnly: browserOnly, browserCache: browserCache, context: *current, query: &queryPlan{Model: model, Param: cookie, Columns: []snapshot.Column{*pk}}}
}

// lowerDeviseAuthentication recognizes Devise's authenticate_<scope>! callback
// and plans a Warden session tuple lookup verified against encrypted_password.
func lowerDeviseAuthentication(vm *pure.MrbState, snap *snapshot.Snapshot, controller *snapshot.Controller, cb snapshot.Callback) *authPlan {
	if !snap.Security.NativeSession || !controller.NativeSessionAccess {
		return nil
	}
	if !strings.HasPrefix(cb.Filter, "authenticate_") || !strings.HasSuffix(cb.Filter, "!") {
		return nil
	}
	scope := cb.Filter[len("authenticate_") : len(cb.Filter)-1]
	if !queryParameterName(scope) {
		return nil
	}
	isDevise := strings.Contains(cb.Source, "/devise/")
	if !isDevise && cb.Method != nil {
		if d := readMethod(vm, *cb.Method); d != nil {
			for i := range d.irep.Syms {
				sym := d.symbol(uint16(i))
				if sym == "warden" || sym == "authenticate!" {
					isDevise = true
					break
				}
			}
		}
	}
	if !isDevise {
		return nil
	}
	var model *snapshot.Model
	for i := range snap.Models {
		m := &snap.Models[i]
		if strings.EqualFold(m.SingularKey, scope) || strings.EqualFold(m.Name, goIdent(scope)) {
			model = m
			break
		}
	}
	if model == nil || !model.NativeRead || model.PrimaryKey != "id" ||
		(model.Adapter != "sqlite3" && model.Adapter != "postgresql") {
		return nil
	}
	pk := columnByName(model, model.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" || !nativeScalarColumns([]snapshot.Column{*pk}) {
		return nil
	}
	encPw := columnByName(model, "encrypted_password")
	if encPw == nil || !nativeScalarColumns([]snapshot.Column{*encPw}) {
		return nil
	}
	return &authPlan{
		wardenScope:            scope,
		wardenPasswordNullable: encPw.Nullable,
		context:                snapshot.CurrentContext{Name: "Devise", Attribute: "current_" + scope},
		query:                  &queryPlan{Model: model, Param: "warden_" + scope, Columns: []snapshot.Column{*pk, *encPw}},
		requiredFields:         map[string]map[string]bool{model.Name: {"encrypted_password": true}},
	}
}

// currentParameter recognizes an integer attribute read from a verified
// request-local record. The route resolves the field against its schema.
func (d *decodedMethod) currentParameter(ops []pure.Insn, reg uint32) (string, int) {
	if d.scopeBody || len(ops) < 2 {
		return "", 0
	}
	if d.selfCall(ops[0], reg) {
		name := d.symbol(ops[0].B)
		if strings.HasPrefix(name, "current_") && queryParameterName(name) {
			field := d.symbol(ops[1].B)
			if queryParameterName(field) && d.call(ops[1], reg, field, 0) {
				return name + "." + field, 2
			}
		}
		return "", 0
	}
	if len(ops) < 3 || ops[0].Op != pure.OpGETCONST || ops[0].A != reg {
		return "", 0
	}
	name := d.symbol(ops[0].B)
	member := d.symbol(ops[1].B)
	field := d.symbol(ops[2].B)
	if !queryParameterName(name) || !queryParameterName(member) || !queryParameterName(field) ||
		!d.call(ops[1], reg, member, 0) || !d.call(ops[2], reg, field, 0) {
		return "", 0
	}
	return name + "." + member + "." + field, 3
}

func findSignedCookieInMethod(d *decodedMethod) string {
	if d == nil {
		return ""
	}
	for i := range d.ops {
		if key := d.signedCookie(d.ops[i:], d.ops[i].A); key != "" {
			return key
		}
	}
	return ""
}

// lowerOptionalResume recognizes a non-redirecting resume_session callback that
// checks a signed cookie (e.g. cookies.signed[:session_id]). Anonymous requests
// without that cookie run natively in Go; requests carrying the cookie fall back
// to Ruby so Rails can resume and authorize the session.
func lowerOptionalResume(vm *pure.MrbState, snap *snapshot.Snapshot, controller *snapshot.Controller, method snapshot.Method) (string, bool) {
	if !snap.Security.NativeSignedCookies || !controller.NativeCookieAccess {
		return "", false
	}
	s := AnalyzeMethod(vm, method)
	if s == nil || s.Effects.Calls["redirect_to"] || s.Effects.Calls["render"] {
		return "", false
	}
	if key := findSignedCookieInMethod(readMethod(vm, method)); key != "" {
		return key, true
	}
	for name := range s.Effects.Calls {
		if d := controllerMethod(vm, controller, name); d != nil {
			if key := findSignedCookieInMethod(d); key != "" {
				return key, true
			}
		}
	}
	return "", false
}
