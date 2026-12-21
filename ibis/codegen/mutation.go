package codegen

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type mutationPlan struct {
	Kind         string // "create", "update", "destroy"
	Model        *snapshot.Model
	ParamKey     string
	Columns      []string
	RedirectBase string
	HasCreatedAt bool
	HasUpdatedAt bool
	IDParam      string
}

func modelForController(snap *snapshot.Snapshot, controllerPath string) *snapshot.Model {
	for i := range snap.Models {
		if snap.Models[i].RouteKey == controllerPath {
			return &snap.Models[i]
		}
	}
	return nil
}

func extractPermittedColumns(vm *pure.MrbState, controller *snapshot.Controller, action snapshot.Method, model *snapshot.Model) []string {
	if vm == nil || model == nil {
		return nil
	}
	methods := []snapshot.Method{action}
	for _, m := range controller.Methods {
		if strings.HasSuffix(m.Name, "_params") {
			methods = append(methods, m)
		}
	}
	seen := map[string]bool{}
	var cols []string
	for _, m := range methods {
		d := readMethod(vm, m)
		if d == nil {
			continue
		}
		for _, op := range d.ops {
			if op.Op != pure.OpLOADSYM {
				continue
			}
			sym := d.symbol(op.B)
			if sym == "" || sym == model.PrimaryKey || sym == "created_at" || sym == "updated_at" || seen[sym] {
				continue
			}
			col := columnByName(model, sym)
			if col == nil {
				continue
			}
			gt := snapshot.GoType(col.Type, col.Nullable)
			if gt == "string" || gt == "sql.NullString" {
				seen[sym] = true
				cols = append(cols, sym)
			}
		}
	}
	return cols
}

func compileMutationRoute(vm *pure.MrbState, snap *snapshot.Snapshot, r snapshot.Route, serial int) (*compiledPage, string) {
	verb := strings.ToUpper(r.Verb)
	var kind string
	switch verb {
	case "POST":
		if r.Action != "create" {
			return nil, "unsupported POST action"
		}
		kind = "create"
	case "PATCH", "PUT":
		if r.Action != "update" {
			return nil, "unsupported PATCH/PUT action"
		}
		kind = "update"
	case "DELETE":
		if r.Action != "destroy" {
			return nil, "unsupported DELETE action"
		}
		kind = "destroy"
	default:
		return nil, "unsupported HTTP verb"
	}
	if r.DynamicConstraint || r.Endpoint != "ActionDispatch::Routing::RouteSet::Dispatcher" {
		return nil, "unsupported route endpoint or constraint"
	}
	constraints, reason := validateRouteConstraints(r)
	if reason != "" {
		return nil, reason
	}
	var controller *snapshot.Controller
	for i := range snap.Controllers {
		if snap.Controllers[i].Path == r.Controller {
			controller = &snap.Controllers[i]
			break
		}
	}
	if controller == nil {
		return nil, "controller missing"
	}
	var model = modelForController(snap, r.Controller)
	if model == nil || !model.NativeWrite || !model.NativeForm {
		return nil, "model does not support native writes"
	}
	for _, cb := range controller.Callbacks {
		if (len(cb.Only) != 0 && !containsString(cb.Only, r.Action)) || containsString(cb.Except, r.Action) {
			continue
		}
		if supportedFrameworkCallback(cb) {
			continue
		}
		if (kind == "update" || kind == "destroy") && cb.Kind == "before" && cb.Method != nil {
			if p := lowerQuery(vm, snap, *cb.Method); p != nil && p.Model == model && p.Param == "id" {
				continue
			}
		}
		return nil, "unsupported mutation callback: " + cb.Kind + " " + cb.Filter
	}
	var action snapshot.Method
	for _, m := range controller.Actions {
		if m.Name == r.Action {
			action = m
			break
		}
	}
	if model.Adapter != "sqlite3" && model.Adapter != "postgresql" {
		return nil, "unsupported mutation database adapter"
	}
	pk := columnByName(model, model.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" {
		return nil, "unsupported primary key for native mutation"
	}
	pattern := strings.TrimSuffix(r.Pattern, "(.:format)")
	if strings.ContainsAny(pattern, "*()") {
		return nil, "unsupported mutation route pattern"
	}
	idParam := ""
	if kind == "update" || kind == "destroy" {
		if len(r.RequiredParts) != 1 || r.RequiredParts[0] != "id" {
			return nil, "unsupported mutation route parameters"
		}
		idParam = "id"
	} else if len(r.RequiredParts) != 0 {
		return nil, "unsupported mutation route parameters"
	}

	var cols []string
	if kind == "create" || kind == "update" {
		cols = extractPermittedColumns(vm, controller, action, model)
		if len(cols) == 0 {
			return nil, "no permitted scalar columns found"
		}
		for _, v := range model.Validations {
			c := columnByName(model, v.Column)
			if c == nil || (snapshot.GoType(c.Type, c.Nullable) != "string" && snapshot.GoType(c.Type, c.Nullable) != "sql.NullString") {
				return nil, "unsupported validation column: " + v.Column
			}
			if kind == "create" && v.Kind == "presence" && !containsString(cols, v.Column) {
				return nil, "required validated column not permitted: " + v.Column
			}
		}
	}

	return &compiledPage{
		route:       r,
		plan:        &queryPlan{Model: model, Fresh: true},
		name:        fmt.Sprintf("ibisPage%d", serial),
		constraints: constraints,
		mutation: &mutationPlan{
			Kind:         kind,
			Model:        model,
			ParamKey:     model.SingularKey,
			Columns:      cols,
			RedirectBase: "/" + model.RouteKey,
			HasCreatedAt: columnByName(model, "created_at") != nil,
			HasUpdatedAt: columnByName(model, "updated_at") != nil,
			IDParam:      idParam,
		},
	}, ""
}

