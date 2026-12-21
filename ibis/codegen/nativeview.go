package codegen

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// A binding is a concrete Go value inferred from a controller query or
// association. Related records can provide a foreign key for route helpers.
type binding struct {
	model          *snapshot.Model
	goExpr         string
	collection     bool
	id             string
	fresh          bool
	associationKey string
	countExpr      string
	related        bool
}

type pageCompiler struct {
	snap              *snapshot.Snapshot
	controller        *snapshot.Controller
	vm                *pure.MrbState
	capturePlanning   bool
	helpers           []snapshot.HelperSpec
	vars              map[string]binding
	serial            int
	form              *snapshot.Model
	formName          string
	formRecord        binding
	formRecordName    string
	active            map[string]bool
	needed            map[string]*snapshot.Association
	fullAssociations  map[string]bool
	fields            map[string]map[string]bool
	failure           string
	directory         string
	locale            *localePlan
	islands           []string
	hostContextIvars  map[string]int
	hostContextFields map[int][]string
	loopDepth         int
	cacheDepth        int
}

func (c *pageCompiler) view(name string) (string, bool) {
	for _, v := range c.snap.Views {
		if v.Path == name {
			return v.Source, true
		}
	}
	return "", false
}

func (c *pageCompiler) resolve(expr string) (binding, bool) {
	if b, ok := c.vars[expr]; ok {
		return b, true
	}
	base, member, ok := strings.Cut(expr, ".")
	if !ok {
		return binding{}, false
	}
	if member == "new" {
		m := modelByName(c.snap, base)
		return binding{model: m, fresh: true}, m != nil && m.NativeRead && m.NativeNew
	}
	b, ok := c.vars[base]
	if !ok || b.collection || b.fresh {
		return binding{}, false
	}
	a := associationByName(b.model, member)
	if a == nil || a.Scoped || a.Polymorphic {
		return binding{}, false
	}
	m := modelByName(c.snap, a.ClassName)
	if m == nil || !m.NativeRead {
		return binding{}, false
	}
	if a.Macro == "has_many" {
		if b.related {
			return binding{}, false
		}
		key := b.model.Name + "." + a.Name
		if c.needed != nil {
			c.needed[key] = a
		}
		return binding{model: m, goExpr: b.goExpr + "." + goIdent(a.Name), collection: true, related: true, associationKey: key, countExpr: b.goExpr + ".ibisCount" + goIdent(a.Name)}, true
	}
	if a.Macro == "belongs_to" && columnByName(b.model, a.ForeignKey) != nil {
		col := columnByName(b.model, a.ForeignKey)
		if snapshot.GoType(col.Type, col.Nullable) == "int64" {
			c.useField(b.model, a.ForeignKey)
			related := binding{model: m, id: b.goExpr + "." + goIdent(a.ForeignKey), related: true}
			// Retain the existing foreign-key route helper for collection
			// children. A root belongs_to can also be projected by a join.
			if !b.related && usableAssociationField(b.model, a) {
				key := b.model.Name + "." + a.Name
				c.needed[key] = a
				c.fullAssociations[key] = true
				related.goExpr = b.goExpr + "." + goIdent(a.Name)
			}
			return related, true
		}
	}
	return binding{}, false
}

func (c *pageCompiler) useField(model *snapshot.Model, field string) {
	if c.fields[model.Name] == nil {
		c.fields[model.Name] = map[string]bool{}
	}
	c.fields[model.Name][field] = true
}

func (c *pageCompiler) recordHostContextField(idx int, field string) {
	if c.hostContextFields == nil {
		c.hostContextFields = map[int][]string{}
	}
	for _, existing := range c.hostContextFields[idx] {
		if existing == field {
			return
		}
	}
	c.hostContextFields[idx] = append(c.hostContextFields[idx], field)
}

func (c *pageCompiler) recordID(b binding) string {
	if b.model == nil || !b.model.NativeForm {
		return ""
	}
	if b.id != "" {
		return b.id
	}
	if b.model == nil || b.collection || b.fresh || b.goExpr == "" {
		return ""
	}
	col := columnByName(b.model, b.model.PrimaryKey)
	if col == nil || snapshot.GoType(col.Type, col.Nullable) != "int64" {
		return ""
	}
	c.useField(b.model, b.model.PrimaryKey)
	return b.goExpr + "." + goIdent(b.model.PrimaryKey)
}

func literal(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	if len(expr) < 2 || strings.Contains(expr, "#{") {
		return "", false
	}
	if expr[0] == '"' && expr[len(expr)-1] == '"' {
		v, err := strconv.Unquote(expr)
		return v, err == nil
	}
	if expr[0] == '\'' && expr[len(expr)-1] == '\'' && !strings.ContainsAny(expr[1:len(expr)-1], "\\'") {
		return expr[1 : len(expr)-1], true
	}
	return "", false
}

// splitRubyArgs splits only top-level separators within the recognized helper
// syntax. Other Ruby expressions are rejected by the individual lowering rule.
func splitRubyArgs(src string) []string {
	var out []string
	start, depth := 0, 0
	var quote byte
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if quote != 0 {
			if ch == '\\' {
				i++
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(src[start:i]))
				start = i + 1
			}
		}
	}
	if quote != 0 || depth != 0 {
		return nil
	}
	if v := strings.TrimSpace(src[start:]); v != "" {
		out = append(out, v)
	}
	return out
}

