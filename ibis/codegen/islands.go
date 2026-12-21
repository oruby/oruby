package codegen

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func (c *pageCompiler) islandArg(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	switch expr {
	case "true":
		return "true", true
	case "false":
		return "false", true
	case "nil":
		return "nil", true
	}
	if n, err := strconv.ParseInt(expr, 10, 64); err == nil {
		return "int64(" + strconv.FormatInt(n, 10) + ")", true
	}
	if v, ok := c.value(expr); ok {
		return v, true
	}
	return "", false
}

// rubyIslandHelper lowers a request-independent application helper that cannot
// be statically captured (e.g. contains conditionals or calls other Ruby
// methods) into a pooled Ruby island call inside the native Go renderer.
func (c *pageCompiler) rubyIslandHelper(out *strings.Builder, w string, method snapshot.Method, args []string) bool {
	if c.controller == nil || c.vm == nil || method.Closure || method.RITE == "" {
		return false
	}
	summary := AnalyzeMethod(c.vm, method)
	if summary == nil || summary.Truncated || summary.HasOptArgs || summary.Closure ||
		summary.Arity != len(args) || !summary.Effects.RequestIndependent() {
		return false
	}
	goArgs := make([]string, 0, len(args))
	for _, arg := range args {
		goArg, ok := c.islandArg(arg)
		if !ok {
			return false
		}
		goArgs = append(goArgs, goArg)
	}
	callArgs := ""
	if len(goArgs) > 0 {
		callArgs = ", " + strings.Join(goArgs, ", ")
	}
	fmt.Fprintf(out, "if islandVal, islandSafe, err := bridge.RenderHelperHTML(ctx, %q, %q%s); err != nil {\n",
		c.controller.Name, method.Name, callArgs)
	out.WriteString("return ibishttp.ErrFallback\n")
	out.WriteString("} else if islandSafe {\n")
	fmt.Fprintf(out, "%s.WriteString(islandVal)\n", w)
	out.WriteString("} else {\n")
	fmt.Fprintf(out, "view.WriteEscaped(%s, islandVal)\n", w)
	out.WriteString("}\n")
	if !containsString(c.islands, method.Name) {
		c.islands = append(c.islands, method.Name)
	}
	return true
}

// rubyIslandPartial lowers an unlowered literal partial with scalar locals
// into a pooled Ruby island call, provided we are not inside an uncached loop.
func (c *pageCompiler) rubyIslandPartial(out *strings.Builder, w, partial string, locals map[string]string) bool {
	if c.controller == nil || c.loopDepth > 0 && c.cacheDepth == 0 {
		return false
	}
	var pairs []string
	for k, rawExpr := range locals {
		goArg, ok := c.islandArg(rawExpr)
		if !ok {
			return false
		}
		pairs = append(pairs, fmt.Sprintf("%q: %s", k, goArg))
	}
	localsLiteral := "nil"
	if len(pairs) > 0 {
		localsLiteral = "map[string]any{" + strings.Join(pairs, ", ") + "}"
	}
	fmt.Fprintf(out, "if islandHTML, err := bridge.RenderPartialHTML(ctx, %q, %q, %s); err != nil {\n",
		c.controller.Name, partial, localsLiteral)
	out.WriteString("return ibishttp.ErrFallback\n")
	out.WriteString("} else {\n")
	fmt.Fprintf(out, "%s.WriteString(islandHTML)\n", w)
	out.WriteString("}\n")
	tag := "partial:" + partial
	if !containsString(c.islands, tag) {
		c.islands = append(c.islands, tag)
	}
	return true
}

