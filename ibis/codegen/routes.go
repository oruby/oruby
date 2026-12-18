package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type compiledPage struct {
	route       snapshot.Route
	plan        *queryPlan
	name        string
	body        string
	allowModern bool
	json        bool
}

func supportedFrameworkCallback(cb snapshot.Callback) bool {
	for _, suffix := range []string{
		"/action_controller/metal/request_forgery_protection.rb",
		"/action_text/engine.rb",
		"/turbo/request_id_tracking.rb",
		"/action_controller/metal/allow_browser.rb",
		"/importmap/engine.rb",
		"/propshaft/railtie.rb",
	} {
		if strings.Contains(cb.Source, "/gems/") && strings.HasSuffix(cb.Source, suffix) {
			return !cb.Conditional
		}
	}
	return false
}

func supportedMiddleware(snap *snapshot.Snapshot) bool {
	if len(snap.Middleware) == 0 {
		return false
	}
	allowed := []string{
		"ActionDispatch::HostAuthorization", "Rack::Sendfile", "ActionDispatch::Static", "Propshaft::Server",
		"ActionDispatch::Executor", "ActionDispatch::ServerTiming", "ActiveSupport::Cache::Strategy::LocalCache",
		"Rack::Runtime", "Rack::MethodOverride", "ActionDispatch::RequestId", "ActionDispatch::RemoteIp",
		"Propshaft::QuietAssets", "Rails::Rack::SilenceRequest", "Rails::Rack::Logger", "ActionDispatch::ShowExceptions",
		"ActionDispatch::DebugExceptions", "ActionDispatch::ActionableExceptions", "ActionDispatch::Callbacks",
		"ActiveRecord::Migration::CheckPending", "ActionDispatch::Cookies", "ActionDispatch::Session::CookieStore",
		"ActionDispatch::Flash", "ActionDispatch::ContentSecurityPolicy::Middleware", "Rack::Head", "Rack::ConditionalGet", "Rack::ETag", "Rack::TempfileReaper",
	}
	for _, middleware := range snap.Middleware {
		if !containsString(allowed, middleware) {
			return false
		}
	}
	for _, required := range []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"} {
		if !containsString(snap.Middleware, required) {
			return false
		}
	}
	return true
}

var stylesheetHref = regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)"`)

func stylesheetPreloads(snap *snapshot.Snapshot) string {
	asset := snap.Assets.StaticHelpers[`stylesheet_link_tag :app, "data-turbo-track": "reload"`]
	var links []string
	for _, match := range stylesheetHref.FindAllStringSubmatch(asset, -1) {
		href := html.UnescapeString(match[1])
		if strings.ContainsAny(href, "<>\r\n") {
			continue
		}
		links = append(links, "<"+href+">; rel=preload; as=style; nopush")
	}
	return strings.Join(links, ",")
}

