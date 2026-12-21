// Recognizers for common Rails controller callback idioms: read-only
// `set_<resource>` finders, `@x = Current.x` aliases and setters that are
// no-ops when an optional path parameter is absent. Route lowering uses
// them to prove a before_action has no effect native code must reproduce.

package codegen

import (
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type resourceSetterSpec struct {
	paramName    string
	isSlug       bool
	tableName    string
	fkColumn     string
	ownerExpr    string
	hasUpdatedAt bool
}

// extractReadOnlyResourceSetter recognizes a read-only `set_<resource>`
// before_action (e.g. `set_ticket`, `set_book`, `set_notification`) that loads
// an @ivar from a proved context collection (`Current.project.<assoc>` or
// `Current.user.<assoc>`) using a path parameter (`params[:id]`).
func extractReadOnlyResourceSetter(vm *pure.MrbState, snap *snapshot.Snapshot, controller *snapshot.Controller, auth *authPlan, method snapshot.Method, requiredParts []string) (*resourceSetterSpec, bool) {
	if auth == nil || !method.TopLevelConstants || !strings.HasPrefix(method.Name, "set_") {
		return nil, false
	}
	d, rawOps := decodeOuterIrepOps(vm, method)
	if d == nil || len(rawOps) < 5 {
		return nil, false
	}
	for _, op := range rawOps {
		switch op.Op {
		case pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return nil, false
		}
	}
	syms := map[string]bool{}
	hasFinder := false
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		syms[sym] = true
		switch sym {
		case "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete",
			"redirect_to", "render", "head", "session", "cookies":
			return nil, false
		case "find", "find_by", "find_by!":
			hasFinder = true
		}
	}
	if !hasFinder {
		return nil, false
	}
	paramName := ""
	for _, p := range requiredParts {
		if p != "shortcode" && p != "nickname" && p != "project_nickname" && p != "locale" && syms[p] {
			paramName = p
			break
		}
	}
	if paramName == "" {
		return nil, false
	}

	isSlug := syms["friendly"] || syms["slug"] || syms["shortcode"]
	bindings := auth.bindings(snap)
	tryOwner := func(ctxKey string) (*resourceSetterSpec, bool) {
		b, ok := bindings[ctxKey]
		if !ok || b.model == nil {
			return nil, false
		}
		ownerExpr, col := auth.field(snap, ctxKey+".id", "int64")
		if col == nil || ownerExpr == "" {
			return nil, false
		}
		for _, assoc := range b.model.Associations {
			if assoc.Macro != "has_many" || assoc.Polymorphic || !syms[assoc.Name] {
				continue
			}
			target := modelByName(snap, assoc.ClassName)
			if target == nil || target.Adapter != "postgresql" {
				continue
			}
			fk := columnByName(target, assoc.ForeignKey)
			if fk == nil || snapshot.GoType(fk.Type, fk.Nullable) != "int64" {
				continue
			}
			return &resourceSetterSpec{
				paramName:    paramName,
				isSlug:       isSlug,
				tableName:    target.TableName,
				fkColumn:     assoc.ForeignKey,
				ownerExpr:    ownerExpr,
				hasUpdatedAt: columnByName(target, "updated_at") != nil,
			}, true
		}
		return nil, false
	}

	if syms["current_project"] || syms["project"] {
		if spec, ok := tryOwner("Current.project"); ok {
			return spec, true
		}
	}
	for _, cand := range []string{"Current.user", "current_user"} {
		if spec, ok := tryOwner(cand); ok {
			return spec, true
		}
	}
	return nil, false
}

// isCurrentContextIvarAlias reports whether method is a read-only before_action
// that only assigns an @ivar from an already-populated Current.<attr> or its
// controller helper alias (e.g. `@project = current_project`, optionally
// followed by `head :not_found unless @project`).
func isCurrentContextIvarAlias(vm *pure.MrbState, controller *snapshot.Controller, method snapshot.Method, setCurrentAttrs map[string]bool) bool {
	if vm == nil || !method.TopLevelConstants || method.Closure || method.RITE == "" {
		return false
	}
	d, rawOps := decodeOuterIrepOps(vm, method)
	if d == nil || len(rawOps) < 4 {
		return false
	}
	var ops []pure.Insn
	hasSetIV := false
	hasJump := false
	for _, op := range rawOps {
		if op.Op == pure.OpDEBUG {
			continue
		}
		ops = append(ops, op)
		switch op.Op {
		case pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return false
		case pure.OpSETIV:
			hasSetIV = true
		case pure.OpJMPNOT, pure.OpJMPIF:
			hasJump = true
		}
	}
	if !hasSetIV {
		return false
	}
	hasHead := false
	for i := range d.irep.Syms {
		switch d.symbol(uint16(i)) {
		case "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete",
			"params", "session", "cookies", "headers", "path_parameters", "query_parameters",
			"redirect_to", "render":
			return false
		case "head":
			hasHead = true
		}
	}
	if hasHead && !hasJump {
		return false
	}
	for i, op := range ops {
		if i+1 < len(ops) && op.Op == pure.OpGETCONST && d.symbol(op.B) == "Current" &&
			d.call(ops[i+1], op.A, d.symbol(ops[i+1].B), 0) {
			attr := d.symbol(ops[i+1].B)
			if attr != "" && setCurrentAttrs["Current."+attr] {
				return true
			}
		}
		if d.selfCall(op, op.A) {
			if key := resolveCurrentHelperAlias(vm, controller, d.symbol(op.B)); key != "" && setCurrentAttrs[key] {
				return true
			}
		}
	}
	return false
}

// isOptionalPathParamNoopSetter reports whether a read-only `set_*` callback
// looks up a record solely from `request.path_parameters[:<param>]` where none
// of its path_parameters keys are present in requiredParts, and it does not
// raise/redirect/render/head when nil (e.g. ProjectsController#set_organization on /u).
func isOptionalPathParamNoopSetter(vm *pure.MrbState, method snapshot.Method, requiredParts []string) bool {
	if vm == nil || !method.TopLevelConstants || method.Closure || method.RITE == "" || !strings.HasPrefix(method.Name, "set_") {
		return false
	}
	d, rawOps := decodeOuterIrepOps(vm, method)
	if d == nil || len(rawOps) < 5 {
		return false
	}
	hasSetIV := false
	for _, op := range rawOps {
		switch op.Op {
		case pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return false
		case pure.OpSETIV:
			hasSetIV = true
		}
	}
	if !hasSetIV {
		return false
	}
	hasPathParams := false
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		switch sym {
		case "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete",
			"params", "session", "cookies", "headers", "query_parameters",
			"redirect_to", "render", "head", "raise", "RecordNotFound":
			return false
		case "path_parameters":
			hasPathParams = true
		}
		if containsString(requiredParts, sym) {
			return false
		}
	}
	return hasPathParams
}