func decodeOuterIrepOps(vm *pure.MrbState, method snapshot.Method) (*decodedMethod, []pure.Insn) {
	if vm == nil || method.Closure || method.RITE == "" {
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(method.RITE)
	if err != nil {
		return nil, nil
	}
	binary, err := pure.ReadIrep(vm, data)
	if err != nil || binary.Irep == nil {
		return nil, nil
	}
	d := &decodedMethod{vm: vm, irep: binary.Irep}
	var ops []pure.Insn
	for pc := 0; pc < len(d.irep.Iseq); {
		op := pure.Decode(d.irep.Iseq, pc)
		if op.Invalid {
			return nil, nil
		}
		ops = append(ops, op)
		pc = op.Next
	}
	return d, ops
}

// isUnsetCurrentGuard reports whether method begins with an early return
// (`return unless Current.attr ...`) whose Current attribute is guaranteed
// unset on the current route.
func isUnsetCurrentGuard(vm *pure.MrbState, method snapshot.Method, setCurrentAttrs map[string]bool) bool {
	d, ops := decodeOuterIrepOps(vm, method)
	if d == nil || len(ops) < 5 {
		return false
	}
	if ops[0].Op != pure.OpENTER || ops[1].Op != pure.OpGETCONST ||
		!d.call(ops[2], ops[1].A, d.symbol(ops[2].B), 0) ||
		ops[3].Op != pure.OpJMPNOT || ops[3].A != ops[1].A {
		return false
	}
	target := branchTarget(ops[3])
	targetIsNilReturn := false
	for hops := 0; hops < 3 && !targetIsNilReturn; hops++ {
		for i := 4; i < len(ops); i++ {
			if ops[i].Addr != target {
				continue
			}
			switch ops[i].Op {
			case pure.OpRETNIL:
				targetIsNilReturn = true
			case pure.OpLOADNIL:
				if i+1 < len(ops) && ops[i+1].Op == pure.OpRETURN && ops[i+1].A == ops[i].A {
					targetIsNilReturn = true
				}
			case pure.OpJMP:
				target = ops[i].Next + int(int16(ops[i].A))
			case pure.OpJMPNOT:
				target = branchTarget(ops[i])
			case pure.OpJMPIF:
				// If Current.project was nil, Current.project && ... is still nil;
				// JMPIF is not taken, so execution falls through to the next op.
				target = ops[i].Next
			}
			break
		}
	}
	if !targetIsNilReturn {
		return false
	}
	constName := d.symbol(ops[1].B)
	attr := d.symbol(ops[2].B)
	if constName == "" || attr == "" {
		return false
	}
	return !setCurrentAttrs[constName+"."+attr]
}

// resolveCurrentHelperAlias checks whether a 0-arg controller helper (such as
// `def current_project; @project || Current.project; end`) is a read-only
// alias for a `Current.<attr>` attribute and returns `"Current.<attr>"`.
func resolveCurrentHelperAlias(vm *pure.MrbState, controller *snapshot.Controller, name string) string {
	if vm == nil || controller == nil || name == "" {
		return ""
	}
	for _, m := range controller.Methods {
		if m.Name != name || !m.TopLevelConstants {
			continue
		}
		d, rawOps := decodeOuterIrepOps(vm, m)
		if d == nil || len(rawOps) < 4 {
			return ""
		}
		var ops []pure.Insn
		for _, op := range rawOps {
			if op.Op != pure.OpDEBUG {
				ops = append(ops, op)
			}
		}
		for _, op := range ops {
			switch op.Op {
			case pure.OpSETIV, pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
				return ""
			}
		}
		for i := range d.irep.Syms {
			switch d.symbol(uint16(i)) {
			case "params", "session", "cookies", "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
				return ""
			}
		}
		for i := 0; i+1 < len(ops); i++ {
			if ops[i].Op == pure.OpGETCONST && d.symbol(ops[i].B) == "Current" &&
				d.call(ops[i+1], ops[i].A, d.symbol(ops[i+1].B), 0) {
				attr := d.symbol(ops[i+1].B)
				if attr != "" {
					return "Current." + attr
				}
			}
		}
		return ""
	}
	return ""
}

// isCurrentContextGuardCallback reports whether method is a read-only
// before_action guard starting with `return unless Current.<attr> ...` or
// `return if current_project&.flag?` where that Current attribute IS populated
// on this route (e.g. enforce_subscription_expiration_access, require_accounting_active!).
func isCurrentContextGuardCallback(vm *pure.MrbState, controller *snapshot.Controller, method snapshot.Method, setCurrentAttrs map[string]bool) bool {
	d, rawOps := decodeOuterIrepOps(vm, method)
	if d == nil || len(rawOps) < 5 {
		return false
	}
	var ops []pure.Insn
	for _, op := range rawOps {
		if op.Op != pure.OpDEBUG {
			ops = append(ops, op)
		}
	}
	if len(ops) < 5 || ops[0].Op != pure.OpENTER {
		return false
	}
	matched := false
	if ops[1].Op == pure.OpGETCONST &&
		d.call(ops[2], ops[1].A, d.symbol(ops[2].B), 0) &&
		ops[3].Op == pure.OpJMPNOT && ops[3].A == ops[1].A {
		constName := d.symbol(ops[1].B)
		attr := d.symbol(ops[2].B)
		matched = constName != "" && attr != "" && setCurrentAttrs[constName+"."+attr]
	} else if d.selfCall(ops[1], ops[1].A) {
		if key := resolveCurrentHelperAlias(vm, controller, d.symbol(ops[1].B)); key != "" && setCurrentAttrs[key] {
			reg := ops[1].A
			for i := 2; i < len(ops) && i < 7; i++ {
				if (ops[i].Op == pure.OpJMPIF || ops[i].Op == pure.OpJMPNOT) && ops[i].A == reg {
					matched = true
					break
				}
			}
		}
	}
	if !matched {
		return false
	}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETIV, pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST:
			return false
		}
	}
	for i := range d.irep.Syms {
		switch d.symbol(uint16(i)) {
		case "params", "session", "cookies", "headers", "path_parameters", "query_parameters",
			"save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
			return false
		}
	}
	return true
}