func options(args []string, allowed ...string) (map[string]string, bool) {
	out := map[string]string{}
	for _, arg := range args {
		key, value, ok := strings.Cut(arg, ":")
		if !ok || !containsString(allowed, key) {
			return nil, false
		}
		if _, duplicate := out[key]; duplicate {
			return nil, false
		}
		out[key] = strings.TrimSpace(value)
	}
	return out, true
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func streamLiteral(text string) bool {
	for _, r := range text {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_:/.-", r)) {
			return false
		}
	}
	return true
}

func stringOption(opts map[string]string, name string) (string, bool) {
	v, ok := opts[name]
	if !ok {
		return "", true
	}
	return literal(v)
}

// value lowers strings and supported typed attribute reads to a Go string.
func (c *pageCompiler) value(expr string) (string, bool) {
	if v, ok := literal(expr); ok {
		return strconv.Quote(v), true
	}
	if expr == "I18n.locale" && c.locale != nil {
		return c.locale.pageName + "LocaleNames[localeIndex]", true
	}
	if c.snap.App.NativeI18n {
		for _, name := range []string{"t", "translate", "I18n.t"} {
			var keyExpr string
			if strings.HasPrefix(expr, name+"(") && strings.HasSuffix(expr, ")") {
				keyExpr = expr[len(name)+1 : len(expr)-1]
			} else if strings.HasPrefix(expr, name+" ") {
				keyExpr = strings.TrimSpace(strings.TrimPrefix(expr, name+" "))
			} else {
				continue
			}
			args := splitRubyArgs(keyExpr)
			if len(args) == 0 || len(args) > 2 {
				return "", false
			}
			var key string
			var ok bool
			first := strings.TrimSpace(args[0])
			if strings.HasPrefix(first, ":") && queryParameterName(first[1:]) {
				key, ok = first[1:], true
			} else {
				key, ok = literal(first)
			}
			if !ok || strings.HasPrefix(key, ".") || strings.HasSuffix(key, "_html") || strings.HasSuffix(key, ".html") {
				return "", false
			}
			var defVal string
			hasDef := false
			if len(args) == 2 {
				opts, optOK := options(args[1:], "default")
				if !optOK {
					return "", false
				}
				defVal, hasDef = stringOption(opts, "default")
				if !hasDef {
					return "", false
				}
			}
			if c.locale != nil {
				if expr, ok := localeTranslationExpr(c, key); ok {
					return expr, true
				}
				if hasDef {
					return strconv.Quote(defVal), true
				}
				return "", false
			}
			translation, ok := c.snap.I18n[c.snap.App.DefaultLocale][key]
			if ok && !strings.Contains(translation, "%{") {
				return strconv.Quote(translation), true
			}
			if !ok && hasDef && !strings.Contains(defVal, "%{") {
				return strconv.Quote(defVal), true
			}
			return "", false
		}
	}
	if strings.HasSuffix(expr, "_path") || strings.Contains(expr, "_path(") {
		if result, ok := c.routeExpr(expr); ok {
			return result, true
		}
	}
	if expr == "notice" { // anonymous sessions without flash only
		return `""`, true
	}
	if strings.HasPrefix(expr, "@") && len(c.hostContextIvars) > 0 {
		if idx, ok := c.hostContextIvars[expr]; ok {
			c.recordHostContextField(idx, expr)
			return fmt.Sprintf("hostCtx%d[%q]", idx, expr), true
		}
		if base, attr, ok := strings.Cut(expr, "."); ok && queryParameterName(attr) {
			if idx, ok := c.hostContextIvars[base]; ok {
				c.recordHostContextField(idx, expr)
				return fmt.Sprintf("hostCtx%d[%q]", idx, expr), true
			}
		}
	}
	dot := strings.LastIndexByte(expr, '.')
	if dot < 0 {
		return "", false
	}
	base, field := expr[:dot], expr[dot+1:]
	b, found := c.resolve(base)
	if found && b.collection && b.goExpr != "" && (field == "size" || field == "length" || field == "count") {
		return "strconv.Itoa(len(" + b.goExpr + "))", true
	}
	if !found || b.collection || b.fresh || b.goExpr == "" {
		return "", false
	}
	col := columnByName(b.model, field)
	if col == nil {
		return "", false
	}
	c.useField(b.model, field)
	read := b.goExpr + "." + goIdent(field)
	switch snapshot.GoType(col.Type, col.Nullable) {
	case "string":
		return read, true
	case "sql.NullString":
		return read + ".String", true
	case "int64":
		return "strconv.FormatInt(" + read + ", 10)", true
	}
	return "", false
}

func (c *pageCompiler) route(name string, ids []string) (string, bool) {
	if c.controller != nil && c.controller.CustomDefaultURLOptions {
		return "", false
	}
	for _, r := range c.snap.Routes {
		if r.Name != name || r.DynamicConstraint {
			continue
		}
		if _, reason := validateRouteConstraints(r); reason != "" {
			continue
		}
		pattern := strings.TrimSuffix(r.Pattern, "(.:format)")
		var parts []string
		index := 0
		for _, part := range strings.Split(pattern, "/") {
			if strings.HasPrefix(part, ":") {
				if index >= len(ids) || ids[index] == "" {
					return "", false
				}
				parts = append(parts, "strconv.FormatInt("+ids[index]+", 10)")
				index++
			} else {
				if strings.ContainsAny(part, ":*()") {
					return "", false
				}
				parts = append(parts, strconv.Quote(part))
			}
		}
		if index != len(ids) {
			return "", false
		}
		if len(ids) == 0 {
			return strconv.Quote(pattern), true
		}
		return strings.Join(parts, ` + "/" + `), true
	}
	return "", false
}

