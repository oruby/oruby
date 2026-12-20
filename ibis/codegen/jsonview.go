package codegen

import (
	"fmt"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
)

// compileJSONView recognizes Jbuilder's conventional typed collection and
// record projections. It uses actual model columns and preserves key order.
func (c *pageCompiler) compileJSONView(plan *queryPlan, route snapshot.Route) (string, bool) {
	if !c.snap.App.NativeJSON || !plan.readsDB() {
		return "", false
	}
	src, ok := c.view(route.Controller + "/" + route.Action + ".json.jbuilder")
	if !ok {
		return "", false
	}
	expr := strings.TrimSpace(src)
	var partial, local, record string
	collection := plan.Param == ""
	if collection {
		if !strings.HasPrefix(expr, "json.array! ") {
			return "", false
		}
		args := splitRubyArgs(strings.TrimPrefix(expr, "json.array! "))
		if len(args) != 3 || args[0] != plan.Assign {
			return "", false
		}
		opts, ok := options(args[1:], "partial", "as")
		if !ok {
			return "", false
		}
		partial, ok = literal(opts["partial"])
		if !ok || !strings.HasPrefix(opts["as"], ":") {
			return "", false
		}
		local = strings.TrimPrefix(opts["as"], ":")
		record = "record"
	} else {
		if !strings.HasPrefix(expr, "json.partial! ") {
			return "", false
		}
		args := splitRubyArgs(strings.TrimPrefix(expr, "json.partial! "))
		if len(args) != 2 {
			return "", false
		}
		partial, ok = literal(args[0])
		if !ok {
			return "", false
		}
		key, value, found := strings.Cut(args[1], ":")
		if !found || strings.TrimSpace(value) != plan.Assign {
			return "", false
		}
		local = key
		record = "records[0]"
	}
	if strings.ContainsAny(partial, ".\\") || strings.HasPrefix(partial, "/") || !strings.Contains(partial, "/") || local == "" {
		return "", false
	}
	dir, base, _ := strings.Cut(partial, "/")
	if strings.Contains(base, "/") {
		return "", false
	}
	src, ok = c.view(dir + "/_" + base + ".json.jbuilder")
	if !ok {
		return "", false
	}
	var out strings.Builder
	if collection {
		out.WriteString("w.WriteByte('[')\nfor i, record := range records { if i != 0 { w.WriteByte(',') }\n")
	}
	out.WriteString("w.WriteByte('{')\n")
	fields := map[string]bool{}
	writeKey := func(name string) bool {
		if fields[name] {
			return false
		}
		if len(fields) != 0 {
			out.WriteString("w.WriteByte(',')\n")
		}
		fields[name] = true
		fmt.Fprintf(&out, "view.WriteJSONString(w, %q, %t); w.WriteByte(':')\n", name, c.snap.App.JSONEscapeJSSeparators)
		return true
	}
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "json.extract! "):
			args := splitRubyArgs(strings.TrimPrefix(line, "json.extract! "))
			if len(args) < 2 || args[0] != local {
				return "", false
			}
			for _, arg := range args[1:] {
				if !strings.HasPrefix(arg, ":") {
					return "", false
				}
				col := columnByName(plan.Model, strings.TrimPrefix(arg, ":"))
				if col == nil || !writeKey(col.Name) {
					return "", false
				}
				if !c.jsonColumn(&out, plan.Model, *col, record) {
					return "", false
				}
			}
		case strings.HasPrefix(line, "json.url "):
			helper, args, ok := strings.Cut(strings.TrimPrefix(line, "json.url "), "_url(")
			if !ok || !strings.HasSuffix(args, ")") {
				return "", false
			}
			arguments := splitRubyArgs(strings.TrimSuffix(args, ")"))
			if len(arguments) != 2 || arguments[0] != local || arguments[1] != "format: :json" {
				return "", false
			}
			id := c.recordID(binding{model: plan.Model, goExpr: record})
			rhs, ok := c.route(helper, []string{id})
			if !ok || !writeKey("url") {
				return "", false
			}
			fmt.Fprintf(&out, "view.WriteJSONString(w, baseURL + (%s) + %q, %t)\n", rhs, ".json", c.snap.App.JSONEscapeJSSeparators)
		default:
			return "", false
		}
	}
	if len(fields) == 0 {
		return "", false
	}
	out.WriteString("w.WriteByte('}')\n")
	if collection {
		out.WriteString("}\nw.WriteByte(']')\n")
	}
	// Safe includes can be discarded because the JSON projection only reads
	// scalar attributes. The query compiler already checked the associations.
	plan.Associations = nil
	c.useField(plan.Model, plan.Model.PrimaryKey)
	if plan.Distinct {
		c.useField(plan.Model, plan.Model.PrimaryKey)
		for _, order := range plan.Orders {
			c.useField(plan.Model, order.Column)
		}
	}
	plan.Columns = selectedColumns(plan.Model, c.fields[plan.Model.Name])
	return out.String(), true
}

func (c *pageCompiler) jsonColumn(out *strings.Builder, model *snapshot.Model, col snapshot.Column, record string) bool {
	read := record + "." + goIdent(col.Name)
	value := read
	if col.Nullable {
		fmt.Fprintf(out, "if !%s.Valid { w.WriteString(\"null\") } else {\n", read)
	}
	switch snapshot.GoType(col.Type, false) {
	case "string":
		if !nativeScalarColumns([]snapshot.Column{col}) {
			return false
		}
		if col.Nullable {
			value += ".String"
		}
		fmt.Fprintf(out, "view.WriteJSONString(w, %s, %t)\n", value, c.snap.App.JSONEscapeJSSeparators)
	case "int64":
		if !nativeScalarColumns([]snapshot.Column{col}) {
			return false
		}
		if col.Nullable {
			value += ".Int64"
		}
		fmt.Fprintf(out, "w.WriteString(strconv.FormatInt(%s, 10))\n", value)
	case "time.Time":
		if c.snap.App.TimeZone != "UTC" || col.Type != "datetime" || col.ValueType != "ActiveRecord::AttributeMethods::TimeZoneConversion::TimeZoneConverter" {
			return false
		}
		if col.Nullable {
			value += ".Time"
		}
		fmt.Fprintf(out, "view.WriteJSONTime(w, %s)\n", value)
	default:
		return false
	}
	if col.Nullable {
		out.WriteString("}\n")
	}
	c.useField(model, col.Name)
	return true
}
