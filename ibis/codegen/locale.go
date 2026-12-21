package codegen

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type localePlan struct {
	staticDefault bool
	param         string
	fromPath      bool
	account       string
	allowed       []string
	locales       []string
	supported     []bool
	keys          []string
	values        [][]string
	pageName      string
}

// lowerLocaleCallback recognizes the standard Rails locale setter with a
// requested locale, an optional application allowlist, and a previously
// populated request-context language preference (including composite callbacks
// whose trailing statements only inspect route params not present on this route).
func lowerLocaleCallback(vm *pure.MrbState, snap *snapshot.Snapshot, auth *authPlan, method snapshot.Method, requiredParts []string) *localePlan {
	plan, _ := lowerLocaleCallbackWithTenant(vm, snap, auth, method, requiredParts)
	return plan
}

// lowerLocaleCallbackWithTenant recognizes the standard Rails locale setter
// and, when auth != nil and the route carries tenant path parameters
// (:shortcode / :project_nickname), lowers the trailing read-only tenant
// context lookup into auth.lookups / auth.aliases.
func lowerLocaleCallbackWithTenant(vm *pure.MrbState, snap *snapshot.Snapshot, auth *authPlan, method snapshot.Method, requiredParts []string) (*localePlan, []string) {
	if !method.TopLevelConstants || !snap.App.NativeLocale || !snap.App.NativeQueryParams || !snap.App.NativeStringHelpers {
		return nil, nil
	}
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 7 {
		return nil, nil
	}
	o := d.ops
	setIdx := -1
	for i := 4; i < len(o); i++ {
		if o[i].Op == pure.OpSEND && d.symbol(o[i].B) == "locale=" && o[i].C == 1 {
			setIdx = i
			break
		}
	}
	if setIdx < 4 {
		return nil, nil
	}
	set := o[setIdx]
	root := set.A
	arg := root + 1
	var end int
	var targetAddr int
	var pendingTenant bool
	if setIdx == len(o)-2 {
		end = setIdx - 1
		move, ret := o[end], o[setIdx+1]
		if move.Op != pure.OpMOVE || uint32(move.B) != arg || ret.Op != pure.OpRETURN || ret.A != move.A {
			return nil, nil
		}
		targetAddr = move.Addr
	} else {
		if o[setIdx-1].Op == pure.OpMOVE && uint32(o[setIdx-1].B) == arg {
			end = setIdx - 1
			targetAddr = o[end].Addr
		} else {
			end = setIdx
			targetAddr = set.Addr
		}
		if !safeTrailingLocaleContextOps(d, o[setIdx+1:], requiredParts) {
			if auth == nil || !containsString(requiredParts, "shortcode") || !canLowerTrailingTenantContext(d, snap, auth, o[setIdx+1:], requiredParts) {
				return nil, nil
			}
			pendingTenant = true
		}
	}

	if end == 4 && o[1].Op == pure.OpGETCONST && o[1].A == root && d.symbol(o[1].B) == "I18n" &&
		o[2].Op == pure.OpGETCONST && o[2].A == arg && d.symbol(o[2].B) == "I18n" &&
		d.call(o[3], arg, "default_locale", 0) {
		var tenantAttrs []string
		if pendingTenant {
			tenantAttrs = applyTrailingTenantContext(d, snap, auth, requiredParts)
		}
		return &localePlan{staticDefault: true}, tenantAttrs
	}
	if end < 8 {
		return nil, nil
	}
	plan := &localePlan{}
	if o[1].Op == pure.OpGETCONST && o[1].A == root && d.symbol(o[1].B) == "I18n" {
		// I18n.locale = params[:locale].presence || Current.user.lang.presence || I18n.default_locale
		key, n := d.localeParameter(o[2:end], arg)
		jump := 2 + n
		if n == 0 || jump >= end || o[jump].Op != pure.OpJMPIF || o[jump].A != arg {
			return nil, nil
		}
		account, guard, ok := d.localeFallback(snap, auth, o[jump+1:end], arg, targetAddr)
		if !ok || (branchTarget(o[jump]) != targetAddr && branchTarget(o[jump]) != guard) {
			return nil, nil
		}
		plan.param, plan.account = key, account
	} else {
		// requested = params[:locale].to_s.presence
		// I18n.locale = if requested && %w[en fr].include?(requested) ... end
		temp := o[1].A
		key, n := d.localeParameter(o[1:end], temp)
		pos := 1 + n
		if n == 0 || pos+4 >= end {
			return nil, nil
		}
		save, receiver, load, branch := o[pos], o[pos+1], o[pos+2], o[pos+3]
		if save.Op != pure.OpMOVE || uint32(save.B) != temp || save.A >= temp ||
			receiver.Op != pure.OpGETCONST || receiver.A != root || d.symbol(receiver.B) != "I18n" ||
			load.Op != pure.OpMOVE || load.A != arg || uint32(load.B) != save.A ||
			branch.Op != pure.OpJMPNOT || branch.A != arg {
			return nil, nil
		}
		pos += 4
		for pos < end && o[pos].Op == pure.OpSTRING && o[pos].A == arg+uint32(len(plan.allowed)) {
			if int(o[pos].B) >= len(d.irep.Pool) {
				return nil, nil
			}
			pool := d.irep.Pool[o[pos].B]
			if pool.Type != pure.PoolStr && pool.Type != pure.PoolSStr {
				return nil, nil
			}
			value := string(pool.Str)
			if !slugSegment.MatchString(value) {
				return nil, nil
			}
			plan.allowed = append(plan.allowed, value)
			pos++
		}
		if len(plan.allowed) == 0 || pos+5 >= end ||
			o[pos].Op != pure.OpARRAY || o[pos].A != arg || int(o[pos].B) != len(plan.allowed) ||
			o[pos+1].Op != pure.OpMOVE || o[pos+1].A != arg+1 || uint32(o[pos+1].B) != save.A ||
			!d.call(o[pos+2], arg, "include?", 1) ||
			o[pos+3].Op != pure.OpJMPNOT || o[pos+3].A != arg || branchTarget(branch) != o[pos+3].Addr ||
			o[pos+4].Op != pure.OpMOVE || o[pos+4].A != arg || uint32(o[pos+4].B) != save.A ||
			o[pos+5].Op != pure.OpJMP || o[pos+5].Next+int(int16(o[pos+5].A)) != targetAddr ||
			pos+6 >= end || branchTarget(o[pos+3]) != o[pos+6].Addr {
			return nil, nil
		}
		account, _, ok := d.localeFallback(snap, auth, o[pos+6:end], arg, targetAddr)
		if !ok {
			return nil, nil
		}
		plan.param, plan.account = key, account
	}
	for _, locale := range snap.App.AvailableLocales {
		if slugSegment.MatchString(locale) && !containsString(plan.locales, locale) {
			plan.locales = append(plan.locales, locale)
		}
	}
	sort.Strings(plan.locales)
	if len(plan.locales) == 0 {
		return nil, nil
	}
	plan.supported = make([]bool, len(plan.locales))
	for i := range plan.supported {
		plan.supported[i] = true
	}
	var tenantAttrs []string
	if pendingTenant {
		tenantAttrs = applyTrailingTenantContext(d, snap, auth, requiredParts)
	}
	return plan, tenantAttrs
}