func (c *pageCompiler) routeExpr(expr string) (string, bool) {
	if strings.HasSuffix(expr, "_path") {
		return c.route(strings.TrimSuffix(expr, "_path"), nil)
	}
	if before, after, ok := strings.Cut(expr, "_path("); ok && strings.HasSuffix(after, ")") {
		b, ok := c.resolve(strings.TrimSuffix(after, ")"))
		if !ok {
			return "", false
		}
		return c.route(before, []string{c.recordID(b)})
	}
	items := []string{expr}
	if strings.HasPrefix(expr, "[") && strings.HasSuffix(expr, "]") {
		items = splitRubyArgs(expr[1 : len(expr)-1])
	}
	var keys, ids []string
	for i, item := range items {
		b, ok := c.resolve(item)
		if !ok || b.collection {
			return "", false
		}
		if b.fresh {
			if i != len(items)-1 {
				return "", false
			}
			keys = append(keys, b.model.RouteKey)
		} else {
			keys = append(keys, b.model.SingularKey)
			ids = append(ids, c.recordID(b))
		}
	}
	if len(keys) == 0 {
		return "", false
	}
	return c.route(strings.Join(keys, "_"), ids)
}

func (c *pageCompiler) expression(out *strings.Builder, w, expr string) bool {
	for _, helper := range []string{"render", "link_to", "button_to", "turbo_stream_from", "content_tag"} {
		if strings.HasPrefix(expr, helper+"(") && strings.HasSuffix(expr, ")") {
			expr = helper + " " + expr[len(helper)+1:len(expr)-1]
			break
		}
	}
	if v, ok := c.value(expr); ok {
		fmt.Fprintf(out, "view.WriteEscaped(%s, %s)\n", w, v)
		return true
	}
	if expr == "csp_meta_tag" {
		if c.snap.Security.CSPNonce {
			fmt.Fprintf(out, "view.WriteCSPMetaTag(%s, tokens.CSPNonce())\n", w)
		}
		return true
	}
	if v, ok := c.snap.Assets.StaticHelpers[expr]; ok {
		fmt.Fprintf(out, "%s.WriteString(%q)\n", w, v)
		return true
	}
	switch expr {
	case "csrf_meta_tags":
		fmt.Fprintf(out, "view.WriteCSRFMetaTags(%s, tokens.Global())\n", w)
		return true
	case "yield":
		fmt.Fprintf(out, "%s.Write(body.Bytes())\n", w)
		return true
	case "yield :head":
		fmt.Fprintf(out, "%s.Write(head.Bytes())\n", w)
		return true
	case "turbo_exempts_page_from_preview":
		out.WriteString("head.WriteString(`<meta name=\"turbo-cache-control\" content=\"no-preview\">`)\n")
		return true
	}
	if strings.HasPrefix(expr, "content_for(:title) || ") {
		if fallback, ok := literal(strings.TrimPrefix(expr, "content_for(:title) || ")); ok {
			fmt.Fprintf(out, "if title == \"\" { title = %q }; view.WriteEscaped(%s, title)\n", fallback, w)
			return true
		}
	}
	if strings.HasPrefix(expr, "render ") {
		return c.renderPartial(out, w, strings.TrimSpace(strings.TrimPrefix(expr, "render ")))
	}
	if strings.HasPrefix(expr, "turbo_stream_from ") {
		name := strings.TrimSpace(strings.TrimPrefix(expr, "turbo_stream_from "))
		v, ok := literal(name)
		if ok && streamLiteral(v) {
			fmt.Fprintf(out, "view.TurboStream(%s, signer.Sign(%q))\n", w, v)
			return true
		}
		// Interpolation of a typed primary key within a literal stream name.
		if strings.HasPrefix(name, `"`) && strings.HasSuffix(name, `"`) {
			prefix, rest, ok := strings.Cut(name[1:len(name)-1], "#{")
			field, suffix, end := strings.Cut(rest, "}")
			if ok && end && streamLiteral(prefix) && streamLiteral(suffix) {
				base, attr, split := strings.Cut(field, ".")
				record, known := c.vars[base]
				if split && known && attr == record.model.PrimaryKey && c.recordID(record) != "" {
					value := "strconv.FormatInt(" + c.recordID(record) + ", 10)"
					fmt.Fprintf(out, "view.TurboStream(%s, signer.Sign(%q + %s + %q))\n", w, prefix, value, suffix)
					return true
				}
			}
		}
		return false
	}
	if strings.HasPrefix(expr, "dom_id(") && strings.HasSuffix(expr, ")") {
		args := splitRubyArgs(expr[len("dom_id(") : len(expr)-1])
		if len(args) < 1 || len(args) > 2 {
			return false
		}
		b, ok := c.resolve(args[0])
		if !ok || c.recordID(b) == "" {
			return false
		}
		prefix := b.model.SingularKey
		if len(args) == 2 {
			if !strings.HasPrefix(args[1], ":") {
				return false
			}
			prefix = strings.TrimPrefix(args[1], ":") + "_" + prefix
		}
		fmt.Fprintf(out, "view.WriteEscaped(%s, view.DomID(%q, %s))\n", w, prefix, c.recordID(b))
		return true
	}
	if strings.HasPrefix(expr, "pluralize(") && strings.HasSuffix(expr, ")") {
		if c.locale != nil {
			return false
		}
		args := splitRubyArgs(expr[len("pluralize(") : len(expr)-1])
		if len(args) != 2 || !strings.HasSuffix(args[0], ".size") {
			return false
		}
		b, ok := c.resolve(strings.TrimSuffix(args[0], ".size"))
		label, labelOK := literal(args[1])
		if !ok || !b.collection || !labelOK || label != b.model.SingularKey {
			return false
		}
		count := b.countExpr
		if count == "" {
			count = "len(" + b.goExpr + ")"
		}
		fmt.Fprintf(out, "view.WriteEscaped(%s, view.Pluralize(%s, %q, %q))\n", w, count, label, b.model.RouteKey)
		return true
	}
	if strings.HasPrefix(expr, "truncate(") && strings.HasSuffix(expr, ")") {
		args := splitRubyArgs(expr[len("truncate(") : len(expr)-1])
		if len(args) != 2 || !strings.HasPrefix(args[1], "length:") {
			return false
		}
		v, ok := c.value(args[0])
		length, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(args[1], "length:")))
		if !ok || err != nil || length < 3 {
			return false
		}
		fmt.Fprintf(out, "view.WriteEscaped(%s, view.Truncate(%s, %d))\n", w, v, length)
		return true
	}
	if strings.HasPrefix(expr, "content_tag ") {
		return c.contentTag(out, w, splitRubyArgs(strings.TrimPrefix(expr, "content_tag ")))
	}
	if strings.HasPrefix(expr, "link_to ") || strings.HasPrefix(expr, "button_to ") {
		return c.linkOrButton(out, w, expr)
	}
	if c.form != nil && strings.HasPrefix(expr, c.formName+".") {
		return c.formField(out, w, strings.TrimPrefix(expr, c.formName+"."))
	}
	return c.customHTMLHelper(out, w, expr)
}