func compilePage(vm *pure.MrbState, snap *snapshot.Snapshot, r snapshot.Route, serial int, jsonFormat bool) (*compiledPage, string) {
	if r.Verb != "GET" || r.DynamicConstraint || len(r.Constraints) != 0 || r.Endpoint != "ActionDispatch::Routing::RouteSet::Dispatcher" {
		return nil, "unsupported HTTP verb, route endpoint or constraint"
	}
	for key := range r.Requirements {
		if key != "controller" && key != "action" {
			return nil, "unsupported route requirement: " + key
		}
	}
	var controller *snapshot.Controller
	for i := range snap.Controllers {
		if snap.Controllers[i].Path == r.Controller {
			controller = &snap.Controllers[i]
			break
		}
	}
	if controller == nil || controller.Layout == "" || !controller.NativeView {
		return nil, "controller missing, dynamic layout or overridden rendering method"
	}
	var action snapshot.Method
	for _, method := range controller.Actions {
		if method.Name == r.Action {
			action = method
			break
		}
	}
	plan := lowerQuery(vm, snap, action)
	var hasBrowserPolicy, unknownBrowserPolicy bool
	for _, cb := range controller.Callbacks {
		if cb.DynamicCondition {
			return nil, "callback has dynamic condition: " + cb.Filter
		}
		if (len(cb.Only) != 0 && !containsString(cb.Only, r.Action)) || containsString(cb.Except, r.Action) {
			continue
		}
		if supportedFrameworkCallback(cb) {
			if strings.HasSuffix(cb.Source, "/action_controller/metal/allow_browser.rb") {
				hasBrowserPolicy = true
				unknownBrowserPolicy = unknownBrowserPolicy || cb.BrowserPolicy != "modern"
			}
			continue
		}
		if plan == nil && emptyAction(vm, action) && cb.Kind == "before" && cb.Method != nil {
			plan = lowerQuery(vm, snap, *cb.Method)
			if plan != nil && plan.Param != "" {
				continue
			}
		}
		return nil, "unsupported callback: " + cb.Kind + " " + cb.Filter
	}
	if unknownBrowserPolicy {
		return nil, "unsupported browser policy"
	}
	if plan == nil {
		if !emptyAction(vm, action) {
			return nil, "unsupported action bytecode"
		}
		plan = &queryPlan{}
	}
	if plan.Model != nil && plan.Model.Adapter != "sqlite3" && plan.Model.Adapter != "postgresql" {
		return nil, "unsupported database adapter"
	}
	pattern := strings.TrimSuffix(r.Pattern, "(.:format)")
	if plan.Param != "" {
		if len(r.RequiredParts) != 1 || r.RequiredParts[0] != plan.Param || !containsString(strings.Split(pattern, "/"), ":"+plan.Param) {
			return nil, "unsupported primary-key route parameter"
		}
		pattern = strings.Replace(pattern, "/:"+plan.Param, "/id", 1)
	} else if len(r.RequiredParts) != 0 {
		return nil, "unsupported required route parameters"
	}
	if strings.ContainsAny(pattern, ":*()") {
		return nil, "unsupported route pattern"
	}
	compiler := &pageCompiler{snap: snap, vars: map[string]binding{}, active: map[string]bool{}, needed: map[string]*snapshot.Association{}, fullAssociations: map[string]bool{}, fields: map[string]map[string]bool{}}
	expr := "records"
	if plan.Param != "" {
		expr = "records[0]"
	}
	if plan.Model != nil {
		compiler.vars[plan.Assign] = binding{model: plan.Model, goExpr: expr, collection: plan.Param == "" && !plan.Fresh, fresh: plan.Fresh}
	}
	compiler.directory = r.Controller
	if jsonFormat {
		if !strings.HasSuffix(r.Pattern, "(.:format)") || !plan.readsDB() || !validQuery(snap, plan) {
			return nil, "unsupported JSON action or route"
		}
		code, ok := compiler.compileJSONView(plan, r)
		if !ok {
			return nil, "unsupported Jbuilder template or JSON configuration"
		}
		r.Pattern = strings.TrimSuffix(r.Pattern, "(.:format)") + ".json"
		return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: code, allowModern: hasBrowserPolicy, json: true}, ""
	}
	viewSource, ok := compiler.view(r.Controller + "/" + r.Action + ".html.erb")
	layoutSource, layoutOK := compiler.view("layouts/" + controller.Layout + ".html.erb")
	if !ok || !layoutOK {
		return nil, "missing conventional action template or layout"
	}
	viewNodes, err := ParseERB(viewSource)
	layoutNodes, layoutErr := ParseERB(layoutSource)
	if err != nil || layoutErr != nil {
		return nil, "invalid ERB"
	}
	var body strings.Builder
	body.WriteString("body := view.AcquireBuffer(); defer view.ReleaseBuffer(body)\nhead := view.AcquireBuffer(); defer view.ReleaseBuffer(head)\nvar title string\n_ = title\n")
	if !compiler.compileNodes(&body, "body", viewNodes, 0) {
		return nil, "unsupported ERB in action: " + compiler.failure
	}
	compiler.directory = "layouts"
	if !compiler.compileNodes(&body, "w", layoutNodes, 0) {
		return nil, "unsupported ERB in layout: " + compiler.failure
	}
	if !plan.readsDB() {
		if len(compiler.needed) != 0 {
			return nil, "association load without persisted record"
		}
		return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: body.String(), allowModern: hasBrowserPolicy && !unknownBrowserPolicy}, ""
	}
	for key, assoc := range compiler.needed {
		if key != plan.Model.Name+"."+assoc.Name {
			return nil, "unsupported nested association traversal"
		}
	}
	// Snapshot association order makes output reproducible.
	for i := range plan.Model.Associations {
		assoc := &plan.Model.Associations[i]
		key := plan.Model.Name + "." + assoc.Name
		if compiler.needed[key] != nil {
			use := plan.association(assoc)
			use.CountOnly = !compiler.fullAssociations[key]
		}
	}
	if !validQuery(snap, plan) {
		return nil, "unsupported primary or foreign key"
	}
	compiler.useField(plan.Model, plan.Model.PrimaryKey)
	plan.Columns = selectedColumns(plan.Model, compiler.fields[plan.Model.Name])
	if !nativeScalarColumns(plan.Columns) {
		return nil, "unsupported attribute type"
	}
	for i := range plan.Associations {
		use := &plan.Associations[i]
		if use.CountOnly {
			continue
		}
		target := modelByName(snap, use.ClassName)
		compiler.useField(target, target.PrimaryKey)
		compiler.useField(target, use.ForeignKey)
		use.Columns = selectedColumns(target, compiler.fields[target.Name])
		if !nativeScalarColumns(use.Columns) {
			return nil, "unsupported associated attribute type"
		}
	}

	return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: body.String(), allowModern: hasBrowserPolicy && !unknownBrowserPolicy}, ""
}