func (d *decodedMethod) localeParameter(ops []pure.Insn, reg uint32) (string, int) {
	name, n := d.parameter(ops, reg)
	if n != 3 || !(ops[2].Op == pure.OpGETIDX || d.call(ops[2], reg, "[]", 1)) {
		return "", 0
	}
	if n < len(ops) && d.call(ops[n], reg, "to_s", 0) {
		n++
	}
	if n >= len(ops) || !d.call(ops[n], reg, "presence", 0) {
		return "", 0
	}
	return name, n + 1
}

func safeTrailingLocaleContextOps(d *decodedMethod, ops []pure.Insn, requiredParts []string) bool {
	reqSet := make(map[string]bool, len(requiredParts))
	for _, p := range requiredParts {
		reqSet[p] = true
	}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETIV, pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return false
		case pure.OpSEND, pure.OpSEND0, pure.OpSSEND, pure.OpSSEND0:
			switch d.symbol(op.B) {
			case "redirect_to", "render", "head", "raise", "session", "cookies",
				"save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
				return false
			}
		case pure.OpLOADSYM:
			if reqSet[d.symbol(op.B)] {
				return false
			}
		}
	}
	return true
}

func tenantNickParam(requiredParts []string) string {
	if containsString(requiredParts, "project_nickname") {
		return "project_nickname"
	}
	if containsString(requiredParts, "nickname") {
		return "nickname"
	}
	return ""
}