func (c *pageCompiler) linkOrButton(out *strings.Builder, w, expr string) bool {
	helper, argText, _ := strings.Cut(expr, " ")
	args := splitRubyArgs(argText)
	if len(args) < 2 {
		return false
	}
	text, ok := c.value(args[0])
	href, pathOK := c.routeExpr(args[1])
	opts, optsOK := options(args[2:], "class", "method", "form_class", "data")
	class, classOK := stringOption(opts, "class")
	if !ok || !pathOK || !optsOK || !classOK {
		return false
	}
	if helper == "link_to" {
		if len(opts) > 1 || (len(opts) == 1 && opts["class"] == "") {
			return false
		}
		if c.capturePlanning || c.snap.HelperCaptureAttempted {
			if !c.standardHTML("link_to") {
				return false
			}
			label, ok := c.helperValue(args[0])
			if !ok {
				return false
			}
			operands := []helperOperand{label, helperPath(href)}
			if class != "" {
				attr := helperLiteral("string", class)
				attr.option = "class"
				operands = append(operands, attr)
			}
			return c.emitHelper(out, w, "link_to", "", operands)
		}
		fmt.Fprintf(out, "view.RailsLink(%s, %s, %s, %q)\n", w, text, href, class)
		return true
	}
	if opts["method"] != ":delete" {
		return false
	}
	formClass, ok := stringOption(opts, "form_class")
	if !ok {
		return false
	}
	confirm := ""
	if data, ok := opts["data"]; ok {
		if !strings.HasPrefix(data, "{") || !strings.HasSuffix(data, "}") {
			return false
		}
		attrs, ok := options(splitRubyArgs(strings.TrimSpace(data[1:len(data)-1])), "turbo_confirm")
		if !ok || len(attrs) != 1 {
			return false
		}
		confirm, ok = stringOption(attrs, "turbo_confirm")
		if !ok {
			return false
		}
	}
	fmt.Fprintf(out, "view.RailsButton(%s, %s, %s, %q, %q, %q, tokens.Form(%s, \"delete\"))\n", w, text, href, class, formClass, confirm, href)
	return true
}

