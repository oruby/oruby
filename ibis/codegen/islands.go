package codegen

import (
	"encoding/base64"
	"fmt"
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
