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
	if !method.TopLevelConstants || !snap.App.NativeLocale || !snap.App.NativeQueryParams || !snap.App.NativeStringHelpers {
		return nil
	}
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 7 {
		return nil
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
		return nil
	}
	set := o[setIdx]
	root := set.A
	arg := root + 1
	var end int
	var targetAddr int
	if setIdx == len(o)-2 {
		end = setIdx - 1
		move, ret := o[end], o[setIdx+1]
		if move.Op != pure.OpMOVE || uint32(move.B) != arg || ret.Op != pure.OpRETURN || ret.A != move.A {
			return nil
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
			return nil
		}
	}

	if end == 4 && o[1].Op == pure.OpGETCONST && o[1].A == root && d.symbol(o[1].B) == "I18n" &&
		o[2].Op == pure.OpGETCONST && o[2].A == arg && d.symbol(o[2].B) == "I18n" &&
		d.call(o[3], arg, "default_locale", 0) {
		return &localePlan{staticDefault: true}
	}
	if end < 8 {
		return nil
	}
	plan := &localePlan{}
	if o[1].Op == pure.OpGETCONST && o[1].A == root && d.symbol(o[1].B) == "I18n" {
		// I18n.locale = params[:locale].presence || Current.user.lang.presence || I18n.default_locale
		key, n := d.localeParameter(o[2:end], arg)
		jump := 2 + n
		if n == 0 || jump >= end || o[jump].Op != pure.OpJMPIF || o[jump].A != arg {
			return nil
		}
		account, guard, ok := d.localeFallback(snap, auth, o[jump+1:end], arg, targetAddr)
		if !ok || (branchTarget(o[jump]) != targetAddr && branchTarget(o[jump]) != guard) {
			return nil
		}
		plan.param, plan.account = key, account
	} else {
		// requested = params[:locale].to_s.presence
		// I18n.locale = if requested && %w[en fr].include?(requested) ... end
		temp := o[1].A
		key, n := d.localeParameter(o[1:end], temp)
		pos := 1 + n
		if n == 0 || pos+4 >= end {
			return nil
		}
		save, receiver, load, branch := o[pos], o[pos+1], o[pos+2], o[pos+3]
		if save.Op != pure.OpMOVE || uint32(save.B) != temp || save.A >= temp ||
			receiver.Op != pure.OpGETCONST || receiver.A != root || d.symbol(receiver.B) != "I18n" ||
			load.Op != pure.OpMOVE || load.A != arg || uint32(load.B) != save.A ||
			branch.Op != pure.OpJMPNOT || branch.A != arg {
			return nil
		}
		pos += 4
		for pos < end && o[pos].Op == pure.OpSTRING && o[pos].A == arg+uint32(len(plan.allowed)) {
			if int(o[pos].B) >= len(d.irep.Pool) {
				return nil
			}
			pool := d.irep.Pool[o[pos].B]
			if pool.Type != pure.PoolStr && pool.Type != pure.PoolSStr {
				return nil
			}
			value := string(pool.Str)
			if !slugSegment.MatchString(value) {
				return nil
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
			return nil
		}
		account, _, ok := d.localeFallback(snap, auth, o[pos+6:end], arg, targetAddr)
		if !ok {
			return nil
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
		return nil
	}
	plan.supported = make([]bool, len(plan.locales))
	for i := range plan.supported {
		plan.supported[i] = true
	}
	return plan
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
	if page.locale != nil && !page.locale.fromPath {
		return []string{page.locale.param}
	}
	return nil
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
