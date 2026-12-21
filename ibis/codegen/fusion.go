package codegen

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
)

// sqlProjection uses the same column order as querySpec and the ordinary
// typed loader. Positional aliases avoid ambiguous names across joined models.
type sqlProjection struct {
	fields []projectedField
	init   []string
}

type projectedField struct {
	path string
	typ  string
}

func queryProjection(plan *queryPlan, variable string) sqlProjection {
	var p sqlProjection
	add := func(columns []snapshot.Column, prefix string) {
		for _, col := range columns {
			p.fields = append(p.fields, projectedField{prefix + "." + goIdent(col.Name), snapshot.GoType(col.Type, col.Nullable)})
		}
	}
	add(plan.Columns, variable)
	for _, assoc := range plan.Associations {
		field := variable + "." + goIdent(assoc.Name)
		if assoc.Macro == "belongs_to" {
			p.init = append(p.init, field+" = &"+modelType(assoc.ClassName)+"{}")
			add(assoc.Columns, field)
		} else if assoc.CountOnly {
			p.fields = append(p.fields, projectedField{variable + ".ibisCount" + goIdent(assoc.Name), "int"})
		}
	}
	return p
}

func (p sqlProjection) index(path string) int {
	for i, field := range p.fields {
		if field.path == path {
			return i
		}
	}
	return -1
}

func columnAlias(index int) string { return "c" + strconv.Itoa(index) }

func (p sqlProjection) aliases() string {
	names := make([]string, len(p.fields))
	for i := range names {
		names[i] = columnAlias(i)
	}
	return strings.Join(names, ", ")
}

func (p sqlProjection) scan() []string {
	args := make([]string, len(p.fields))
	for i, field := range p.fields {
		args[i] = "&" + field.path
	}
	return args
}

// rewritePostgresBinds substitutes only positional parameters. Rails emits
// bound literals and quoted identifiers for the admitted relation subset.
// Other SQL syntax (including string literals, comments and dollar quotes)
// keeps the existing separate native queries.
func rewritePostgresBinds(query string, replacements []string) (string, bool) {
	if !strings.HasPrefix(query, "SELECT ") {
		return "", false
	}
	var out strings.Builder
	used := make([]bool, len(replacements))
	for i := 0; i < len(query); {
		start := i
		switch query[i] {
		case '"':
			i++
			closed := false
			for i < len(query) {
				if query[i] != '"' {
					i++
					continue
				}
				i++
				if i < len(query) && query[i] == '"' {
					i++
					continue
				}
				closed = true
				break
			}
			if !closed {
				return "", false
			}
			out.WriteString(query[start:i])
		case '$':
			i++
			digits := i
			for i < len(query) && query[i] >= '0' && query[i] <= '9' {
				i++
			}
			index, err := strconv.Atoi(query[digits:i])
			if err != nil || index < 1 || index > len(replacements) {
				return "", false
			}
			used[index-1] = true
			out.WriteString(replacements[index-1])
		case '\'', ';', 0:
			return "", false
		default:
			if strings.HasPrefix(query[i:], "--") || strings.HasPrefix(query[i:], "/*") {
				return "", false
			}
			out.WriteByte(query[i])
			i++
		}
	}
	for _, seen := range used {
		if !seen {
			return "", false
		}
	}
	return out.String(), true
}

type fusedChild struct {
	association associationPlan
	model       *snapshot.Model
}

type fusedQuery struct {
	sql         string
	args        []string
	identity    sqlProjection
	parent      sqlProjection
	children    []fusedChild
	contextOnly bool
}

// fusionProjection augments the projection for the outer ORDER BY only.
// A separate query spec captures the augmented SQL, leaving the existing
// native loader and its captured statement available for other query shapes.
func fusionProjection(page *compiledPage) *queryPlan {
	if page.auth == nil || !page.plan.readsDB() || page.plan.Model.Adapter != "postgresql" {
		return nil
	}
	plan := page.plan
	dependent := false
	for _, input := range plan.inputs() {
		dependent = dependent || input.Current
	}
	if !dependent {
		return nil
	}
	if plan.Param != "" {
		return plan
	}
	// The context is projected for every parent row, and full child
	// projections use indexed per-parent aggregates. Keep the existing
	// set-based preload for unbounded or larger result sets.
	if plan.Limit == nil || *plan.Limit > 32 {
		return nil
	}
	uniqueOrder := false
	expanded := *plan
	expanded.Columns = append([]snapshot.Column(nil), plan.Columns...)
	for _, order := range plan.Orders {
		uniqueOrder = uniqueOrder || order.Column == plan.Model.PrimaryKey
		found := false
		for _, col := range expanded.Columns {
			if col.Name == order.Column {
				found = true
				break
			}
		}
		if !found {
			col := columnByName(plan.Model, order.Column)
			if col == nil || !nativeScalarColumns([]snapshot.Column{*col}) {
				return nil
			}
			expanded.Columns = append(expanded.Columns, *col)
		}
	}
	if !uniqueOrder {
		return nil
	}
	if len(expanded.Columns) == len(plan.Columns) {
		return plan
	}
	return &expanded
}