// renderPartial resolves Rails model partials and explicit partial paths with
// typed locals. Locals are scoped to the partial invocation.
func (c *pageCompiler) renderPartial(out *strings.Builder, w, expr string) bool {
	args := splitRubyArgs(expr)
	if len(args) == 0 {
		return false
	}
	if strings.HasPrefix(args[0], "partial:") {
		name := strings.TrimSpace(strings.TrimPrefix(args[0], "partial:"))
		if len(args) == 1 {
			args = []string{name}
		} else if len(args) == 2 && strings.HasPrefix(args[1], "locals:") {
			locals := strings.TrimSpace(strings.TrimPrefix(args[1], "locals:"))
			if !strings.HasPrefix(locals, "{") || !strings.HasSuffix(locals, "}") {
				return false
			}
			args = append([]string{name}, splitRubyArgs(locals[1:len(locals)-1])...)
		} else {
			return false
		}
	}
	if name, ok := literal(args[0]); ok {
		if strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
			return false
		}
		if !strings.Contains(name, "/") {
			name = path.Join(c.directory, name)
		}
		dir, base := path.Split(name)
		locals := map[string]binding{}
		rawLocals := map[string]string{}
		localsOK := true
		for _, arg := range args[1:] {
			key, value, ok := strings.Cut(arg, ":")
			if !ok || key == "" || strings.HasPrefix(key, "@") {
				return false
			}
			valExpr := strings.TrimSpace(value)
			rawLocals[key] = valExpr
			b, ok := c.resolve(valExpr)
			if !ok {
				localsOK = false
			} else {
				locals[key] = b
			}
		}
		if localsOK && c.compilePartial(out, w, dir+"_"+base+".html.erb", locals) {
			return true
		}
		return c.rubyIslandPartial(out, w, name, rawLocals)
	}
	if len(args) != 1 {
		return false
	}
	b, ok := c.resolve(expr)
	if !ok || b.model.PartialPath == "" || b.fresh || b.goExpr == "" {
		return false
	}
	dir, base := path.Split(b.model.PartialPath)
	partial := dir + "_" + base + ".html.erb"
	if !b.collection {
		return c.compilePartial(out, w, partial, map[string]binding{base: b})
	}
	if b.associationKey != "" {
		c.fullAssociations[b.associationKey] = true
	}
	c.serial++
	item := fmt.Sprintf("record%d", c.serial)
	fmt.Fprintf(out, "for _, %s := range %s { _ = %s\n", item, b.goExpr, item)
	c.loopDepth++
	ok = c.compilePartial(out, w, partial, map[string]binding{base: {model: b.model, goExpr: item, related: b.related}})
	c.loopDepth--
	out.WriteString("}\n")
	return ok
}

func (c *pageCompiler) compilePartial(out *strings.Builder, w, partial string, locals map[string]binding) bool {
	if c.active[partial] {
		return false
	}
	src, ok := c.view(partial)
	if !ok {
		return false
	}
	nodes, err := ParseERB(src)
	if err != nil {
		return false
	}
	c.active[partial] = true
	defer delete(c.active, partial)
	oldVars, oldDir := c.vars, c.directory
	c.vars = make(map[string]binding, len(oldVars)+len(locals))
	for k, v := range oldVars {
		if strings.HasPrefix(k, "@") {
			c.vars[k] = v
		}
	}
	for k, v := range locals {
		c.vars[k] = v
	}
	c.directory = path.Dir(partial)
	defer func() { c.vars, c.directory = oldVars, oldDir }()
	ok = c.compileNodes(out, w, nodes, len(c.active))
	if !ok {
		c.failure = partial + ": " + c.failure
	}
	return ok
}

// The rendered GET forms only bind newly constructed or freshly loaded
// records. No validation has run, and the snapshot checks the errors accessor.
func (c *pageCompiler) emptyErrors(expr string) bool {
	base, tail, ok := strings.Cut(expr, ".errors")
	if !ok {
		return false
	}
	b, ok := c.resolve(base)
	return ok && !b.collection && b.model.NativeForm && tail == ".any?"
}

func (c *pageCompiler) formClass(expr string) (string, bool) {
	if expr == "" {
		return "", true
	}
	if v, ok := literal(expr); ok {
		return v, true
	}
	if !strings.HasPrefix(expr, "[") || !strings.HasSuffix(expr, "]") {
		return "", false
	}
	var classes []string
	for _, item := range splitRubyArgs(expr[1 : len(expr)-1]) {
		if v, ok := literal(item); ok {
			classes = append(classes, v)
			continue
		}
		if !strings.HasPrefix(item, "{") || !strings.HasSuffix(item, "}") {
			return "", false
		}
		for _, entry := range splitRubyArgs(item[1 : len(item)-1]) {
			if len(entry) == 0 || (entry[0] != '"' && entry[0] != '\'') {
				return "", false
			}
			key, condition, ok := strings.Cut(entry[1:], string(entry[0])+":")
			class, valid := literal(string(entry[0]) + key + string(entry[0]))
			if !ok || !valid {
				return "", false
			}
			prefix := c.formRecordName + ".errors[:"
			attribute, check, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(condition), prefix), "]")
			if !strings.HasPrefix(strings.TrimSpace(condition), prefix) || !ok || columnByName(c.form, attribute) == nil {
				return "", false
			}
			switch check {
			case ".none?":
				classes = append(classes, class)
			case ".any?":
			default:
				return "", false
			}
		}
	}
	var tokens []string
	for _, class := range classes {
		for _, token := range strings.Fields(class) {
			if !containsString(tokens, token) {
				tokens = append(tokens, token)
			}
		}
	}
	return strings.Join(tokens, " "), true
}