func nativeScalarColumns(columns []snapshot.Column) bool {
	for _, col := range columns {
		switch col.ValueType {
		case "ActiveRecord::ConnectionAdapters::SQLite3Adapter::SQLite3Integer", "ActiveModel::Type::Integer", "ActiveModel::Type::String", "ActiveRecord::Type::Text", "ActiveModel::Type::ImmutableString":
		default:
			return false
		}
	}
	return true
}

// earlierRouteOverlap conservatively preserves Journey's route precedence.
// The only native dynamic segment admitted by compilePage is a positive int64.
func earlierRouteOverlap(earlier, candidate snapshot.Route) bool {
	if earlier.Verb != "ANY" && !containsString(strings.Split(earlier.Verb, "|"), "GET") {
		return false
	}
	parts := func(pattern string) []string {
		pattern = strings.TrimSuffix(pattern, "(.:format)")
		if pattern == "/" {
			return nil
		}
		return strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	}
	a, b := parts(earlier.Pattern), parts(candidate.Pattern)
	for i := 0; i < min(len(a), len(b)); i++ {
		if strings.ContainsAny(a[i], "*()") {
			return true
		}
		if strings.HasPrefix(a[i], ":") {
			continue
		}
		if strings.HasPrefix(b[i], ":") {
			id, err := strconv.ParseInt(strings.TrimSuffix(a[i], ".json"), 10, 64)
			if err != nil || id <= 0 {
				return false
			}
		} else if a[i] != b[i] {
			return false
		}
	}
	if len(a) == len(b) {
		return true
	}
	if earlier.Controller == "" && len(a) < len(b) {
		return true
	} // mounted endpoint
	if len(a) > len(b) && strings.ContainsAny(a[len(b)], "*()") {
		return true
	}
	return false
}

func validQuery(snap *snapshot.Snapshot, plan *queryPlan) bool {
	pk := columnByName(plan.Model, plan.Model.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" {
		return false
	}
	for _, use := range plan.Associations {
		if use.Macro != "has_many" || use.Scoped || use.Polymorphic {
			return false
		}
		target := modelByName(snap, use.ClassName)
		if target == nil || !target.NativeRead || target.Adapter != plan.Model.Adapter {
			return false
		}
		fk := columnByName(target, use.ForeignKey)
		if fk == nil || snapshot.GoType(fk.Type, fk.Nullable) != "int64" || target.PrimaryKey == "" {
			return false
		}
	}
	return true
}