func findCurrentContext(snap *snapshot.Snapshot, name, attr string) (snapshot.CurrentContext, bool) {
	for _, c := range snap.CurrentContexts {
		if c.Name == name && c.Attribute == attr {
			return c, true
		}
	}
	return snapshot.CurrentContext{}, false
}

func canLowerTrailingTenantContext(d *decodedMethod, snap *snapshot.Snapshot, auth *authPlan, ops []pure.Insn, requiredParts []string) bool {
	if !snap.App.NativePathParams || !snap.App.NativeStringDowncase {
		return false
	}
	reqSet := make(map[string]bool, len(requiredParts))
	for _, p := range requiredParts {
		if p != "shortcode" && p != "nickname" && p != "project_nickname" {
			reqSet[p] = true
		}
	}
	syms := map[string]bool{}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETIV, pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return false
		case pure.OpSEND, pure.OpSEND0, pure.OpSSEND, pure.OpSSEND0:
			sym := d.symbol(op.B)
			syms[sym] = true
			switch sym {
			case "redirect_to", "render", "head", "raise", "session", "cookies",
				"save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
				return false
			}
		case pure.OpGETCONST:
			syms[d.symbol(op.B)] = true
		case pure.OpLOADSYM:
			sym := d.symbol(op.B)
			syms[sym] = true
			if reqSet[sym] {
				return false
			}
		}
	}
	bindings := auth.bindings(snap)
	nickParam := tenantNickParam(requiredParts)
	if nickParam != "" {
		if !snap.App.NativeStringHelpers || !syms["Project"] || !syms["eager_load"] || !syms["find_by"] || !syms["slug"] || !syms["downcase"] {
			return false
		}
		if _, ok := findCurrentContext(snap, "Current", "project"); !ok {
			return false
		}
		if _, ok := findCurrentContext(snap, "Current", "organization"); !ok {
			return false
		}
		if _, exists := bindings["Current.project"]; exists {
			return false
		}
		if _, exists := bindings["Current.organization"]; exists {
			return false
		}
		proj := modelByName(snap, "Project")
		if proj == nil || !proj.NativeRead || !proj.NativeFindBy || !proj.NativeLookup || proj.PrimaryKey != "id" || proj.Adapter != auth.query.Model.Adapter {
			return false
		}
		slugCol := columnByName(proj, "slug")
		if slugCol == nil || snapshot.GoType(slugCol.Type, false) != "string" || !nativeScalarColumns([]snapshot.Column{*slugCol}) {
			return false
		}
		assoc := associationByName(proj, "organization")
		return assoc != nil && assoc.Macro == "belongs_to" && validAssociation(snap, proj, assoc)
	}
	if !syms["Organization"] || !syms["find_by"] || !syms["downcase"] {
		return false
	}
	hasLowerShortcode := false
	for _, p := range d.irep.Pool {
		if (p.Type == pure.PoolStr || p.Type == pure.PoolSStr) && strings.Contains(string(p.Str), "LOWER(shortcode)") {
			hasLowerShortcode = true
			break
		}
	}
	if !hasLowerShortcode {
		return false
	}
	if _, ok := findCurrentContext(snap, "Current", "organization"); !ok {
		return false
	}
	if _, exists := bindings["Current.organization"]; exists {
		return false
	}
	org := modelByName(snap, "Organization")
	if org == nil || !org.NativeRead || !org.NativeFindBy || !org.NativeLookup || org.PrimaryKey != "id" || org.Adapter != auth.query.Model.Adapter {
		return false
	}
	scCol := columnByName(org, "shortcode")
	return scCol != nil && snapshot.GoType(scCol.Type, false) == "string" && nativeScalarColumns([]snapshot.Column{*scCol})
}