func (c *pageCompiler) formField(out *strings.Builder, w, expr string) bool {
	method, argsText, spaced := strings.Cut(expr, " ")
	if !spaced {
		return false
	}
	args := splitRubyArgs(argsText)
	if len(args) == 0 {
		return false
	}
	positionals := 1
	if method == "submit" && strings.HasPrefix(args[0], "class:") {
		positionals = 0
	}
	opts, ok := options(args[positionals:], "class", "rows")
	class, valid := c.formClass(opts["class"])
	if !ok || !valid {
		return false
	}
	if method == "submit" {
		if opts["rows"] != "" {
			return false
		}
		var label string
		if positionals == 1 {
			label, ok = literal(args[0])
			if !ok {
				return false
			}
		} else {
			if c.snap.App.DefaultLocale != "en" || c.form.HumanName == "" {
				return false
			}
			action := "update"
			if c.formRecord.fresh {
				action = "create"
			}
			translations := c.snap.I18n["en"]
			label = translations["helpers.submit."+c.form.SingularKey+"."+action]
			if label == "" {
				label = translations["helpers.submit."+action]
			}
			if label == "" {
				return false
			}
			label = strings.ReplaceAll(label, "%{model}", c.form.HumanName)
			if strings.Contains(label, "%{") {
				return false
			}
		}
		fmt.Fprintf(out, "view.RailsFormSubmit(%s, %q, %q)\n", w, label, class)
		return true
	}
	attribute := strings.TrimPrefix(args[0], ":")
	col := columnByName(c.form, attribute)
	if !strings.HasPrefix(args[0], ":") || col == nil || !nativeScalarColumns([]snapshot.Column{*col}) {
		return false
	}
	if c.formRecord.fresh && (col.HasDefault || col.Default != "") {
		return false
	}
	switch method {
	case "label":
		if opts["rows"] != "" || attribute == "" || strings.Contains(attribute, "_") {
			return false
		}
		for _, translations := range c.snap.I18n {
			for _, key := range []string{"helpers.label." + c.form.SingularKey + "." + attribute, "activerecord.attributes." + c.form.SingularKey + "." + attribute, "attributes." + attribute} {
				if _, ok := translations[key]; ok {
					return false
				}
			}
		}
		label := strings.ToUpper(attribute[:1]) + attribute[1:]
		fmt.Fprintf(out, "view.RailsFormLabel(%s, %q, %q, %q, %q)\n", w, c.form.SingularKey, attribute, label, class)
	case "text_field", "text_area", "textarea":
		value, present := `""`, "false"
		if !c.formRecord.fresh {
			c.useField(c.form, attribute)
			read := c.formRecord.goExpr + "." + goIdent(attribute)
			switch snapshot.GoType(col.Type, col.Nullable) {
			case "string":
				value, present = read, "true"
			case "sql.NullString":
				value, present = read+".String", read+".Valid"
			default:
				return false
			}
		}
		if method == "text_field" {
			if opts["rows"] != "" {
				return false
			}
			fmt.Fprintf(out, "view.RailsModelFormInput(%s, %q, %q, %q, %s, %s)\n", w, c.form.SingularKey, attribute, class, value, present)
		} else {
			rows, err := strconv.Atoi(opts["rows"])
			if err != nil || rows <= 0 {
				return false
			}
			fmt.Fprintf(out, "view.RailsModelFormTextarea(%s, %q, %q, %q, %s, %d)\n", w, c.form.SingularKey, attribute, class, value, rows)
		}
	default:
		return false
	}
	return true
}

func (c *pageCompiler) startForm(out *strings.Builder, w, expr string) bool {
	if c.form != nil || c.locale != nil {
		return false
	}
	argsText, block, ok := strings.Cut(expr, " do |")
	if !ok || !strings.HasSuffix(block, "|") {
		return false
	}
	if strings.HasPrefix(argsText, "form_with(") && strings.HasSuffix(argsText, ")") {
		argsText = argsText[len("form_with(") : len(argsText)-1]
	} else if strings.HasPrefix(argsText, "form_with ") {
		argsText = strings.TrimPrefix(argsText, "form_with ")
	} else {
		return false
	}
	opts, ok := options(splitRubyArgs(argsText), "model", "class")
	class, valid := stringOption(opts, "class")
	model := opts["model"]
	if !ok || !valid {
		return false
	}
	record := model
	if strings.HasPrefix(model, "[") && strings.HasSuffix(model, "]") {
		parts := splitRubyArgs(model[1 : len(model)-1])
		if len(parts) != 2 {
			return false
		}
		record = parts[1]
	}
	b, ok := c.resolve(record)
	href, pathOK := c.routeExpr(model)
	if !ok || b.collection || !b.model.NativeForm || !pathOK || (!b.fresh && b.goExpr == "") {
		return false
	}
	c.form, c.formName, c.formRecord, c.formRecordName = b.model, strings.TrimSuffix(block, "|"), b, record
	method := "patch"
	if b.fresh {
		method = "post"
	}
	fmt.Fprintf(out, "view.RailsModelFormStart(%s, %s, %q, %q, tokens.Form(%s, %q))\n", w, href, class, method, href, method)
	return true
}

// skipEmptyErrors skips a known-false GET form validation branch. Reject
// alternate branches or unrecognized block structures.
func findBlockEnd(nodes []ERBNode, start int, rejectAlternates bool) (int, bool) {
	depth := 1
	for i := start + 1; i < len(nodes); i++ {
		node := nodes[i]
		if node.Kind != ERBStmt && node.Kind != ERBExpr {
			continue
		}
		switch {
		case node.Text == "end":
			depth--
			if depth == 0 {
				return i, true
			}
		case strings.HasPrefix(node.Text, "if "), strings.HasPrefix(node.Text, "unless "), strings.Contains(node.Text, " do |"), strings.HasSuffix(node.Text, " do"):
			depth++
		case node.Text == "else" || strings.HasPrefix(node.Text, "elsif "):
			if rejectAlternates && depth == 1 {
				return 0, false
			}
		default:
			if rejectAlternates && node.Kind == ERBStmt {
				return 0, false
			}
		}
	}
	return 0, false
}

func (c *pageCompiler) collectionCondition(expr string) (string, bool) {
	for _, method := range []string{".any?", ".empty?", ".present?", ".none?"} {
		if !strings.HasSuffix(expr, method) {
			continue
		}
		b, ok := c.resolve(strings.TrimSuffix(expr, method))
		if !ok || !b.collection {
			return "", false
		}
		count := b.countExpr
		if count == "" {
			count = "len(" + b.goExpr + ")"
		}
		if method == ".any?" || method == ".present?" {
			return count + " != 0", true
		}
		return count + " == 0", true
	}
	return "", false
}