func quoteSQL(identifier string) string { return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"` }

func selectedColumns(model *snapshot.Model, fields map[string]bool) []snapshot.Column {
	var columns []snapshot.Column
	for _, col := range model.Columns {
		if fields[col.Name] {
			columns = append(columns, col)
		}
	}
	return columns
}

func selectSQL(model *snapshot.Model, selected []snapshot.Column, extra string) string {
	columns := make([]string, len(selected))
	for i, col := range selected {
		columns[i] = quoteSQL(col.Name)
	}
	return "SELECT " + strings.Join(columns, ", ") + extra + " FROM " + quoteSQL(model.TableName)
}

func scanArguments(columns []snapshot.Column, record string) string {
	args := make([]string, len(columns))
	for i, col := range columns {
		args[i] = "&" + record + "." + goIdent(col.Name)
	}
	return strings.Join(args, ", ")
}

func placeholder(adapter string, index int) string {
	if adapter == "postgresql" {
		return "$" + strconv.Itoa(index)
	}
	return "?"
}

func emitQuery(b *bytes.Buffer, snap *snapshot.Snapshot, page *compiledPage) {
	plan := page.plan
	model := plan.Model
	var extra, extraScan string
	for _, a := range plan.Associations {
		if !a.CountOnly {
			continue
		}
		target := modelByName(snap, a.ClassName)
		extra += ", (SELECT COUNT(*) FROM " + quoteSQL(target.TableName) + " AS ibis_child WHERE ibis_child." + quoteSQL(a.ForeignKey) + " = ibis_parent." + quoteSQL(model.PrimaryKey) + ")"
		extraScan += ", &record.ibisCount" + goIdent(a.Name)
	}
	query := selectSQL(model, plan.Columns, extra)
	if extra != "" {
		query += " AS ibis_parent"
	}
	argument := ""
	if plan.Param != "" {
		query += " WHERE " + quoteSQL(model.PrimaryKey) + " = " + placeholder(model.Adapter, 1)
		argument = ", id"
	} else {
		var conditions []string
		argCount := 0
		for _, filter := range plan.Filters {
			condition := quoteSQL(filter.Column)
			if filter.Value == nil {
				condition += " IS NULL"
			} else {
				argCount++
				condition += " = " + placeholder(model.Adapter, argCount)
				argument += fmt.Sprintf(", %#v", filter.Value)
			}
			conditions = append(conditions, condition)
		}
		if len(conditions) != 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}
		query += " ORDER BY " + quoteSQL(plan.OrderColumn)
		if plan.Descending {
			query += " DESC"
		} else {
			query += " ASC"
		}
		if plan.Limit != nil {
			query += " LIMIT " + strconv.FormatInt(*plan.Limit, 10)
		}
		if plan.Offset != nil {
			query += " OFFSET " + strconv.FormatInt(*plan.Offset, 10)
		}
	}
	fmt.Fprintf(b, "const %sSQL = %q\n", page.name, query)
	if plan.Param != "" {
		for i, use := range plan.Associations {
			if use.CountOnly {
				continue
			}
			target := modelByName(snap, use.ClassName)
			childQuery := selectSQL(target, use.Columns, "") + " WHERE " + quoteSQL(use.ForeignKey) + " = " + placeholder(model.Adapter, 1) + " ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
			fmt.Fprintf(b, "const %sChildrenSQL%d = %q\n", page.name, i, childQuery)
		}
	}

	if model.Adapter == "postgresql" {
		fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *ibisdb.Pool, id int64) ([]%s, error) {\n", page.name, modelType(model.Name))
		fmt.Fprintf(b, "rows, err := db.Query(ctx, %sSQL%s); if err != nil { return nil, err }; defer rows.Close()\n", page.name, argument)
	} else {
		fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *sql.DB, stmt *sql.Stmt, childrenStmts []*sql.Stmt, id int64) ([]%s, error) {\n", page.name, modelType(model.Name))
		fmt.Fprintf(b, "rows, err := stmt.QueryContext(ctx%s); if err != nil { return nil, err }; defer rows.Close()\n", argument)
	}
	fmt.Fprintf(b, "var records []%s\nfor rows.Next() { var record %s; if err := rows.Scan(%s%s); err != nil { return nil, err }; records = append(records, record) }; if err := rows.Err(); err != nil { return nil, err }; rows.Close()\n", modelType(model.Name), modelType(model.Name), scanArguments(plan.Columns, "record"), extraScan)
	for i, assoc := range plan.Associations {
		if assoc.CountOnly {
			continue
		}
		target := modelByName(snap, assoc.ClassName)
		if plan.Param != "" {
			var query string
			if model.Adapter == "postgresql" {
				query = fmt.Sprintf("db.Query(ctx, %sChildrenSQL%d, id)", page.name, i)
			} else {
				query = fmt.Sprintf("childrenStmts[%d].QueryContext(ctx, id)", i)
			}
			fmt.Fprintf(b, `if len(records) == 1 {
children, err := %s; if err != nil { return nil, err }; defer children.Close()
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { return nil, err }; records[0].%s = append(records[0].%s, child); records[0].ibisCount%s++ }; if err := children.Err(); err != nil { return nil, err }; children.Close()
}
`, query, modelType(target.Name), scanArguments(assoc.Columns, "child"), goIdent(assoc.Name), goIdent(assoc.Name), goIdent(assoc.Name))
		} else if model.Adapter == "postgresql" {
			q := selectSQL(target, assoc.Columns, "") + " WHERE " + quoteSQL(assoc.ForeignKey) + " = ANY($1) ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
			fmt.Fprintf(b, `if len(records) != 0 {
ids := make([]int64, len(records)); indexes := make(map[int64]int, len(records)); for i := range records { ids[i] = records[i].%s; indexes[records[i].%s] = i }
children, err := db.Query(ctx, %q, ids); if err != nil { return nil, err }; defer children.Close()
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { return nil, err }; if i, ok := indexes[child.%s]; ok { records[i].%s = append(records[i].%s, child); records[i].ibisCount%s++ } }; if err := children.Err(); err != nil { return nil, err }; children.Close()
}
`, goIdent(model.PrimaryKey), goIdent(model.PrimaryKey), q, modelType(target.Name), scanArguments(assoc.Columns, "child"), goIdent(assoc.ForeignKey), goIdent(assoc.Name), goIdent(assoc.Name), goIdent(assoc.Name))
		} else {
			q := selectSQL(target, assoc.Columns, "") + " WHERE " + quoteSQL(assoc.ForeignKey) + " IN ("
			trail := ") ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
			fmt.Fprintf(b, `if len(records) != 0 {
ids := make([]any, len(records)); indexes := make(map[int64]int, len(records)); for i := range records { ids[i] = records[i].%s; indexes[records[i].%s] = i }
for start := 0; start < len(ids); start += 500 {
end := min(start+500, len(ids)); children, err := db.QueryContext(ctx, %q + strings.Repeat("?,", end-start-1) + "?" + %q, ids[start:end]...); if err != nil { return nil, err }
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { children.Close(); return nil, err }; if i, ok := indexes[child.%s]; ok { records[i].%s = append(records[i].%s, child); records[i].ibisCount%s++ } }; err = children.Err(); children.Close(); if err != nil { return nil, err }
}
}
`, goIdent(model.PrimaryKey), goIdent(model.PrimaryKey), q, trail, modelType(target.Name), scanArguments(assoc.Columns, "child"), goIdent(assoc.ForeignKey), goIdent(assoc.Name), goIdent(assoc.Name), goIdent(assoc.Name))
		}
	}
	b.WriteString("return records, nil\n}\n")
}