func emitMutationHandler(b *bytes.Buffer, page *compiledPage, adapter string, useHostPolicy bool) {
	m := page.mutation
	fmt.Fprintf(b, "rt.Handle(%q, %q, func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\n",
		strings.ToUpper(page.route.Verb), strings.TrimSuffix(page.route.Pattern, "(.:format)"))
	b.WriteString("started := time.Now()\n")
	if useHostPolicy {
		b.WriteString("if !hostPolicy.Allows(r) { return ibishttp.ErrFallback }\n")
		b.WriteString("form, csrfToken, ok := ibishttp.ParseMutationForm(r, nil)\nif !ok { return ibishttp.ErrFallback }\n")
	} else {
		b.WriteString("form, csrfToken, ok := ibishttp.ParseMutationForm(r, hosts)\nif !ok { return ibishttp.ErrFallback }\n")
	}
	b.WriteString("_, tokens, err := codec.CompiledPageSession(r)\nif err != nil || !tokens.VerifyCSRF(csrfToken, r.URL.Path, r.Method) { return ibishttp.ErrFallback }\n")

	if m.IDParam != "" {
		fmt.Fprintf(b, "id, err := strconv.ParseInt(params.Get(%q), 10, 64)\nif err != nil || id <= 0 { return ibishttp.ErrFallback }\n", m.IDParam)
	}

	if m.Kind == "destroy" {
		if adapter == "postgresql" {
			fmt.Fprintf(b, "n, err := db.Exec(r.Context(), %q, id)\n",
				fmt.Sprintf("DELETE FROM %s WHERE %s = $1", m.Model.TableName, m.Model.PrimaryKey))
		} else {
			fmt.Fprintf(b, "res, err := rwDB.ExecContext(r.Context(), %q, id)\nif err != nil { return ibishttp.ErrFallback }\nn, err := res.RowsAffected()\n",
				fmt.Sprintf("DELETE FROM %s WHERE %s = ?", m.Model.TableName, m.Model.PrimaryKey))
		}
		b.WriteString("if err != nil || n != 1 { return ibishttp.ErrFallback }\n")
		b.WriteString("view.DefaultFragmentCache.Clear()\n")
		b.WriteString("ibishttp.InvalidateAllAuthHTMLCaches()\n")
		b.WriteString("if bridge != nil { bridge.InvalidateAbilityCache() }\n")
		fmt.Fprintf(b, "ibishttp.WriteMutationRedirect(w, r, %q, http.StatusSeeOther, started)\nreturn nil\n}", m.RedirectBase)
	} else {
		for _, col := range m.Columns {
			formKey := m.ParamKey + "[" + col + "]"
			varName := "val" + goIdent(col)
			fmt.Fprintf(b, "%s := form.Get(%q)\n", varName, formKey)
			presence, minLen, maxLen := false, 0, 0
			var allow []string
			for _, v := range m.Model.Validations {
				if v.Column != col {
					continue
				}
				switch v.Kind {
				case "presence":
					presence = true
				case "length":
					if v.Min > minLen {
						minLen = v.Min
					}
					if v.Max > 0 && (maxLen == 0 || v.Max < maxLen) {
						maxLen = v.Max
					}
				case "inclusion":
					allow = v.In
				}
			}
			if presence || minLen > 0 || maxLen > 0 || len(allow) > 0 {
				fmt.Fprintf(b, "if !ibishttp.ValidateString(%s, %t, %d, %d, %#v) { return ibishttp.ErrFallback }\n",
					varName, presence, minLen, maxLen, allow)
			}
		}

		placeholder := func(idx int) string {
			if adapter == "postgresql" {
				return "$" + strconv.Itoa(idx)
			}
			return "?"
		}

		if m.Kind == "create" {
			var colNames, phs, args []string
			idx := 1
			for _, col := range m.Columns {
				colNames = append(colNames, col)
				phs = append(phs, placeholder(idx))
				args = append(args, "val"+goIdent(col))
				idx++
			}
			if m.HasCreatedAt || m.HasUpdatedAt {
				b.WriteString("now := time.Now().UTC()\n")
			}
			if m.HasCreatedAt {
				colNames = append(colNames, "created_at")
				phs = append(phs, placeholder(idx))
				args = append(args, "now")
				idx++
			}
			if m.HasUpdatedAt {
				colNames = append(colNames, "updated_at")
				phs = append(phs, placeholder(idx))
				args = append(args, "now")
			}
			if adapter == "postgresql" {
				sqlStmt := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) RETURNING %s",
					m.Model.TableName, strings.Join(colNames, ", "), strings.Join(phs, ", "), m.Model.PrimaryKey)
				fmt.Fprintf(b, "var newID int64\nif err := db.QueryRow(r.Context(), %q, %s).Scan(&newID); err != nil { return ibishttp.ErrFallback }\n",
					sqlStmt, strings.Join(args, ", "))
			} else {
				sqlStmt := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
					m.Model.TableName, strings.Join(colNames, ", "), strings.Join(phs, ", "))
				fmt.Fprintf(b, "res, err := rwDB.ExecContext(r.Context(), %q, %s)\nif err != nil { return ibishttp.ErrFallback }\nnewID, err := res.LastInsertId()\nif err != nil || newID <= 0 { return ibishttp.ErrFallback }\n",
					sqlStmt, strings.Join(args, ", "))
			}
			b.WriteString("view.DefaultFragmentCache.Clear()\n")
			b.WriteString("ibishttp.InvalidateAllAuthHTMLCaches()\n")
			b.WriteString("if bridge != nil { bridge.InvalidateAbilityCache() }\n")
			fmt.Fprintf(b, "ibishttp.WriteMutationRedirect(w, r, %q + \"/\" + strconv.FormatInt(newID, 10), http.StatusSeeOther, started)\nreturn nil\n}", m.RedirectBase)
		} else {
			var sets, args []string
			idx := 1
			for _, col := range m.Columns {
				sets = append(sets, col+" = "+placeholder(idx))
				args = append(args, "val"+goIdent(col))
				idx++
			}
			if m.HasUpdatedAt {
				b.WriteString("now := time.Now().UTC()\n")
				sets = append(sets, "updated_at = "+placeholder(idx))
				args = append(args, "now")
				idx++
			}
			args = append(args, "id")
			sqlStmt := fmt.Sprintf("UPDATE %s SET %s WHERE %s = %s",
				m.Model.TableName, strings.Join(sets, ", "), m.Model.PrimaryKey, placeholder(idx))
			if adapter == "postgresql" {
				fmt.Fprintf(b, "n, err := db.Exec(r.Context(), %q, %s)\n", sqlStmt, strings.Join(args, ", "))
			} else {
				fmt.Fprintf(b, "res, err := rwDB.ExecContext(r.Context(), %q, %s)\nif err != nil { return ibishttp.ErrFallback }\nn, err := res.RowsAffected()\n",
					sqlStmt, strings.Join(args, ", "))
			}
			b.WriteString("if err != nil || n != 1 { return ibishttp.ErrFallback }\n")
			b.WriteString("view.DefaultFragmentCache.Clear()\n")
			b.WriteString("ibishttp.InvalidateAllAuthHTMLCaches()\n")
			b.WriteString("if bridge != nil { bridge.InvalidateAbilityCache() }\n")
			fmt.Fprintf(b, "ibishttp.WriteMutationRedirect(w, r, %q + \"/\" + strconv.FormatInt(id, 10), http.StatusSeeOther, started)\nreturn nil\n}", m.RedirectBase)
		}
	}

	if m.IDParam != "" {
		emitSingleConstraint(b, m.IDParam, "int64", page.constraints[m.IDParam])
	}
	b.WriteString(")\n")
}