// compileNodes lowers the supported Rails view idioms directly to writes and
// typed loops. A single unsupported expression prevents native registration.
func (c *pageCompiler) compileNodes(out *strings.Builder, w string, nodes []ERBNode, depth int) (ok bool) {
	var current string
	defer func() {
		if !ok && c.failure == "" {
			c.failure = current
		}
	}()
	if depth > 20 {
		return false
	}
	var blocks []string
	for i := 0; i < len(nodes); i++ {
		node := nodes[i]
		current = node.Text
		switch node.Kind {
		case ERBText:
			fmt.Fprintf(out, "%s.WriteString(%q)\n", w, node.Text)
		case ERBExpr:
			if strings.HasPrefix(node.Text, "form_with ") || strings.HasPrefix(node.Text, "form_with(") {
				if !c.startForm(out, w, node.Text) {
					return false
				}
				blocks = append(blocks, "form")
			} else if !c.expression(out, w, node.Text) {
				return false
			}
		case ERBStmt:
			stmt := node.Text
			switch {
			case strings.HasPrefix(stmt, "content_for :title,"):
				title, ok := literal(strings.TrimSpace(strings.TrimPrefix(stmt, "content_for :title,")))
				if !ok {
					return false
				}
				fmt.Fprintf(out, "title = %q\n", title)
			case stmt == "turbo_exempts_page_from_cache":
				out.WriteString("head.WriteString(`<meta name=\"turbo-cache-control\" content=\"no-cache\">`)\n")
			case stmt == "content_for :head do":
				blocks = append(blocks, "head:"+w)
				c.serial++
				w = fmt.Sprintf("headSlot%d", c.serial)
				fmt.Fprintf(out, "%s := view.AcquireBuffer(); defer view.ReleaseBuffer(%s)\n", w, w)
			case strings.HasPrefix(stmt, "content_for :") && strings.HasSuffix(stmt, " do"):
				slotName := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(stmt, "content_for :"), " do"))
				if !queryParameterName(slotName) {
					return false
				}
				blocks = append(blocks, "slot:"+slotName+":"+w)
				c.serial++
				w = fmt.Sprintf("cfSlot%d", c.serial)
				fmt.Fprintf(out, "%s := view.AcquireBuffer(); defer view.ReleaseBuffer(%s)\n", w, w)
			case strings.HasPrefix(stmt, "if ") && c.emptyErrors(strings.TrimPrefix(stmt, "if ")):
				end, ok := findBlockEnd(nodes, i, true)
				if !ok {
					return false
				}
				i = end
			case stmt == "if notice.present?":
				out.WriteString("if false {\n")
				blocks = append(blocks, "if")
			case strings.HasPrefix(stmt, "if "), strings.HasPrefix(stmt, "unless "):
				prefix, condition, _ := strings.Cut(stmt, " ")
				lowered, ok := c.collectionCondition(condition)
				if !ok {
					return false
				}
				if prefix == "unless" {
					lowered = "!(" + lowered + ")"
				}
				fmt.Fprintf(out, "if %s {\n", lowered)
				blocks = append(blocks, "if")
			case strings.HasPrefix(stmt, "elsif "):
				if len(blocks) == 0 || blocks[len(blocks)-1] != "if" {
					return false
				}
				lowered, ok := c.collectionCondition(strings.TrimPrefix(stmt, "elsif "))
				if !ok {
					return false
				}
				fmt.Fprintf(out, "} else if %s {\n", lowered)
			case strings.Contains(stmt, ".each do |"):
				source, local, _ := strings.Cut(stmt, ".each do |")
				if !strings.HasSuffix(local, "|") {
					return false
				}
				local = strings.TrimSuffix(local, "|")
				b, ok := c.resolve(source)
				if !ok || !b.collection || local == "" || strings.ContainsAny(local, " ,|") {
					return false
				}
				end, ok := findBlockEnd(nodes, i, false)
				if !ok {
					return false
				}
				if b.associationKey != "" {
					c.fullAssociations[b.associationKey] = true
				}
				c.serial++
				item := fmt.Sprintf("record%d", c.serial)
				old, existed := c.vars[local]
				c.vars[local] = binding{model: b.model, goExpr: item, related: b.related}
				fmt.Fprintf(out, "for _, %s := range %s { _ = %s\n", item, b.goExpr, item)
				c.loopDepth++
				ok = c.compileNodes(out, w, nodes[i+1:end], depth+1)
				c.loopDepth--
				if existed {
					c.vars[local] = old
				} else {
					delete(c.vars, local)
				}
				if !ok {
					return false
				}
				out.WriteString("}\n")
				i = end
			case stmt == "else":
				if len(blocks) == 0 || blocks[len(blocks)-1] != "if" {
					return false
				}
				out.WriteString("} else {\n")
			case strings.HasPrefix(stmt, "cache ") && strings.HasSuffix(stmt, " do"):
				end, ok := findBlockEnd(nodes, i, false)
				if !ok {
					return false
				}
				keyExpr, ttlExpr, ok := c.parseCacheBlock(strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(stmt, "cache "), " do")))
				if !ok {
					return false
				}
				islandsBefore := len(c.islands)
				var inner strings.Builder
				c.cacheDepth++
				compiledOK := c.compileNodes(&inner, w, nodes[i+1:end], depth+1)
				c.cacheDepth--
				if !compiledOK {
					return false
				}
				if len(c.islands) > islandsBefore {
					fmt.Fprintf(out, "if err := view.RenderCachedErr(%s, %s, %s, func(%s *bytes.Buffer) error {\n%sreturn nil\n}); err != nil {\nreturn err\n}\n", w, keyExpr, ttlExpr, w, inner.String())
				} else {
					fmt.Fprintf(out, "view.RenderCached(%s, %s, %s, func(%s *bytes.Buffer) {\n%s})\n", w, keyExpr, ttlExpr, w, inner.String())
				}
				i = end
			case stmt == "end":
				if len(blocks) == 0 {
					return false
				}
				block := blocks[len(blocks)-1]
				blocks = blocks[:len(blocks)-1]
				switch {
				case block == "if":
					out.WriteString("}\n")
				case block == "form":
					fmt.Fprintf(out, "%s.WriteString(\"</form>\")\n", w)
					c.form, c.formName = nil, ""
				case strings.HasPrefix(block, "head:"):
					fmt.Fprintf(out, "head.Write(%s.Bytes())\n", w)
					w = strings.TrimPrefix(block, "head:")
				case strings.HasPrefix(block, "slot:"):
					rest := strings.TrimPrefix(block, "slot:")
					_, prevW, _ := strings.Cut(rest, ":")
					fmt.Fprintf(out, "_ = %s\n", w)
					w = prevW
				}
			default:
				return false
			}
		default:
			return false
		}
	}
	return len(blocks) == 0
}