// GenerateRoutes instantiates the supported controller and view idioms for
// this application. Any unsupported route is left with the embedded Rails
// bytecode. Native dispatch is opt-in during the initial compatibility phase.
func GenerateRoutes(snap *snapshot.Snapshot, pkg string) ([]byte, error) {
	return generateRoutes(snap, pkg, nil)
}

func unsupportedApplication(snap *snapshot.Snapshot) string {
	switch {
	case snap.App.Environment != "production":
		return "application environment is not production"
	case !snap.Security.NativeSession:
		return "unsupported Rails session configuration"
	case !snap.Security.TurboDefaultSigner:
		return "unsupported Turbo stream signer configuration"
	case !snap.Security.DefaultSecurityHeader:
		return "custom default security headers"
	case snap.Security.HostPatterns:
		return "dynamic host authorization patterns"
	case snap.Assets.StaticHelpers["csp_meta_tag"] != "":
		return "custom content security policy"
	case !supportedMiddleware(snap):
		return "unsupported middleware stack: " + strings.Join(snap.Middleware, ", ")
	}
	return ""
}

func generateRoutes(snap *snapshot.Snapshot, pkg string, report *CompilationReport) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by ibis-gen. DO NOT EDIT.\n\npackage %s\n\n", pkg)
	if reason := unsupportedApplication(snap); reason != "" {
		for _, route := range snap.Routes {
			report.add(route, reason)
		}
		b.WriteString("// No routes have been lowered: unsupported application configuration.\n")
		return format.Source(b.Bytes())
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	var pages []*compiledPage
	adapter := ""
	for i, route := range snap.Routes {
		if route.Verb != "GET" {
			report.add(route, "unsupported HTTP verb")
			continue
		}
		blocked := ""
		for _, earlier := range snap.Routes[:i] {
			if earlierRouteOverlap(earlier, route) {
				blocked = earlier.Verb + " " + earlier.Pattern
				break
			}
		}
		if blocked != "" {
			report.add(route, "earlier route may match: "+blocked)
			continue
		}
		hasJSON := false
		if strings.HasSuffix(route.Pattern, "(.:format)") {
			for _, v := range snap.Views {
				if v.Path == route.Controller+"/"+route.Action+".json.jbuilder" {
					hasJSON = true
					break
				}
			}
		}
		formats := []bool{false}
		if hasJSON {
			formats = append(formats, true)
		}
		for _, jsonFormat := range formats {
			decision := route
			if jsonFormat {
				decision.Pattern = strings.TrimSuffix(route.Pattern, "(.:format)") + ".json"
			}
			p, reason := compilePage(vm, snap, route, len(pages), jsonFormat)
			if p != nil && p.plan.readsDB() {
				if adapter == "" {
					adapter = p.plan.Model.Adapter
				}
				if adapter != p.plan.Model.Adapter {
					p, reason = nil, "additional primary database adapter"
				}
			}
			// An earlier exact JSON route may shadow this variant.
			if jsonFormat && p != nil {
				for _, earlier := range snap.Routes[:i] {
					if earlier.Verb == "GET" && strings.TrimSuffix(earlier.Pattern, "(.:format)") == decision.Pattern {
						p, reason = nil, "earlier explicit JSON route"
						break
					}
				}
			}
			report.add(decision, reason)
			if p != nil {
				pages = append(pages, p)
			}
		}

	}
	if len(pages) == 0 {
		b.WriteString("// No routes have been lowered: unsupported controller or view.\n")
		return format.Source(b.Bytes())
	}
	b.WriteString(`import (
"bytes"
"context"
"database/sql"
"net/http"
"os"
"regexp"
"strconv"
"strings"
"time"
"github.com/oruby/oruby/gem/rack"
ibisdb "github.com/oruby/oruby/ibis/db"
ibishttp "github.com/oruby/oruby/ibis/http"
"github.com/oruby/oruby/ibis/view"
)
var _ = context.Background
var _ *sql.DB
var _ = ibisdb.OpenSQLiteReadOnly
var _ = regexp.MustCompile
var _ = strconv.FormatInt
var _ = strings.Repeat
`)
	for _, page := range pages {
		params := ""
		if page.plan.readsDB() {
			emitQuery(&b, snap, page)
			params = ", records []" + modelType(page.plan.Model.Name)
		}
		if page.json {
			fmt.Fprintf(&b, "func %sRender(w *bytes.Buffer, baseURL string%s) {\n%s}\n", page.name, params, page.body)
		} else {
			fmt.Fprintf(&b, "func %sRender(w *bytes.Buffer, tokens *ibishttp.PageTokens, signer *ibishttp.TurboSigner%s) {\n%s}\n", page.name, params, page.body)
		}
	}
	b.WriteString(`func init() {
if os.Getenv("ORUBY_IBIS_FAST") != "1" { return }
rack.SetCustomFastHandler(func(fallback http.Handler) (rack.FastHandler, error) {
secret := os.Getenv("SECRET_KEY_BASE"); if secret == "" { return nil, nil }
`)
	fmt.Fprintf(&b, "codec, err := ibishttp.NewSessionCodec(ibishttp.SessionConfig{SecretKeyBase: secret, CookieName: %q, Salt: %q, Iterations: %d}); if err != nil { return nil, nil }\n", snap.Security.SessionCookieName, snap.Security.EncryptedCookieSalt, snap.Security.KeyIterations)
	fmt.Fprintf(&b, "signer, err := ibishttp.NewTurboSigner(secret, %d); if err != nil { return nil, nil }; _ = signer\n", snap.Security.KeyIterations)
	switch adapter {
	case "sqlite3":
		b.WriteString(`db, err := ibisdb.OpenSQLiteReadOnly(os.Getenv("DATABASE_URL")); if err != nil { return nil, nil }
closeDB := func() { db.Close() }
`)
	case "postgresql":
		b.WriteString(`db, err := ibisdb.OpenPostgresReadOnly(context.Background(), os.Getenv("DATABASE_URL")); if err != nil { return nil, nil }
`)
	}
	b.WriteString("rt := ibishttp.NewRouter(fallback)\n")
	fmt.Fprintf(&b, "hosts := %#v\n", snap.Security.AllowedHosts)
	for _, page := range pages {
		childStmt := "nil"
		if page.plan.readsDB() && adapter == "sqlite3" {
			fmt.Fprintf(&b, "%sStmt, err := db.Prepare(%sSQL); if err != nil { closeDB(); return nil, nil }\n", page.name, page.name)
		}
		if page.plan.Param != "" && adapter == "sqlite3" {
			var statements []string
			for i, use := range page.plan.Associations {
				if use.CountOnly {
					statements = append(statements, "nil")
					continue
				}
				name := fmt.Sprintf("%sChildrenStmt%d", page.name, i)
				fmt.Fprintf(&b, "%s, err := db.Prepare(%sChildrenSQL%d); if err != nil { closeDB(); return nil, nil }\n", name, page.name, i)
				statements = append(statements, name)
			}
			if len(statements) != 0 {
				childStmt = page.name + "Children"
				fmt.Fprintf(&b, "%s := []*sql.Stmt{%s}\n", childStmt, strings.Join(statements, ","))
			}
		}
		pattern := strings.TrimSuffix(page.route.Pattern, "(.:format)")
		if page.plan.Param == "" {
			fmt.Fprintf(&b, "rt.HandleExact(%q, ", pattern)
		} else {
			fmt.Fprintf(&b, "rt.HandlePattern(%q, ", pattern)
		}
		guard := "AnonymousHTML"
		if page.json {
			guard = "AnonymousJSON"
		}
		fmt.Fprintf(&b, "func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\nif !ibishttp.%s(r, hosts, %t) { return ibishttp.ErrFallback }; started := time.Now()\n", guard, page.allowModern)
		if page.plan.readsDB() {
			b.WriteString("var id int64\n")
		}
		if page.plan.Param != "" {
			fmt.Fprintf(&b, "id, err := strconv.ParseInt(params.Get(%q), 10, 64); if err != nil || id <= 0 { return ibishttp.ErrFallback }\n", page.plan.Param)
		}
		if page.json {
			b.WriteString("if r.Header.Get(\"Cookie\") != \"\" { if _, _, err := codec.PageSession(r); err != nil { return ibishttp.ErrFallback } }\n")
		} else {
			b.WriteString("cookie, tokens, err := codec.PageSession(r); if err != nil { return ibishttp.ErrFallback }\n")
		}
		renderArgs := ""
		if page.plan.readsDB() {
			if adapter == "postgresql" {
				fmt.Fprintf(&b, "records, err := %sLoad(r.Context(), db, id); if err != nil { return ibishttp.ErrFallback }\n", page.name)
			} else {
				fmt.Fprintf(&b, "records, err := %sLoad(r.Context(), db, %sStmt, %s, id); if err != nil { return ibishttp.ErrFallback }\n", page.name, page.name, childStmt)
			}
			if page.plan.Param != "" {
				b.WriteString("if len(records) != 1 { return ibishttp.ErrFallback }\n")
			}
			renderArgs = ", records"
		}
		b.WriteString("buf := view.AcquireBuffer(); defer view.ReleaseBuffer(buf)\n")
		if page.json {
			fmt.Fprintf(&b, "%sRender(buf, \"http://\" + r.Host%s); ibishttp.WriteJSONPage(w,r,buf.Bytes(),started); return nil\n}", page.name, renderArgs)
		} else {
			fmt.Fprintf(&b, "%sRender(buf, tokens, signer%s); ibishttp.WritePage(w, r, cookie, %q, buf.Bytes(), started); return nil\n}", page.name, renderArgs, stylesheetPreloads(snap))
		}
		if page.plan.Param != "" {
			fmt.Fprintf(&b, ", ibishttp.SegmentConstraint{Param: %q, Pattern: regexp.MustCompile(\"^[1-9][0-9]*$\")}", page.plan.Param)
		}
		b.WriteString(")\n")
	}
	b.WriteString("return rt.ServeFast, nil\n})\n}\n")
	return format.Source(b.Bytes())
}
