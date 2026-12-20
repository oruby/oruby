package codegen

import (
	"bytes"
	"encoding/json"
	"go/format"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
)

func TestRewritePostgresBinds(t *testing.T) {
	query := `SELECT "weird$1", "double""$2" FROM "rows" WHERE id = $2 AND owner_id = $1 AND other = $1`
	got, ok := rewritePostgresBinds(query, []string{"ibis_identity.c1", "$2"})
	if !ok || got != `SELECT "weird$1", "double""$2" FROM "rows" WHERE id = $2 AND owner_id = ibis_identity.c1 AND other = ibis_identity.c1` {
		t.Fatalf("rewrite = %q, %t", got, ok)
	}
	for _, sql := range []string{
		"SELECT foo WHERE a = $0", "SELECT foo WHERE a = $3",
		"SELECT foo WHERE a = $1", "SELECT $$x$$, $1, $2",
		"SELECT '$1', $2", "SELECT $1, $2 -- comment",
		"SELECT $1, $2 /* comment */", "SELECT $1, $2; SELECT 1",
		`SELECT "unterminated $1, $2`,
	} {
		if _, ok := rewritePostgresBinds(sql, []string{"$1", "$2"}); ok {
			t.Fatalf("unsupported SQL accepted: %s", sql)
		}
	}
}

func TestAuthenticatedQueryFusion(t *testing.T) {
	id := snapshot.Column{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}
	ownerID := snapshot.Column{Name: "owner_id", Type: "integer"}
	name := snapshot.Column{Name: "name", Type: "string", ValueType: "ActiveModel::Type::String"}
	note := snapshot.Column{Name: "body", Type: "string", Nullable: true}
	owner := snapshot.Model{Name: "Owner", TableName: "owners", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, Columns: []snapshot.Column{id, name}}
	session := snapshot.Model{Name: "Login", TableName: "logins", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{id, ownerID}, Associations: []snapshot.Association{{Name: "owner", Macro: "belongs_to", ClassName: "Owner", ForeignKey: "owner_id"}}}
	entry := snapshot.Model{Name: "Entry", TableName: "entries", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{id, ownerID, name}}
	child := snapshot.Model{Name: "Note", TableName: "notes", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{id, {Name: "entry_id", Type: "integer"}, note}}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{owner, session, entry, child}, Queries: map[string]snapshot.CapturedQuery{}}
	auth := &queryPlan{Model: &session, Param: "cookie", Columns: []snapshot.Column{id}}
	auth.association(&session.Associations[0]).Columns = owner.Columns
	contextInput := queryInput{Name: "Viewer.owner.id", Type: "int64", Current: true}
	plan := &queryPlan{Model: &entry, Param: "id", Columns: entry.Columns,
		Filters:      []queryFilter{{Column: "owner_id", Value: contextInput}, {Column: "name", Value: "A, B"}},
		Associations: []associationPlan{{Association: &snapshot.Association{Name: "notes", Macro: "has_many", ClassName: "Note", ForeignKey: "entry_id"}, Columns: child.Columns}}}
	page := &compiledPage{name: "entryPage", plan: plan, auth: &authPlan{query: auth, context: snapshot.CurrentContext{Name: "Viewer", Attribute: "login", Delegates: []string{"owner"}}}}
	pkIndex, currentIndex := -1, 0
	snap.Queries[querySpec(snap, auth).Key] = snapshot.CapturedQuery{
		SQL:   `SELECT logins.id, owners.id, owners.name FROM logins LEFT JOIN owners ON logins.owner_id = owners.id WHERE logins.id = $1`,
		Binds: []snapshot.CapturedBind{{Input: &pkIndex}},
	}
	capture := func() {
		sql := `SELECT id, owner_id, name FROM entries WHERE owner_id = $1 AND name = $2`
		binds := []snapshot.CapturedBind{{Input: &currentIndex}, {Value: json.RawMessage(`"A, B"`)}}
		if plan.Param != "" {
			sql += " AND id = $3"
			binds = append(binds, snapshot.CapturedBind{Input: &pkIndex})
		} else {
			sql += " ORDER BY id DESC LIMIT $3"
			binds = append(binds, snapshot.CapturedBind{Value: json.RawMessage("2")})
		}
		snap.Queries[querySpec(snap, plan).Key] = snapshot.CapturedQuery{SQL: sql, Binds: binds}
	}
	capture()
	fused := fuseAuthenticatedQuery(snap, page)
	if fused == nil {
		t.Fatal("expected a fused authenticated lookup")
	}
	for _, want := range []string{
		"identity_row.c1 IS NOT NULL", "owner_id = ibis_identity.c1", "name = $2 AND id = $3",
		`array_agg("body" ORDER BY "id")`, `FROM "notes" WHERE "entry_id" = ibis_page.c0`,
	} {
		if !strings.Contains(fused.sql, want) {
			t.Fatalf("missing %q from %s", want, fused.sql)
		}
	}
	if got := strings.Join(fused.args, ", "); got != `identityID, "A, B", id` {
		t.Fatalf("unexpected bind recipe: %s", got)
	}
	var source bytes.Buffer
	source.WriteString("package main\n")
	emitFusedQuery(&source, page, fused)
	if _, err := format.Source(source.Bytes()); err != nil {
		t.Fatalf("invalid generated code: %v", err)
	}
	if !strings.Contains(source.String(), "var child0Column2 []sql.NullString") {
		t.Fatalf("nullable child array lost its type")
	}

	plan.Param = ""
	limit := int64(2)
	plan.Limit = &limit
	plan.Orders = []orderTerm{{Column: "name"}}
	capture()
	if fuseAuthenticatedQuery(snap, page) != nil {
		t.Fatal("collection with an incomplete order must retain its original native loader")
	}
	plan.Orders = []orderTerm{{Column: "id", Descending: true}}
	capture()
	fused = fuseAuthenticatedQuery(snap, page)
	if fused == nil || !strings.Contains(fused.sql, "LEFT JOIN LATERAL (SELECT id") ||
		!strings.Contains(fused.sql, "ibis_page.c0 IS NOT NULL") ||
		!strings.HasSuffix(fused.sql, "ORDER BY ibis_page.c0 DESC") {
		t.Fatalf("expected ordered, empty-safe collection fusion: %+v", fused)
	}
	plan.Columns = []snapshot.Column{id, ownerID}
	plan.Orders = []orderTerm{{Column: "name"}, {Column: "id", Descending: true}}
	expanded := fusionProjection(page)
	if expanded == nil || len(expanded.Columns) != 3 || expanded.Columns[2].Name != "name" || len(plan.Columns) != 2 {
		t.Fatalf("hidden order column must be captured in its own projection: %+v", expanded)
	}
	plan.Limit = nil
	capture()
	if fuseAuthenticatedQuery(snap, page) != nil {
		t.Fatal("unbounded full association preloads should retain set-based loading")
	}
}