func parseCacheDuration(expr string) (string, bool) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return "", false
	}
	if n, err := strconv.ParseInt(expr, 10, 64); err == nil && n > 0 {
		return strconv.FormatInt(n, 10) + " * time.Second", true
	}
	numStr, unit, ok := strings.Cut(expr, ".")
	if !ok {
		return "", false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(numStr), 10, 64)
	if err != nil || n <= 0 {
		return "", false
	}
	switch strings.TrimSpace(unit) {
	case "second", "seconds":
		return strconv.FormatInt(n, 10) + " * time.Second", true
	case "minute", "minutes":
		return strconv.FormatInt(n, 10) + " * time.Minute", true
	case "hour", "hours":
		return strconv.FormatInt(n, 10) + " * time.Hour", true
	case "day", "days":
		return strconv.FormatInt(n*24, 10) + " * time.Hour", true
	default:
		return "", false
	}
}

func (c *pageCompiler) parseCacheBlock(expr string) (string, string, bool) {
	args := splitRubyArgs(expr)
	if len(args) == 0 || len(args) > 2 {
		return "", "", false
	}
	ttlExpr := "0"
	if len(args) == 2 {
		k, v, ok := strings.Cut(args[1], ":")
		if !ok || strings.TrimSpace(k) != "expires_in" {
			return "", "", false
		}
		ttl, ok := parseCacheDuration(v)
		if !ok {
			return "", "", false
		}
		ttlExpr = ttl
	}
	keyExpr, ok := c.cacheKeyExpr(args[0])
	if !ok {
		return "", "", false
	}
	return keyExpr, ttlExpr, true
}

func (c *pageCompiler) cacheKeyExpr(expr string) (string, bool) {
	if expr == "" {
		return "", false
	}
	var rawParts []string
	if strings.HasPrefix(expr, "[") && strings.HasSuffix(expr, "]") {
		rawParts = splitRubyArgs(expr[1 : len(expr)-1])
		if len(rawParts) == 0 {
			return "", false
		}
	} else {
		rawParts = splitRubyArgs(expr)
		if len(rawParts) != 1 {
			return "", false
		}
	}
	goParts := []string{strconv.Quote(c.directory)}
	if c.locale != nil {
		goParts = append(goParts, `"loc:" + strconv.Itoa(localeIndex)`)
	}
	for _, part := range rawParts {
		part = strings.TrimSpace(part)
		if strings.Contains(part, ":") && !strings.HasPrefix(part, "\"") && !strings.HasPrefix(part, "'") {
			// Reject keyword options such as expires_in:, if:, unless:, skip_digest:.
			return "", false
		}
		if s, ok := literal(part); ok {
			goParts = append(goParts, strconv.Quote(s))
			continue
		}
		if b, ok := c.resolve(part); ok && !b.collection && !b.fresh && b.model != nil && b.goExpr != "" {
			idExpr := c.recordID(b)
			if idExpr == "" {
				return "", false
			}
			goParts = append(goParts, strconv.Quote(b.model.RouteKey), "strconv.FormatInt("+idExpr+", 10)")
			if updated := columnByName(b.model, "updated_at"); updated != nil {
				if !nativeScalarColumns([]snapshot.Column{*updated}) || snapshot.GoType(updated.Type, updated.Nullable) != "time.Time" {
					return "", false
				}
				c.useField(b.model, "updated_at")
				goParts = append(goParts, "strconv.FormatInt("+b.goExpr+".UpdatedAt.UTC().UnixNano(), 10)")
			}
			continue
		}
		if v, ok := c.value(part); ok {
			goParts = append(goParts, v)
			continue
		}
		return "", false
	}
	return "view.CacheKey(" + strings.Join(goParts, ", ") + ")", true
}
