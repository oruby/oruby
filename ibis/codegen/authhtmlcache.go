package codegen

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type versionTableSpec struct {
	tableName    string
	fkColumn     string
	ownerExpr    string
	hasUpdatedAt bool
}

type authCachedHTMLPlan struct {
	userIDExpr    string
	versionTables []versionTableSpec
	contextUpd    []contextUpdateSpec
	fusedSQL      string
	fusedArgs     []string
	fusedFields   sqlProjection
	ttlSeconds    int
	isJSON        bool
}

type contextUpdateSpec struct {
	tableName string
	pkColumn  string
	idExpr    string
}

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

// actionRendersJSON reports whether action's outer bytecode renders JSON
// (`render json: ...`) without HTML/Turbo/respond_to branching.
func actionRendersJSON(vm *pure.MrbState, action snapshot.Method) bool {
	d, ops := decodeOuterIrepOps(vm, action)
	if d == nil || len(ops) == 0 {
		return false
	}
	hasRender, hasJSON := false, false
	for i := range d.irep.Syms {
		switch d.symbol(uint16(i)) {
		case "render":
			hasRender = true
		case "json":
			hasJSON = true
		case "respond_to", "respond_for", "respond_for_partial":
			return false
		}
	}
	return hasRender && hasJSON
}

// tryLowerAuthCachedHTML builds a 1-RTT Postgres version-validated HTML cache
// plan for authenticated GET routes whose controller action has no side effects.
func tryLowerAuthCachedHTML(vm *pure.MrbState, snap *snapshot.Snapshot, controller *snapshot.Controller, action snapshot.Method, auth *authPlan, abilityChecks []abilityCheck, resourceSetters []resourceSetterSpec, plan *queryPlan) *authCachedHTMLPlan {
	if auth == nil || auth.query == nil || auth.query.Model == nil || auth.query.Model.Adapter != "postgresql" {
		return nil
	}
	if action.Name == "" || action.Closure || action.RITE == "" {
		return nil
	}
	d, ops := decodeOuterIrepOps(vm, action)
	if d == nil || len(ops) == 0 {
		return nil
	}
	syms := map[string]bool{}
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		syms[sym] = true
		switch sym {
		case "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete",
			"redirect_to", "head", "mark_as_read!", "update_all", "delete_all",
			// Per-request tokens and randomness: a cached copy would replay
			// a one-time value (e.g. a device pairing token).
			"generate_token_for", "signed_id", "to_sgid", "to_signed_global_id", "encrypt_and_sign",
			"generate", "SecureRandom", "urlsafe_base64", "hex", "uuid", "rand", "random_number":
			return nil
		}
	}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST:
			return nil
		}
	}

	userIDExpr := ""
	var userModel *snapshot.Model
	bindings := auth.bindings(snap)
	for _, cand := range []string{"Current.user", "current_user", auth.context.Name + "." + auth.context.Attribute} {
		if b, ok := bindings[cand]; ok && b.model != nil {
			if expr, col := auth.field(snap, cand+".id", "int64"); col != nil && expr != "" {
				userIDExpr = expr
				userModel = b.model
				break
			}
		}
	}
	if userIDExpr == "" {
		return nil
	}

	var versionTables []versionTableSpec
	seenTables := map[string]bool{}
	addVersionTable := func(table, fk, ownerExpr string, hasUpd bool) {
		if table == "" || fk == "" || ownerExpr == "" || seenTables[table] {
			return
		}
		seenTables[table] = true
		versionTables = append(versionTables, versionTableSpec{
			tableName:    table,
			fkColumn:     fk,
			ownerExpr:    ownerExpr,
			hasUpdatedAt: hasUpd,
		})
	}

	if plan != nil && plan.Model != nil && plan.Source != nil {
		if ownerExpr := auth.input(snap, plan.Source.ID); ownerExpr != "" {
			if assoc := associationByName(plan.Source.Owner, plan.Source.Association); assoc != nil {
				addVersionTable(plan.Model.TableName, assoc.ForeignKey, ownerExpr, columnByName(plan.Model, "updated_at") != nil)
			}
		}
	}
	for _, rs := range resourceSetters {
		addVersionTable(rs.tableName, rs.fkColumn, rs.ownerExpr, rs.hasUpdatedAt)
	}
	if userModel != nil {
		for _, assoc := range userModel.Associations {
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
			addVersionTable(target.TableName, assoc.ForeignKey, userIDExpr, columnByName(target, "updated_at") != nil)
		}
	}
	for _, lookup := range auth.lookups {
		m := lookup.query.Model
		if m != nil && m.Name == "Organization" && (syms["projects"] || syms["load_org_details"]) {
			if proj := modelByName(snap, "Project"); proj != nil && proj.Adapter == "postgresql" {
				if fk := columnByName(proj, "organization_id"); fk != nil {
					addVersionTable(proj.TableName, "organization_id", lookup.variable+".ID", columnByName(proj, "updated_at") != nil)
				}
			}
		}
		if m != nil && m.Name == "Project" {
			for _, assoc := range m.Associations {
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
				addVersionTable(target.TableName, assoc.ForeignKey, lookup.variable+".ID", columnByName(target, "updated_at") != nil)
			}
		}
	}

	var contextUpd []contextUpdateSpec
	if userModel != nil && columnByName(userModel, "updated_at") != nil {
		contextUpd = append(contextUpd, contextUpdateSpec{
			tableName: userModel.TableName,
			pkColumn:  userModel.PrimaryKey,
			idExpr:    userIDExpr,
		})
	}
	for _, lookup := range auth.lookups {
		m := lookup.query.Model
		if m != nil && columnByName(m, "updated_at") != nil {
			contextUpd = append(contextUpd, contextUpdateSpec{
				tableName: m.TableName,
				pkColumn:  m.PrimaryKey,
				idExpr:    lookup.variable + "." + goIdent(m.PrimaryKey),
			})
		}
	}
	if orgB, ok := bindings["Current.organization"]; ok && orgB.association != nil && orgB.model != nil && columnByName(orgB.model, "updated_at") != nil {
		if expr, col := auth.field(snap, "Current.organization.id", "int64"); col != nil && expr != "" {
			contextUpd = append(contextUpd, contextUpdateSpec{
				tableName: orgB.model.TableName,
				pkColumn:  orgB.model.PrimaryKey,
				idExpr:    expr,
			})
		}
	}

	return &authCachedHTMLPlan{
		userIDExpr:    userIDExpr,
		versionTables: versionTables,
		contextUpd:    contextUpd,
		ttlSeconds:    60,
	}
}