func contextGuardIDArgs(snap *snapshot.Snapshot, auth *authPlan) (string, string, string) {
	uExpr, pExpr, oExpr := "int64(0)", "int64(0)", "int64(0)"
	if auth == nil {
		return uExpr, pExpr, oExpr
	}
	for _, cand := range []string{"Current.user", "current_user", auth.context.Name + "." + auth.context.Attribute} {
		if expr, col := auth.field(snap, cand+".id", "int64"); col != nil && expr != "" {
			uExpr = expr
			break
		}
	}
	if expr, col := auth.field(snap, "Current.project.id", "int64"); col != nil && expr != "" {
		pExpr = expr
	}
	if expr, col := auth.field(snap, "Current.organization.id", "int64"); col != nil && expr != "" {
		oExpr = expr
	}
	return uExpr, pExpr, oExpr
}

// procConditionFalseOnUnsetCurrent reports whether proc unconditionally checks
// `Const.attr.present?` for a Current attribute not populated on this route.
func procConditionFalseOnUnsetCurrent(vm *pure.MrbState, proc snapshot.Method, setCurrentAttrs map[string]bool) bool {
	s := AnalyzeMethod(vm, proc)
	ret, ok := s.SingleReturn()
	if !ok || ret == nil || ret.Kind != SymCall || ret.Method != "present?" ||
		ret.Recv == nil || ret.Recv.Kind != SymCall || ret.Recv.Recv == nil || ret.Recv.Recv.Kind != SymConst {
		return false
	}
	key := ret.Recv.Recv.Str + "." + ret.Recv.Method
	return !setCurrentAttrs[key]
}

// isHostOnlyGuardCallback reports whether method is a read-only before_action
// that inspects request.host without accessing params, session, cookies,
// Current, or writing instance/global state.
func isHostOnlyGuardCallback(vm *pure.MrbState, method snapshot.Method) bool {
	d, ops := decodeOuterIrepOps(vm, method)
	if d == nil || len(ops) == 0 {
		return false
	}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETIV, pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST:
			return false
		}
	}
	hasRequest := false
	hasHost := false
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		switch sym {
		case "request":
			hasRequest = true
		case "host":
			hasHost = true
		case "params", "session", "cookies", "headers", "path_parameters", "query_parameters",
			"current_user", "authenticated?", "Current",
			"save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
			return false
		}
	}
	return hasRequest && hasHost
}

type hostContextIsland struct {
	filter string
	ivars  []string
	fields []string
}

// extractHostContextCallback reports whether method is a read-only before_action
// that assigns one or more @ivars (e.g. set_branding_context) without reading
// params/session/cookies/headers or mutating global/persisted state.
func extractHostContextCallback(vm *pure.MrbState, method snapshot.Method) ([]string, bool) {
	d, ops := decodeOuterIrepOps(vm, method)
	if d == nil || len(ops) == 0 {
		return nil, false
	}
	seen := map[string]bool{}
	var ivars []string
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST:
			return nil, false
		case pure.OpSETIV:
			name := d.symbol(op.B)
			if name != "" && !seen[name] {
				seen[name] = true
				ivars = append(ivars, name)
			}
		}
	}
	if len(ivars) == 0 {
		return nil, false
	}
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		switch sym {
		case "params", "session", "cookies", "headers", "path_parameters", "query_parameters",
			"redirect_to", "render", "head",
			"current_user", "authenticated?",
			"save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
			return nil, false
		}
	}
	sort.Strings(ivars)
	return ivars, true
}