// composeCapturedRelation substitutes dependent integer values from previously
// proved context projections, while retaining every other captured bind.
func (f *fusedQuery) composeCapturedRelation(snap *snapshot.Snapshot, auth *authPlan, plan *queryPlan, idArgument, inputPrefix string, references map[string]string) (string, bool) {
	captured, args, ok := railsQueryBindings(snap, plan)
	if !ok {
		return "", false
	}
	inputs := plan.inputs()
	replacements := make([]string, len(args))
	for i, arg := range args {
		bind := captured.Binds[i]
		if bind.Input != nil {
			index := *bind.Input
			if index == -1 {
				arg = idArgument
			} else if inputs[index].Current {
				field := auth.input(snap, inputs[index])
				ref, found := references[field]
				if !found {
					return "", false
				}
				replacements[i] = ref
				continue
			} else if inputPrefix != "" {
				arg = inputPrefix + strconv.Itoa(index)
			}
		}
		f.args = append(f.args, arg)
		replacements[i] = "$" + strconv.Itoa(len(f.args))
	}
	return rewritePostgresBinds(captured.SQL, replacements)
}

func projectionReferences(p sqlProjection, alias string) map[string]string {
	refs := map[string]string{}
	for i, field := range p.fields {
		if field.typ == "int64" || field.typ == "bool" || field.typ == "sql.NullBool" {
			refs[field.path] = alias + "." + columnAlias(i)
		}
	}
	return refs
}

func requiredProjection(p sqlProjection, alias string) []string {
	var required []string
	for i, field := range p.fields {
		if !strings.HasPrefix(field.typ, "sql.Null") {
			required = append(required, alias+"."+columnAlias(i)+" IS NOT NULL")
		}
	}
	return required
}

// composeFusedContext builds the authenticated prefix in callback order.
// The outer action consumes columns from the authorized prefix only.
func (f *fusedQuery) composeFusedContext(snap *snapshot.Snapshot, page *compiledPage) (string, string, bool) {
	auth := page.auth
	captured, args, ok := railsQueryBindings(snap, auth.query)
	if !ok || len(args) != 1 || args[0] != "id" {
		return "", "", false
	}
	identitySQL, ok := rewritePostgresBinds(captured.SQL, []string{"$1"})
	if !ok {
		return "", "", false
	}
	f.identity = queryProjection(auth.query, "identity")
	f.args = []string{"identityID"}
	prefix := "WITH ibis_identity AS (SELECT * FROM (" + identitySQL + ") AS identity_row(" + f.identity.aliases() + ") WHERE " + strings.Join(requiredProjection(f.identity, "identity_row"), " AND ") + ")"
	if len(auth.lookups) == 0 && len(auth.guards) == 0 {
		return prefix + " ", "ibis_identity", true
	}
	refs := projectionReferences(f.identity, "ibis_identity")
	var joins strings.Builder
	projections := []string{"ibis_identity.*"}
	var requirements []string
	for i, lookup := range auth.lookups {
		p := queryProjection(lookup.query, lookup.variable)
		alias := "ibis_context" + strconv.Itoa(i)
		sql, ok := f.composeCapturedRelation(snap, auth, lookup.query, "contextID"+strconv.Itoa(i), lookup.variable+"Input", refs)
		if !ok {
			return "", "", false
		}
		if lookup.query.UniqueLookup {
			// No ambiguous find_by result may be used as authorization
			// context. The captured LIMIT 2 bounds this cardinality check.
			sql = "SELECT " + p.aliases() + " FROM (SELECT candidates.*, count(*) OVER () AS ibis_count FROM (" + sql + ") AS candidates(" + p.aliases() + ")) AS counted WHERE ibis_count = 1"
		}
		fmt.Fprintf(&joins, " JOIN LATERAL (%s) AS %s(%s) ON true", sql, alias, p.aliases())
		projections = append(projections, alias+".*")
		requirements = append(requirements, requiredProjection(p, alias)...)
		for field, ref := range projectionReferences(p, alias) {
			refs[field] = ref
		}
		f.identity.fields = append(f.identity.fields, p.fields...)
		f.identity.init = append(f.identity.init, p.init...)
	}
	for _, guard := range auth.guards {
		var predicates []string
		for _, term := range guard.terms {
			if term.boolField != "" {
				ref, bok := refs[term.boolField]
				if !bok {
					return "", "", false
				}
				predicates = append(predicates, ref+" = true")
				continue
			}
			if term.query != nil {
				sql, ok := f.composeCapturedRelation(snap, auth, term.query, "", "", refs)
				if !ok {
					return "", "", false
				}
				predicates = append(predicates, "EXISTS ("+sql+")")
				continue
			}
			left, lok := refs[term.left]
			right, rok := refs[term.right]
			if !lok || !rok {
				return "", "", false
			}
			predicates = append(predicates, left+" = "+right)
		}
		operator := " AND "
		if guard.any {
			operator = " OR "
		}
		requirements = append(requirements, "("+strings.Join(predicates, operator)+")")
	}
	contextSQL := "SELECT " + strings.Join(projections, ", ") + " FROM ibis_identity" + joins.String()
	if len(requirements) != 0 {
		contextSQL += " WHERE " + strings.Join(requirements, " AND ")
	}
	prefix += ", ibis_context_rows(" + f.identity.aliases() + ") AS (" + contextSQL + ") "
	return prefix, "ibis_context_rows", true
}