func fuseAuthCachedHTMLQuery(snap *snapshot.Snapshot, page *compiledPage) bool {
	ac := page.authCachedHTML
	if ac == nil || page.auth == nil || page.auth.query.Model.Adapter != "postgresql" {
		return false
	}
	for _, model := range snap.Models {
		if model.TableName == "ibis_identity" || model.TableName == "ibis_context_rows" {
			return false
		}
	}
	f := &fusedQuery{}
	identitySource, contextAlias, ok := f.composeFusedContext(snap, page)
	if !ok {
		return false
	}
	refs := projectionReferences(f.identity, contextAlias)

	projections := []string{contextAlias + ".*"}
	var joins strings.Builder
	for i, vt := range ac.versionTables {
		ownerRef, ok := refs[vt.ownerExpr]
		if !ok {
			return false
		}
		updExpr := "0::bigint"
		if vt.hasUpdatedAt {
			updExpr = "COALESCE(EXTRACT(EPOCH FROM MAX(" + quoteSQL("updated_at") + "))::bigint, 0)::bigint"
		}
		alias := "ibis_ver" + strconv.Itoa(i)
		fmt.Fprintf(&joins, " LEFT JOIN LATERAL (SELECT COUNT(*)::bigint, COALESCE(MAX(%s), 0)::bigint, %s FROM %s WHERE %s = %s) AS %s(c0, c1, c2) ON true",
			quoteSQL("id"), updExpr, quoteSQL(vt.tableName), quoteSQL(vt.fkColumn), ownerRef, alias)
		projections = append(projections, alias+".c0", alias+".c1", alias+".c2")
	}
	for i, cu := range ac.contextUpd {
		idRef, ok := refs[cu.idExpr]
		if !ok {
			return false
		}
		alias := "ibis_ctxupd" + strconv.Itoa(i)
		fmt.Fprintf(&joins, " LEFT JOIN LATERAL (SELECT COALESCE(EXTRACT(EPOCH FROM %s)::bigint, 0)::bigint FROM %s WHERE %s = %s) AS %s(c0) ON true",
			quoteSQL("updated_at"), quoteSQL(cu.tableName), quoteSQL(cu.pkColumn), idRef, alias)
		projections = append(projections, alias+".c0")
	}
	ac.fusedSQL = identitySource + "SELECT " + strings.Join(projections, ", ") + " FROM " + contextAlias + joins.String()
	ac.fusedArgs = f.args
	ac.fusedFields = f.identity
	return true
}