// extractStaticResponseHeaders recognizes a before_action that only sets
// constant string response.headers["Key"] = "Value" entries (e.g. set_no_cache_headers).
func extractStaticResponseHeaders(vm *pure.MrbState, method snapshot.Method) (map[string]string, bool) {
	d, rawOps := decodeOuterIrepOps(vm, method)
	if d == nil || len(rawOps) < 7 {
		return nil, false
	}
	ops := make([]pure.Insn, 0, len(rawOps))
	for _, op := range rawOps {
		if op.Op != pure.OpDEBUG {
			ops = append(ops, op)
		}
	}
	poolStr := func(op pure.Insn, reg uint32) (string, bool) {
		if op.Op != pure.OpSTRING || op.A != reg || int(op.B) >= len(d.irep.Pool) {
			return "", false
		}
		p := d.irep.Pool[op.B]
		if p.Type != pure.PoolStr && p.Type != pure.PoolSStr {
			return "", false
		}
		return string(p.Str), true
	}
	headers := map[string]string{}
	i := 0
	if len(ops) > 0 && ops[0].Op == pure.OpENTER {
		i = 1
	}
	for i < len(ops) {
		if ops[i].Op == pure.OpRETURN {
			if len(headers) == 0 || i != len(ops)-1 {
				return nil, false
			}
			return headers, true
		}
		if i+4 >= len(ops) {
			return nil, false
		}
		reg := ops[i].A
		if !d.selfCall(ops[i], reg) || d.symbol(ops[i].B) != "response" ||
			!d.call(ops[i+1], reg, "headers", 0) {
			return nil, false
		}
		key, okKey := poolStr(ops[i+2], reg+1)
		val, okVal := poolStr(ops[i+3], reg+2)
		if !okKey || !okVal || key == "" {
			return nil, false
		}
		setIdx := i + 4
		if setIdx < len(ops) && ops[setIdx].Op == pure.OpMOVE && uint32(ops[setIdx].B) == reg+2 {
			setIdx++
		}
		if setIdx >= len(ops) ||
			!((ops[setIdx].Op == pure.OpSETIDX && ops[setIdx].A == reg) || d.call(ops[setIdx], reg, "[]=", 2)) {
			return nil, false
		}
		headers[key] = val
		i = setIdx + 1
	}
	return nil, false
}

type abilityCheck struct {
	action        string
	targetExpr    string
	resourceClass string
	resourceID    string
	userID        string
}

// extractLeadingAuthorize recognizes a leading `authorize! :action, @ivar` or
// `authorize! :action, Current.attr` call at the start of a controller action.
// If the action ends immediately after authorize!, remaining is nil.
func extractLeadingAuthorize(vm *pure.MrbState, method snapshot.Method) (actionName, targetExpr string, remaining []pure.Insn, ok bool) {
	d, rawOps := decodeOuterIrepOps(vm, method)
	if d == nil || len(rawOps) < 5 {
		return "", "", nil, false
	}
	ops := make([]pure.Insn, 0, len(rawOps))
	for _, op := range rawOps {
		if op.Op != pure.OpDEBUG {
			ops = append(ops, op)
		}
	}
	if len(ops) < 5 || ops[0].Op != pure.OpENTER {
		return "", "", nil, false
	}
	if ops[1].Op != pure.OpLOADSYM {
		return "", "", nil, false
	}
	symReg := ops[1].A
	if symReg == 0 {
		return "", "", nil, false
	}
	reg := symReg - 1
	actionName = d.symbol(ops[1].B)
	if !queryParameterName(actionName) {
		return "", "", nil, false
	}
	pos := 2
	if ops[pos].Op == pure.OpGETIV && ops[pos].A == reg+2 {
		targetExpr = d.symbol(ops[pos].B)
		pos++
	} else if pos+1 < len(ops) && ops[pos].Op == pure.OpGETCONST && ops[pos].A == reg+2 &&
		d.call(ops[pos+1], reg+2, d.symbol(ops[pos+1].B), 0) {
		targetExpr = d.symbol(ops[pos].B) + "." + d.symbol(ops[pos+1].B)
		pos += 2
	} else {
		return "", "", nil, false
	}
	if !strings.HasPrefix(targetExpr, "@") && !strings.Contains(targetExpr, ".") {
		return "", "", nil, false
	}
	if pos >= len(ops) || ops[pos].A != reg || d.symbol(ops[pos].B) != "authorize!" || ops[pos].C != 2 ||
		(ops[pos].Op != pure.OpSSEND && ops[pos].Op != pure.OpSEND) {
		return "", "", nil, false
	}
	after := ops[pos+1:]
	if len(after) == 0 {
		return "", "", nil, false
	}
	if len(after) == 1 && after[0].Op == pure.OpRETURN {
		return actionName, targetExpr, nil, true
	}
	rem := make([]pure.Insn, 0, len(after)+1)
	rem = append(rem, ops[0])
	rem = append(rem, after...)
	return actionName, targetExpr, rem, true
}