// fuseAuthenticatedQuery composes the application-specific Rails SQL and bind
// recipes. Identity data remains a live database lookup on every request.
// Child aggregates depend on the selected, authorized parent row.
func fuseAuthenticatedQuery(snap *snapshot.Snapshot, page *compiledPage) *fusedQuery {
	plan := fusionProjection(page)
	contextOnly := page.auth != nil && len(page.auth.lookups) != 0 && !page.plan.readsDB() &&
		page.auth.query.Model.Adapter == "postgresql"
	if plan == nil && !contextOnly {
		return nil
	}
	for _, model := range snap.Models {
		if model.TableName == "ibis_identity" || model.TableName == "ibis_context_rows" {
			return nil
		}
	}
	f := &fusedQuery{contextOnly: contextOnly}
	identitySource, contextAlias, ok := f.composeFusedContext(snap, page)
	if !ok {
		return nil
	}
	if contextOnly {
		f.sql = identitySource + "SELECT " + contextAlias + ".* FROM " + contextAlias
		return f
	}
	parent := queryProjection(plan, "record")
	f.parent = parent
	pk := parent.index("record." + goIdent(plan.Model.PrimaryKey))
	if pk < 0 {
		return nil
	}
	relationSQL, ok := f.composeCapturedRelation(snap, page.auth, plan, "id", "", projectionReferences(f.identity, contextAlias))
	if !ok {
		return nil
	}

	// The outer join may add one empty row for a valid identity whose query
	// returned nothing. Only fuse collections with a fully projected total
	// order, so the outer query can reproduce the original order exactly.
	var order []string
	if plan.Param == "" {
		for _, term := range plan.Orders {
			index := parent.index("record." + goIdent(term.Column))
			if index < 0 {
				return nil
			}
			direction := " ASC"
			if term.Descending {
				direction = " DESC"
			}
			order = append(order, "ibis_page."+columnAlias(index)+direction)
		}
	}

	pkSQL := "ibis_page." + columnAlias(pk)
	projections := []string{contextAlias + ".*"}
	join := " JOIN LATERAL "
	if plan.Param == "" {
		join = " LEFT JOIN LATERAL "
		projections = append(projections, pkSQL+" IS NOT NULL")
	}
	for i, field := range parent.fields {
		column := "ibis_page." + columnAlias(i)
		if plan.Param == "" && !strings.HasPrefix(field.typ, "sql.Null") {
			// Keep SQL NULL visible for a missing required association on a
			// real row. Only the artificial empty row needs a scan default.
			zero := "0"
			if field.typ == "string" {
				zero = "''"
			}
			column = "CASE WHEN " + pkSQL + " IS NULL THEN " + zero + " ELSE " + column + " END"
		}
		projections = append(projections, column)
	}
	var childJoins strings.Builder
	for _, assoc := range plan.Associations {
		if assoc.Macro != "has_many" || assoc.CountOnly {
			continue
		}
		target := modelByName(snap, assoc.ClassName)
		alias := "ibis_children" + strconv.Itoa(len(f.children))
		var aggregates []string
		for i, col := range assoc.Columns {
			aggregates = append(aggregates, "array_agg("+quoteSQL(col.Name)+" ORDER BY "+quoteSQL(target.PrimaryKey)+") AS "+columnAlias(i))
			projections = append(projections, alias+"."+columnAlias(i))
		}
		fmt.Fprintf(&childJoins, " LEFT JOIN LATERAL (SELECT %s FROM %s WHERE %s = %s) AS %s ON true",
			strings.Join(aggregates, ", "), quoteSQL(target.TableName), quoteSQL(assoc.ForeignKey), pkSQL, alias)
		f.children = append(f.children, fusedChild{association: assoc, model: target})
	}
	f.sql = identitySource + "SELECT " + strings.Join(projections, ", ") + " FROM " + contextAlias + join + "(" + relationSQL + ") AS ibis_page(" + parent.aliases() + ") ON true" + childJoins.String()
	if len(order) != 0 {
		f.sql += " ORDER BY " + strings.Join(order, ", ")
	}
	return f
}