func applyTrailingTenantContext(d *decodedMethod, snap *snapshot.Snapshot, auth *authPlan, requiredParts []string) []string {
	nickParam := tenantNickParam(requiredParts)
	limit := int64(2)
	if nickParam != "" {
		projCtx, _ := findCurrentContext(snap, "Current", "project")
		proj := modelByName(snap, "Project")
		assoc := associationByName(proj, "organization")
		slugInput := queryInput{Name: "shortcode", Type: "string", JoinParam: nickParam, Separator: "/", Lowercase: true}
		filters := []queryFilter{{Column: "slug", Value: slugInput}}
		plan := &queryPlan{
			Model:        proj,
			UniqueLookup: true,
			Complex:      true,
			Limit:        &limit,
			Filters:      filters,
			Steps: []relationStep{
				{Name: "where", Filters: filters},
				{Name: "limit", Value: limit},
			},
			Includes: []string{"organization"},
		}
		plan.association(assoc)
		lookupVar := "context" + strconv.Itoa(len(auth.lookups))
		auth.lookups = append(auth.lookups, contextRecord{
			context:  projCtx,
			query:    plan,
			variable: lookupVar,
		})
		if auth.aliases == nil {
			auth.aliases = map[string]contextBinding{}
		}
		auth.aliases["Current.organization"] = contextBinding{
			model:       modelByName(snap, assoc.ClassName),
			query:       plan,
			expr:        lookupVar + "." + goIdent(assoc.Name),
			association: assoc,
		}
		return []string{"Current.project", "Current.organization"}
	}
	orgCtx, _ := findCurrentContext(snap, "Current", "organization")
	org := modelByName(snap, "Organization")
	scInput := queryInput{Name: "shortcode", Type: "string", Lowercase: true}
	filters := []queryFilter{{Column: "shortcode", Value: scInput}}
	plan := &queryPlan{
		Model:        org,
		UniqueLookup: true,
		Complex:      true,
		Limit:        &limit,
		Filters:      filters,
		Steps: []relationStep{
			{Name: "where_lower", Filters: filters},
			{Name: "limit", Value: limit},
		},
	}
	auth.lookups = append(auth.lookups, contextRecord{
		context:  orgCtx,
		query:    plan,
		variable: "context" + strconv.Itoa(len(auth.lookups)),
	})
	return []string{"Current.organization"}
}

func (d *decodedMethod) localeFallback(snap *snapshot.Snapshot, auth *authPlan, ops []pure.Insn, reg uint32, end int) (string, int, bool) {
	if len(ops) < 2 {
		return "", 0, false
	}
	last := len(ops) - 2
	if ops[last].Op != pure.OpGETCONST || ops[last].A != reg || d.symbol(ops[last].B) != "I18n" ||
		!d.call(ops[last+1], reg, "default_locale", 0) {
		return "", 0, false
	}
	if last == 0 {
		return "", end, true
	}
	if auth == nil {
		if last == 6 &&
			ops[0].Op == pure.OpGETCONST && ops[0].A == reg &&
			d.call(ops[1], reg, d.symbol(ops[1].B), 0) &&
			ops[2].Op == pure.OpLOADSYM && ops[2].A == reg+1 &&
			d.call(ops[3], reg, "try", 1) &&
			d.call(ops[4], reg, "presence", 0) &&
			ops[5].Op == pure.OpJMPIF && ops[5].A == reg && branchTarget(ops[5]) == end {
			return "", ops[5].Addr, true
		}
		return "", 0, false
	}
	if last != 5 && last != 6 {
		return "", 0, false
	}
	if ops[0].Op != pure.OpGETCONST || ops[0].A != reg || !d.call(ops[1], reg, d.symbol(ops[1].B), 0) {
		return "", 0, false
	}
	context := d.symbol(ops[0].B) + "." + d.symbol(ops[1].B)
	field := d.symbol(ops[2].B)
	if last == 5 {
		if !d.call(ops[2], reg, field, 0) {
			return "", 0, false
		}
	} else {
		binding, ok := auth.bindings(snap)[context]
		if !ok || binding.model == nil || !binding.model.NativeTry ||
			ops[2].Op != pure.OpLOADSYM || ops[2].A != reg+1 || !d.call(ops[3], reg, "try", 1) {
			return "", 0, false
		}
	}
	jump := ops[last-1]
	if !queryParameterName(field) || !d.call(ops[last-2], reg, "presence", 0) ||
		jump.Op != pure.OpJMPIF || jump.A != reg || branchTarget(jump) != end {
		return "", 0, false
	}
	expr, column := auth.field(snap, context+"."+field, "string")
	if column == nil {
		return "", 0, false
	}
	if column.Nullable {
		expr += ".String"
	}
	return expr, jump.Addr, true
}