func emitAuthCachedHTMLLoader(b *bytes.Buffer, page *compiledPage) {
	ac := page.authCachedHTML
	fmt.Fprintf(b, "const %sAuthCacheSQL = %q\n", page.name, ac.fusedSQL)
	fmt.Fprintf(b, "func %sAuthCacheLoad(ctx context.Context, db *ibisdb.Pool, identityID int64", page.name)
	for i, lookup := range page.auth.lookups {
		if lookup.query.Param != "" {
			fmt.Fprintf(b, ", contextID%d int64", i)
		}
		for j, in := range lookup.query.inputs() {
			if !in.Current {
				fmt.Fprintf(b, ", %s %s", contextInputName(i, j), in.Type)
			}
		}
	}
	b.WriteString(") (")
	for _, record := range page.auth.records() {
		fmt.Fprintf(b, "%s %s, ", record.variable, modelType(record.query.Model.Name))
	}
	b.WriteString("verKey string, err error) {\n")
	for _, init := range ac.fusedFields.init {
		fmt.Fprintln(b, init)
	}
	scan := append([]string(nil), ac.fusedFields.scan()...)
	var keyParts []string
	for i := range ac.versionTables {
		fmt.Fprintf(b, "var verCount%d, verMax%d, verUpd%d int64\n", i, i, i)
		scan = append(scan, fmt.Sprintf("&verCount%d", i), fmt.Sprintf("&verMax%d", i), fmt.Sprintf("&verUpd%d", i))
		keyParts = append(keyParts, fmt.Sprintf("strconv.FormatInt(verCount%d, 10)", i), fmt.Sprintf("strconv.FormatInt(verMax%d, 10)", i), fmt.Sprintf("strconv.FormatInt(verUpd%d, 10)", i))
	}
	for i := range ac.contextUpd {
		fmt.Fprintf(b, "var ctxUpd%d int64\n", i)
		scan = append(scan, fmt.Sprintf("&ctxUpd%d", i))
		keyParts = append(keyParts, fmt.Sprintf("strconv.FormatInt(ctxUpd%d, 10)", i))
	}
	vars := fusedRecordVars(page)
	fmt.Fprintf(b, "err = db.QueryRow(ctx, %sAuthCacheSQL, %s).Scan(%s)\nif err != nil { return %s, \"\", err }\n",
		page.name, strings.Join(ac.fusedArgs, ", "), strings.Join(scan, ", "), vars)
	if len(keyParts) == 0 {
		b.WriteString("verKey = \"static\"\n")
	} else {
		fmt.Fprintf(b, "verKey = %s\n", strings.Join(keyParts, ` + ":" + `))
	}
	fmt.Fprintf(b, "return %s, verKey, nil\n}\n", vars)
}