func emitFusedQuery(b *bytes.Buffer, page *compiledPage, f *fusedQuery) {
	fmt.Fprintf(b, "const %sFusedSQL = %q\n", page.name, f.sql)
	fmt.Fprintf(b, "func %sFusedLoad(ctx context.Context, db *ibisdb.Pool, identityID int64", page.name)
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
	if page.plan.Param != "" {
		b.WriteString(", id int64")
	}
	for i, input := range page.plan.inputs() {
		if !input.Current {
			fmt.Fprintf(b, ", input%d %s", i, input.Type)
		}
	}
	b.WriteString(") (")
	for _, record := range page.auth.records() {
		fmt.Fprintf(b, "%s %s, ", record.variable, modelType(record.query.Model.Name))
	}
	if !f.contextOnly {
		fmt.Fprintf(b, "records []%s, ", modelType(page.plan.Model.Name))
	}
	b.WriteString("err error) {\n")
	vars := fusedRecordVars(page)
	for _, init := range f.identity.init {
		fmt.Fprintln(b, init)
	}
	if f.contextOnly {
		fmt.Fprintf(b, "err = db.QueryRow(ctx, %sFusedSQL, %s).Scan(%s); return %s, err\n}\n", page.name, strings.Join(f.args, ", "), strings.Join(f.identity.scan(), ", "), vars)
		return
	}
	fmt.Fprintf(b, "rows, err := db.Query(ctx, %sFusedSQL, %s); if err != nil { return %s, nil, err }; defer rows.Close()\n", page.name, strings.Join(f.args, ", "), vars)
	b.WriteString("seen := false\nfor rows.Next() {\nseen = true\n")
	fmt.Fprintf(b, "var record %s\n", modelType(page.plan.Model.Name))
	for _, init := range f.parent.init {
		fmt.Fprintln(b, init)
	}
	scan := f.identity.scan()
	if page.plan.Param == "" {
		b.WriteString("var present bool\n")
		scan = append(scan, "&present")
	}
	scan = append(scan, f.parent.scan()...)
	for i, child := range f.children {
		for j, col := range child.association.Columns {
			name := fmt.Sprintf("child%dColumn%d", i, j)
			fmt.Fprintf(b, "var %s []%s\n", name, snapshot.GoType(col.Type, col.Nullable))
			scan = append(scan, "&"+name)
		}
	}
	fmt.Fprintf(b, "if err := rows.Scan(%s); err != nil { return %s, nil, err }\n", strings.Join(scan, ", "), vars)
	if page.plan.Param == "" {
		b.WriteString("if !present { continue }\n")
	}
	for i, child := range f.children {
		field := "record." + goIdent(child.association.Name)
		fmt.Fprintf(b, "%s = make([]%s, len(child%dColumn0))\n", field, modelType(child.model.Name), i)
		fmt.Fprintf(b, "for index := range %s {\n", field)
		for j, col := range child.association.Columns {
			fmt.Fprintf(b, "%s[index].%s = child%dColumn%d[index]\n", field, goIdent(col.Name), i, j)
		}
		fmt.Fprintf(b, "}\nrecord.ibisCount%s = len(%s)\n", goIdent(child.association.Name), field)
	}
	fmt.Fprintf(b, "records = append(records, record)\n}\nif err := rows.Err(); err != nil { return %s, nil, err }; if !seen { return %s, nil, ibishttp.ErrFallback }; return %s, records, nil\n}\n", vars, vars, vars)
}

func fusedCallArguments(page *compiledPage) string {
	args := ", identityID"
	for i, lookup := range page.auth.lookups {
		if lookup.query.Param != "" {
			args += fmt.Sprintf(", contextID%d", i)
		}
		for j, in := range lookup.query.inputs() {
			if !in.Current {
				args += ", " + contextInputName(i, j)
			}
		}
	}
	if page.plan.Param != "" {
		args += ", id"
	}
	for i, input := range page.plan.inputs() {
		if !input.Current {
			args += fmt.Sprintf(", input%d", i)
		}
	}
	return args
}

func fusedRecordVars(page *compiledPage) string {
	names := []string{"identity"}
	for _, lookup := range page.auth.lookups {
		names = append(names, lookup.variable)
	}
	return strings.Join(names, ", ")
}