func (p *localePlan) translation(snap *snapshot.Snapshot, key string, planning bool) string {
	for i, previous := range p.keys {
		if previous == key {
			return fmt.Sprintf("%sTranslation%d[localeIndex]", p.pageName, i)
		}
	}
	values := make([]string, len(p.locales))
	if !planning {
		for i, locale := range p.locales {
			value, ok := snap.ResolvedTranslations[locale][key]
			if !ok || value.Error != "" {
				p.supported[i] = false
			} else {
				values[i] = value.Value
			}
		}
	}
	index := len(p.keys)
	p.keys = append(p.keys, key)
	p.values = append(p.values, values)
	return fmt.Sprintf("%sTranslation%d[localeIndex]", p.pageName, index)
}

func (p *localePlan) specs() []snapshot.TranslationSpec {
	var specs []snapshot.TranslationSpec
	for _, locale := range p.locales {
		for _, key := range p.keys {
			specs = append(specs, snapshot.TranslationSpec{Locale: locale, Key: key})
		}
	}
	return specs
}

func (p *localePlan) supportedLocales() []string {
	var locales []string
	for i, locale := range p.locales {
		if p.supported[i] {
			locales = append(locales, locale)
		}
	}
	return locales
}

func emitLocaleTables(b *bytes.Buffer, p *localePlan) {
	fmt.Fprintf(b, "var %sLocaleNames = %#v\n", p.pageName, p.locales)
	for i, values := range p.values {
		fmt.Fprintf(b, "var %sTranslation%d = %#v\n", p.pageName, i, values)
	}
}

func emitLocaleSelection(b *bytes.Buffer, snap *snapshot.Snapshot, p *localePlan) {
	requested := "queryValues.Get(" + strconv.Quote(p.param) + ")"
	if p.fromPath {
		requested = "params.Get(" + strconv.Quote(p.param) + ")"
	}
	account := p.account
	if account == "" {
		account = `""`
	}
	fmt.Fprintf(b, "selectedLocale, ok := ibishttp.SelectLocale(%s, %s, %q, %#v); if !ok { return ibishttp.ErrFallback }\n", requested, account, snap.App.DefaultLocale, p.allowed)
	b.WriteString("localeIndex := -1\nswitch selectedLocale {\n")
	for i, locale := range p.locales {
		if p.supported[i] {
			fmt.Fprintf(b, "case %q: localeIndex = %d\n", locale, i)
		}
	}
	b.WriteString("}\nif localeIndex < 0 { return ibishttp.ErrFallback }\n")
}

func pagePathParameters(auth *authPlan, plan *queryPlan, locale *localePlan) ([]pathParameter, bool) {
	paths, ok := pathParameters(auth, plan)
	if !ok || locale == nil || !locale.fromPath {
		return paths, ok
	}
	for _, path := range paths {
		if path.name == locale.param {
			return paths, path.typ == "string"
		}
	}
	return append(paths, pathParameter{name: locale.param, typ: "string"}), true
}

func optionalQueryKeys(page *compiledPage) []string {
	var keys []string
	if page.locale != nil && !page.locale.fromPath {
		keys = append(keys, page.locale.param)
	}
	if page.plan != nil && page.plan.PageLimit > 0 && page.plan.OffsetParam != "" && !containsString(keys, page.plan.OffsetParam) {
		keys = append(keys, page.plan.OffsetParam)
	}
	return keys
}

func localeTranslationExpr(c *pageCompiler, key string) (string, bool) {
	if c.locale != nil {
		if strings.Contains(key, "%{") || !streamLiteral(key) {
			return "", false
		}
		return c.locale.translation(c.snap, key, c.capturePlanning), true
	}
	return "", false
}
