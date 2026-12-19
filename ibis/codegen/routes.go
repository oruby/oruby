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
	route         snapshot.Route
	plan          *queryPlan
	name          string
	body          string
	allowModern   bool
	json          bool
	helpers       []snapshot.HelperSpec
	sessionAccess bool
	sessionKeys   []string
	auth          *authPlan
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

func compilePage(vm *pure.MrbState, snap *snapshot.Snapshot, r snapshot.Route, serial int, jsonFormat, capturePlanning bool) (*compiledPage, string) {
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
	queryMethod := action
	plan := lowerQuery(vm, snap, queryMethod)
	var hasBrowserPolicy, unknownBrowserPolicy bool
	var sessionKeys []string
	var auth *authPlan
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
		if controller.NativeSessionAccess && cb.Kind == "before" && cb.Method != nil {
			if key := sessionGuard(vm, *cb.Method); key != "" {
				if !containsString(sessionKeys, key) {
					sessionKeys = append(sessionKeys, key)
				}
				continue
			}
		}
		if auth == nil && cb.Kind == "before" && cb.Method != nil {
			auth = lowerAuthentication(vm, snap, controller, *cb.Method)
			if auth != nil {
				continue
			}
		}
		if plan == nil && emptyAction(vm, action) && cb.Kind == "before" && cb.Method != nil {
			plan = lowerQuery(vm, snap, *cb.Method)
			if plan != nil && plan.Param != "" {
				queryMethod = *cb.Method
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
	for _, input := range plan.inputs() {
		if input.Current {
			if auth == nil || !queryMethod.TopLevelConstants || auth.input(snap, input) == "" {
				return nil, "unsupported request context input"
			}
		} else if input.Session {
			if !controller.NativeSessionAccess {
				return nil, "unsupported session access"
			}
			if !containsString(sessionKeys, input.Name) {
				sessionKeys = append(sessionKeys, input.Name)
			}
		} else if !snap.App.NativeQueryParams {
			return nil, "unsupported parameter access or integer conversion"
		}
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
	compiler := &pageCompiler{snap: snap, controller: controller, vm: vm, capturePlanning: capturePlanning, vars: map[string]binding{}, active: map[string]bool{}, needed: map[string]*snapshot.Association{}, fullAssociations: map[string]bool{}, fields: map[string]map[string]bool{}}
	expr := "records"
	if plan.Param != "" {
		expr = "records[0]"
	}
	if plan.Model != nil {
		compiler.vars[plan.Assign] = binding{model: plan.Model, goExpr: expr, collection: plan.Param == "" && !plan.Fresh, fresh: plan.Fresh}
	}
	if plan.readsDB() && (auth != nil || (plan.Param != "" && len(plan.Filters) != 0)) && !queryMethod.TopLevelConstants {
		return nil, "unsupported lexical model or request context constant"
	}
	if auth != nil {
		if !controller.NativeSessionAccess || (plan.readsDB() && plan.Model.Adapter != auth.query.Model.Adapter) {
			return nil, "unsupported authentication database or session"
		}
		auth.bind(compiler)
	}
	compiler.directory = r.Controller
	if jsonFormat {
		if auth != nil {
			return nil, "unsupported authenticated JSON"
		}
		if !strings.HasSuffix(r.Pattern, "(.:format)") || !plan.readsDB() || !validQuery(snap, plan) {
			return nil, "unsupported JSON action or route"
		}
		code, ok := compiler.compileJSONView(plan, r)
		if !ok {
			return nil, "unsupported Jbuilder template or JSON configuration"
		}
		r.Pattern = strings.TrimSuffix(r.Pattern, "(.:format)") + ".json"
		return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: code, allowModern: hasBrowserPolicy, json: true, sessionAccess: controller.NativeSessionAccess, sessionKeys: sessionKeys, auth: auth}, ""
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
	if auth != nil && !auth.project(compiler) {
		return nil, "unsupported request context projection"
	}
	if !plan.readsDB() {
		if len(compiler.needed) != 0 {
			return nil, "association load without persisted record"
		}
		return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: body.String(), allowModern: hasBrowserPolicy && !unknownBrowserPolicy, helpers: compiler.helpers, sessionAccess: controller.NativeSessionAccess, sessionKeys: sessionKeys, auth: auth}, ""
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
			use.CountOnly = use.Macro == "has_many" && !compiler.fullAssociations[key]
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
		if use.Macro == "has_many" {
			compiler.useField(target, use.ForeignKey)
		}
		use.Columns = selectedColumns(target, compiler.fields[target.Name])
		if !nativeScalarColumns(use.Columns) {
			return nil, "unsupported associated attribute type"
		}
	}

	return &compiledPage{route: r, plan: plan, name: fmt.Sprintf("ibisPage%d", serial), body: body.String(), allowModern: hasBrowserPolicy && !unknownBrowserPolicy, helpers: compiler.helpers, sessionAccess: controller.NativeSessionAccess, sessionKeys: sessionKeys, auth: auth}, ""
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
		if !validAssociation(snap, plan.Model, use.Association) {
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
	var extra, extraScan, joins, recordInit string
	for i, a := range plan.Associations {
		target := modelByName(snap, a.ClassName)
		if a.Macro == "belongs_to" {
			alias := fmt.Sprintf("ibis_join%d", i)
			joins += " LEFT JOIN " + quoteSQL(target.TableName) + " AS " + alias + " ON ibis_parent." + quoteSQL(a.ForeignKey) + " = " + alias + "." + quoteSQL(target.PrimaryKey)
			for _, col := range a.Columns {
				extra += ", " + alias + "." + quoteSQL(col.Name)
			}
			field := "record." + goIdent(a.Name)
			recordInit += field + " = &" + modelType(target.Name) + "{}; "
			extraScan += ", " + scanArguments(a.Columns, field)
		} else if a.CountOnly {
			extra += ", (SELECT COUNT(*) FROM " + quoteSQL(target.TableName) + " AS ibis_child WHERE ibis_child." + quoteSQL(a.ForeignKey) + " = ibis_parent." + quoteSQL(model.PrimaryKey) + ")"
			extraScan += ", &record.ibisCount" + goIdent(a.Name)
		}
	}
	parentColumn := func(name string) string {
		if joins != "" {
			return "ibis_parent." + quoteSQL(name)
		}
		return quoteSQL(name)
	}
	columns := make([]string, len(plan.Columns))
	for i, col := range plan.Columns {
		columns[i] = parentColumn(col.Name)
	}
	query := "SELECT " + strings.Join(columns, ", ") + extra + " FROM " + quoteSQL(model.TableName)
	if extra != "" {
		query += " AS ibis_parent"
	}
	query += joins

	argument := ""
	inputs := plan.inputs()
	inputName := func(in queryInput) string {
		for i, v := range inputs {
			if v == in {
				return fmt.Sprintf("input%d", i)
			}
		}
		panic("missing query input")
	}
	inputDecls := ""
	for i, in := range inputs {
		inputDecls += fmt.Sprintf(", input%d %s", i, in.Type)
	}
	if plan.Param != "" {
		query += " WHERE " + parentColumn(model.PrimaryKey) + " = " + placeholder(model.Adapter, 1)
		argument = ", id"
		argCount := 1
		for _, filter := range plan.Filters {
			condition := parentColumn(filter.Column)
			if filter.Value == nil {
				condition += " IS NULL"
			} else {
				argCount++
				condition += " = " + placeholder(model.Adapter, argCount)
				if in, ok := filter.Value.(queryInput); ok {
					argument += ", " + inputName(in)
				} else {
					argument += fmt.Sprintf(", %#v", filter.Value)
				}
			}
			query += " AND " + condition
		}
	} else {
		var conditions []string
		argCount := 0
		for _, filter := range plan.Filters {
			condition := parentColumn(filter.Column)
			if filter.Value == nil {
				condition += " IS NULL"
			} else {
				argCount++
				condition += " = " + placeholder(model.Adapter, argCount)
				if in, ok := filter.Value.(queryInput); ok {
					argument += ", " + inputName(in)
				} else {
					argument += fmt.Sprintf(", %#v", filter.Value)
				}
			}
			conditions = append(conditions, condition)
		}
		if len(conditions) != 0 {
			query += " WHERE " + strings.Join(conditions, " AND ")
		}
		orders := make([]string, len(plan.Orders))
		for i, order := range plan.Orders {
			orders[i] = parentColumn(order.Column) + " ASC"
			if order.Descending {
				orders[i] = parentColumn(order.Column) + " DESC"
			}
		}
		query += " ORDER BY " + strings.Join(orders, ", ")
		if plan.Limit != nil {
			query += " LIMIT " + strconv.FormatInt(*plan.Limit, 10)
		} else if plan.LimitParam != "" {
			argCount++
			query += " LIMIT " + placeholder(model.Adapter, argCount)
			argument += ", " + inputName(queryInput{Name: plan.LimitParam, Type: "int64", Nonnegative: true})
		}
		if plan.Offset != nil {
			query += " OFFSET " + strconv.FormatInt(*plan.Offset, 10)
		} else if plan.OffsetParam != "" {
			argCount++
			query += " OFFSET " + placeholder(model.Adapter, argCount)
			argument += ", " + inputName(queryInput{Name: plan.OffsetParam, Type: "int64", Nonnegative: true})
		}

	}
	if sql, args, ok := railsQuery(snap, plan); ok {
		query, argument = sql, args
	}
	fmt.Fprintf(b, "const %sSQL = %q\n", page.name, query)
	if plan.Param != "" {
		for i, use := range plan.Associations {
			if use.CountOnly || use.Macro == "belongs_to" {
				continue
			}
			target := modelByName(snap, use.ClassName)
			childQuery := selectSQL(target, use.Columns, "") + " WHERE " + quoteSQL(use.ForeignKey) + " = " + placeholder(model.Adapter, 1) + " ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
			fmt.Fprintf(b, "const %sChildrenSQL%d = %q\n", page.name, i, childQuery)
		}
	}
	if plan.postgresBatchSize() != 0 {
		emitPostgresBatchLoader(b, snap, page, inputDecls, argument, recordInit, extraScan)
		return
	}

	if model.Adapter == "postgresql" {
		fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *ibisdb.Pool, id int64%s) ([]%s, error) {\n", page.name, inputDecls, modelType(model.Name))
		fmt.Fprintf(b, "rows, err := db.Query(ctx, %sSQL%s); if err != nil { return nil, err }; defer rows.Close()\n", page.name, argument)
	} else {
		fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *sql.DB, stmt *sql.Stmt, childrenStmts []*sql.Stmt, id int64%s) ([]%s, error) {\n", page.name, inputDecls, modelType(model.Name))
		fmt.Fprintf(b, "rows, err := stmt.QueryContext(ctx%s); if err != nil { return nil, err }; defer rows.Close()\n", argument)
	}
	fmt.Fprintf(b, "var records []%s\n", modelType(model.Name))
	emitParentRows(b, plan, recordInit, extraScan)
	for i, assoc := range plan.Associations {
		if assoc.CountOnly || assoc.Macro == "belongs_to" {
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
			q := postgresCollectionSQL(target, assoc)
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

func emitParentRows(b *bytes.Buffer, plan *queryPlan, recordInit, extraScan string) {
	fmt.Fprintf(b, "for rows.Next() { var record %s; %sif err := rows.Scan(%s%s); err != nil { return nil, err }; records = append(records, record) }; if err := rows.Err(); err != nil { return nil, err }; rows.Close()\n", modelType(plan.Model.Name), recordInit, scanArguments(plan.Columns, "record"), extraScan)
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

func analyzePages(snap *snapshot.Snapshot, report *CompilationReport, capturePlanning bool) ([]*compiledPage, string) {
	if reason := unsupportedApplication(snap); reason != "" {
		for _, route := range snap.Routes {
			report.add(route, reason)
		}
		return nil, ""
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
			p, reason := compilePage(vm, snap, route, len(pages), jsonFormat, capturePlanning)
			if p != nil && p.auth != nil {
				if adapter == "" {
					adapter = p.auth.query.Model.Adapter
				}
				if adapter != p.auth.query.Model.Adapter {
					p, reason = nil, "additional authentication database adapter"
				} else if !capturePlanning {
					if _, _, ok := railsQuery(snap, p.auth.query); !ok {
						p, reason = nil, "Rails authentication query capture unavailable"
					}
				}
			}
			if p != nil && p.plan.readsDB() {
				if adapter == "" {
					adapter = p.plan.Model.Adapter
				}
				if adapter != p.plan.Model.Adapter {
					p, reason = nil, "additional primary database adapter"
				}
			}
			// A normal application build captures Rails' own SQL. If Rails
			// cannot compile the proven projection, preserve its Ruby path.
			if p != nil && p.plan.readsDB() && (snap.QueryCaptureAttempted || p.plan.UsesScopes || (p.plan.Param != "" && len(p.plan.Filters) != 0)) && !capturePlanning {
				if _, _, ok := railsQuery(snap, p.plan); !ok {
					reason = "Rails query capture unavailable"
					if issue := queryCaptureIssue(snap, p.plan); issue != "" {
						reason += ": " + issue
					}
					p = nil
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
				if report != nil {
					row := &report.Routes[len(report.Routes)-1]
					row.SessionKeys = p.sessionKeys
					if p.auth != nil {
						row.SignedCookie = p.auth.cookie
						row.RequestContext = p.auth.context.Name + "." + p.auth.context.Attribute
						row.SQLSource = "rails"
					}
					for _, step := range p.plan.Steps {
						if step.Name == "scope" {
							row.NamedScopes = append(row.NamedScopes, step.Scope)
						}
					}
				}
				if report != nil && len(p.helpers) != 0 {
					seen := map[string]bool{}
					for _, helper := range p.helpers {
						seen[helper.Key] = true
					}
					report.Routes[len(report.Routes)-1].CapturedHelpers = len(seen)
				}
				if report != nil && p.plan.readsDB() {
					row := &report.Routes[len(report.Routes)-1]
					row.BatchedQueries = p.plan.postgresBatchSize()
					if _, _, ok := railsQuery(snap, p.plan); ok {
						row.SQLSource = "rails"
					} else {
						row.SQLSource = "ibis"
						row.SQLCaptureIssue = queryCaptureIssue(snap, p.plan)
					}
				}
				pages = append(pages, p)
			}
		}

	}
	return pages, adapter
}

func generateRoutes(snap *snapshot.Snapshot, pkg string, report *CompilationReport) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by ibis-gen. DO NOT EDIT.\n\npackage %s\n\n", pkg)
	pages, adapter := analyzePages(snap, report, false)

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
	emitHelperFunctions(&b, snap, pages)
	for _, page := range pages {
		params := ""
		if page.plan.readsDB() {
			emitQuery(&b, snap, page)
			params = ", records []" + modelType(page.plan.Model.Name)
		}
		if page.auth != nil {
			emitQuery(&b, snap, &compiledPage{name: page.name + "Auth", plan: page.auth.query})
			params += ", identity " + modelType(page.auth.query.Model.Name)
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
	for _, page := range pages {
		if page.auth != nil {
			fmt.Fprintf(&b, "cookieVerifier, err := ibishttp.NewSignedCookieVerifier(ibishttp.SignedCookieConfig{SecretKeyBase: secret, Salt: %q, Iterations: %d}); if err != nil { return nil, nil }\n", snap.Security.SignedCookieSalt, snap.Security.KeyIterations)
			break
		}
	}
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
		if page.auth != nil && adapter == "sqlite3" {
			fmt.Fprintf(&b, "%sAuthStmt, err := db.Prepare(%sAuthSQL); if err != nil { closeDB(); return nil, nil }\n", page.name, page.name)
		}
		if page.plan.readsDB() && adapter == "sqlite3" {
			fmt.Fprintf(&b, "%sStmt, err := db.Prepare(%sSQL); if err != nil { closeDB(); return nil, nil }\n", page.name, page.name)
		}
		if page.plan.Param != "" && adapter == "sqlite3" {
			var statements []string
			for i, use := range page.plan.Associations {
				if use.CountOnly || use.Macro == "belongs_to" {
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
		inputs := page.plan.inputs()
		var queryKeys []string
		var sessionInputs bool
		for _, in := range inputs {
			if in.Session {
				sessionInputs = true
			} else if in.Current {
				continue
			} else if key := strconv.Quote(in.Name); !containsString(queryKeys, key) {
				queryKeys = append(queryKeys, key)
			}
		}
		if len(queryKeys) != 0 {
			guard += "Query"
		}
		fmt.Fprintf(&b, "func(w http.ResponseWriter, r *http.Request, params ibishttp.Params) error {\nif !ibishttp.%s(r, hosts, %t) { return ibishttp.ErrFallback }; started := time.Now()\n", guard, page.allowModern)
		if page.plan.readsDB() {
			b.WriteString("var id int64\n")
		}
		inputArgs := ""
		if len(queryKeys) != 0 {
			fmt.Fprintf(&b, "queryValues, ok := ibishttp.QueryValues(r, %s); if !ok { return ibishttp.ErrFallback }\n", strings.Join(queryKeys, ", "))
		}
		for i, in := range inputs {
			name := fmt.Sprintf("input%d", i)
			inputArgs += ", " + name
			if !in.Session && !in.Current {
				if in.Type == "int64" {
					fmt.Fprintf(&b, "%s, ok := ibishttp.QueryInteger(queryValues.Get(%q), %t); if !ok { return ibishttp.ErrFallback }\n", name, in.Name, in.Nonnegative)
				} else {
					fmt.Fprintf(&b, "%s := queryValues.Get(%q)\n", name, in.Name)
				}
			}
		}
		if page.plan.Param != "" {
			fmt.Fprintf(&b, "id, err := strconv.ParseInt(params.Get(%q), 10, 64); if err != nil || id <= 0 { return ibishttp.ErrFallback }\n", page.plan.Param)
		}
		sessionCall := "codec.PageSession(r)"
		if page.sessionAccess {
			args := "r"
			for _, key := range page.sessionKeys {
				args += ", " + strconv.Quote(key)
			}
			sessionCall = "codec.CompiledPageSession(" + args + ")"
		}
		if page.json {
			if sessionInputs {
				fmt.Fprintf(&b, "_, tokens, err := %s; if err != nil { return ibishttp.ErrFallback }\n", sessionCall)
			} else if len(page.sessionKeys) != 0 {
				fmt.Fprintf(&b, "if _, _, err := %s; err != nil { return ibishttp.ErrFallback }\n", sessionCall)
			} else {
				fmt.Fprintf(&b, "if len(r.Header.Values(\"Cookie\")) != 0 { if _, _, err := %s; err != nil { return ibishttp.ErrFallback } }\n", sessionCall)
			}
		} else {
			fmt.Fprintf(&b, "cookie, tokens, err := %s; if err != nil { return ibishttp.ErrFallback }\n", sessionCall)
		}
		if page.auth != nil {
			fmt.Fprintf(&b, "identityID, err := cookieVerifier.RequestInteger(r, %q, %q); if err != nil { return ibishttp.ErrFallback }\n", page.auth.cookie, snap.Security.SignedCookieDigest)
			if adapter == "postgresql" {
				fmt.Fprintf(&b, "identities, err := %sAuthLoad(r.Context(), db, identityID)\n", page.name)
			} else {
				fmt.Fprintf(&b, "identities, err := %sAuthLoad(r.Context(), db, %sAuthStmt, nil, identityID)\n", page.name, page.name)
			}
			b.WriteString("if err != nil || len(identities) != 1 { return ibishttp.ErrFallback }; identity := identities[0]\n")
		}
		for i, in := range inputs {
			if in.Current {
				fmt.Fprintf(&b, "input%d := %s\n", i, page.auth.input(snap, in))
			} else if in.Session {
				fmt.Fprintf(&b, "input%d := tokens.SessionInteger(%q)\n", i, in.Name)
			}
		}
		renderArgs := ""
		if page.plan.readsDB() {
			if adapter == "postgresql" {
				fmt.Fprintf(&b, "records, err := %sLoad(r.Context(), db, id%s); if err != nil { return ibishttp.ErrFallback }\n", page.name, inputArgs)
			} else {
				fmt.Fprintf(&b, "records, err := %sLoad(r.Context(), db, %sStmt, %s, id%s); if err != nil { return ibishttp.ErrFallback }\n", page.name, page.name, childStmt, inputArgs)
			}
			if page.plan.Param != "" {
				b.WriteString("if len(records) != 1 { return ibishttp.ErrFallback }\n")
			}
			renderArgs = ", records"
		}
		if page.auth != nil {
			renderArgs += ", identity"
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
