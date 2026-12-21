package codegen

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func relationMethod(t *testing.T, name string, symbols []string, code []byte, pool ...pure.PoolValue) snapshot.Method {
	t.Helper()
	vm := pure.MrbOpen()
	defer vm.Close()
	syms := make([]pure.MrbSym, len(symbols))
	for i, symbol := range symbols {
		syms[i] = vm.Intern(symbol)
	}
	irep := &pure.Irep{Nlocals: 2, Nregs: 12, Syms: syms, Iseq: code, Pool: pool}
	return snapshot.Method{Name: name, RITE: base64.StdEncoding.EncodeToString(pure.DumpIrep(vm, irep, 0, ""))}
}

func TestLowerApplicationRelations(t *testing.T) {
	index := relationMethod(t, "index", []string{"Entry", "notes", "includes", "created_at", "desc", "order", "@entries"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSEND), 2, 2, 1,
		byte(pure.OpLOADSYM), 3, 3,
		byte(pure.OpLOADSYM), 4, 4,
		byte(pure.OpSEND), 2, 5, 16,
		byte(pure.OpSETIV), 2, 6,
		byte(pure.OpRETURN), 2,
	})
	find := relationMethod(t, "load_entry", []string{"Entry", "params", "id", "expect", "find", "@entry"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpSSEND), 3, 1, 0,
		byte(pure.OpLOADSYM), 4, 2,
		byte(pure.OpSEND), 3, 3, 1,
		byte(pure.OpSEND), 2, 4, 1,
		byte(pure.OpSETIV), 2, 5,
		byte(pure.OpRETURN), 2,
	})
	snap := &snapshot.Snapshot{Models: []snapshot.Model{
		{Name: "Entry", TableName: "entries", Adapter: "sqlite3", NativeRead: true, PrimaryKey: "id", Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "created_at", Type: "datetime"}}, Associations: []snapshot.Association{{Name: "notes", ClassName: "Note", Macro: "has_many", ForeignKey: "entry_id"}}},
		{Name: "Note", TableName: "notes", Adapter: "sqlite3", NativeRead: true, PrimaryKey: "id", Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "entry_id", Type: "integer"}}},
	}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQuery(vm, snap, index)
	if plan == nil || plan.Model.Name != "Entry" || plan.Assign != "@entries" || len(plan.Associations) != 1 || plan.Associations[0].Name != "notes" || len(plan.Orders) != 1 || plan.Orders[0].Column != "created_at" || !plan.Orders[0].Descending {
		t.Fatalf("unexpected index plan: %+v", plan)
	}
	plan = lowerQuery(vm, snap, find)
	if plan == nil || plan.Param != "id" || plan.Assign != "@entry" {
		t.Fatalf("unexpected lookup plan: %+v", plan)
	}
	snap.Models[0].NativeRead = false
	if lowerQuery(vm, snap, index) != nil || lowerQuery(vm, snap, find) != nil {
		t.Fatal("a model with unsupported read semantics should remain in Rails")
	}
}

func TestEmitCountOnlyQuery(t *testing.T) {
	// The emitted query uses the related schema and primary key. It never
	// loads the associated objects for a view which only reads their count.
	model := snapshot.Model{Name: "Entry", TableName: "entries", PrimaryKey: "id", Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "created_at", Type: "datetime"}}}
	target := snapshot.Model{Name: "Note", TableName: "notes", PrimaryKey: "id"}
	plan := &queryPlan{Model: &model, Associations: []associationPlan{{Association: &snapshot.Association{Name: "notes", ClassName: "Note", ForeignKey: "entry_id"}, CountOnly: true}}, Orders: []orderTerm{{Column: "created_at"}}, Columns: model.Columns[:1]}
	page := &compiledPage{name: "testPage", plan: plan}
	var out bytes.Buffer
	emitQuery(&out, &snapshot.Snapshot{Models: []snapshot.Model{model, target}}, page)
	for _, want := range []string{`SELECT \"id\", (SELECT COUNT(*) FROM \"notes\"`, `ORDER BY \"created_at\" ASC`, `rows.Scan(&record.ID, &record.ibisCountNotes)`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("generated query missing %q:\n%s", want, out.String())
		}
	}
}

func TestLowerFilteredPostgresRelation(t *testing.T) {
	method := relationMethod(t, "index", []string{"Product", "category", "where", "reviews", "offers", "includes", "price", "asc", "order", "limit", "offset", "@products"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSTRING), 4, 0,
		byte(pure.OpDEBUG), 4, 0xce, 0,
		byte(pure.OpSEND), 2, 2, 16,
		byte(pure.OpLOADSYM), 3, 3,
		byte(pure.OpLOADSYM), 4, 4,
		byte(pure.OpSEND), 2, 5, 2,
		byte(pure.OpLOADSYM), 3, 6,
		byte(pure.OpLOADSYM), 4, 7,
		byte(pure.OpSEND), 2, 8, 16,
		byte(pure.OpLOADI_2), 3,
		byte(pure.OpSEND), 2, 9, 1,
		byte(pure.OpLOADI_1), 3,
		byte(pure.OpSEND), 2, 10, 1,
		byte(pure.OpSETIV), 2, 11,
		byte(pure.OpRETURN), 2,
	}, pure.PoolValue{Type: pure.PoolStr, Str: []byte("book")})
	product := snapshot.Model{Name: "Product", TableName: "products", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		NativeRelationMethods: []string{"where", "limit", "offset"},
		Columns:               []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "category", Type: "string", ValueType: "ActiveModel::Type::String"}, {Name: "price", Type: "integer"}},
		Associations:          []snapshot.Association{{Name: "reviews", Macro: "has_many", ClassName: "Review", ForeignKey: "product_id"}, {Name: "offers", Macro: "has_many", ClassName: "Offer", ForeignKey: "product_id"}},
	}
	childColumns := []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "product_id", Type: "integer"}}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{product,
		{Name: "Review", TableName: "reviews", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, Columns: childColumns},
		{Name: "Offer", TableName: "offers", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, Columns: childColumns},
	}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQuery(vm, snap, method)
	if plan == nil || len(plan.Associations) != 2 || len(plan.Filters) != 1 || plan.Filters[0].Value != "book" || plan.Limit == nil || *plan.Limit != 2 || plan.Offset == nil || *plan.Offset != 1 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	plan.Columns = product.Columns[:1]
	for i := range plan.Associations {
		plan.Associations[i].CountOnly = true
	}
	var out bytes.Buffer
	emitQuery(&out, snap, &compiledPage{name: "products", plan: plan})
	for _, want := range []string{
		strconv.Quote(` WHERE "category" = $1 ORDER BY "price" ASC LIMIT 2 OFFSET 1`)[1:],
		"record.ibisCountReviews", "record.ibisCountOffers", `db.Query(ctx, productsSQL, "book")`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q:\n%s", want, out.String())
		}
	}
	snap.Models[0].NativeRelationMethods = nil
	if lowerQuery(vm, snap, method) != nil {
		t.Fatal("uncaptured relation method should fall back")
	}
}

func TestLowerDynamicRelation(t *testing.T) {
	method := relationMethod(t, "search", []string{"Product", "category", "params", "expect", "where", "price", "asc", "id", "desc", "order", "limit", "offset", "to_i", "@products"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSSEND), 4, 2, 0,
		byte(pure.OpLOADSYM), 5, 1,
		byte(pure.OpSEND), 4, 3, 1,
		byte(pure.OpSEND), 2, 4, 16,
		byte(pure.OpLOADSYM), 3, 5,
		byte(pure.OpLOADSYM), 4, 6,
		byte(pure.OpLOADSYM), 5, 7,
		byte(pure.OpLOADSYM), 6, 8,
		byte(pure.OpSEND), 2, 9, 32,
		byte(pure.OpSSEND), 3, 2, 0,
		byte(pure.OpLOADSYM), 4, 10,
		byte(pure.OpSEND), 3, 3, 1,
		byte(pure.OpSEND0), 3, 12,
		byte(pure.OpSEND), 2, 10, 1,
		byte(pure.OpSSEND), 3, 2, 0,
		byte(pure.OpLOADSYM), 4, 11,
		byte(pure.OpGETIDX), 3,
		byte(pure.OpSEND0), 3, 12,
		byte(pure.OpSEND), 2, 11, 1,
		byte(pure.OpSETIV), 2, 13,
		byte(pure.OpRETURN), 2,
	})
	model := snapshot.Model{Name: "Product", TableName: "products", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		NativeRelationMethods: []string{"where", "limit", "offset"}, Columns: []snapshot.Column{
			{Name: "id", Type: "integer"}, {Name: "category", Type: "string", ValueType: "ActiveModel::Type::String"}, {Name: "price", Type: "integer"},
		}}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{model}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQuery(vm, snap, method)
	if plan == nil || len(plan.Orders) != 2 || len(plan.inputs()) != 3 {
		t.Fatalf("unexpected query plan: %+v", plan)
	}
	plan.Columns = model.Columns[:1]
	var out bytes.Buffer
	emitQuery(&out, snap, &compiledPage{name: "products", plan: plan})
	for _, want := range []string{
		`WHERE \"category\" = $1 ORDER BY \"price\" ASC, \"id\" DESC LIMIT $2 OFFSET $3`,
		"input0 string, input1 int64, input2 int64",
		"db.Query(ctx, productsSQL, input0, input1, input2)",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q:\n%s", want, out.String())
		}
	}
	snap.Models[0].NativeRelationMethods = []string{"where", "limit"}
	if lowerQuery(vm, snap, method) != nil {
		t.Fatal("overridden offset must use Rails")
	}
}

func TestLowerKaminariPagination(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	method := compiledTestMethod(t, vm, `
		class ArticlesPaginatedController
			def index
				@articles = Article.order(created_at: :desc).page(params[:page]).per(12)
			end
		end
	`, "ArticlesPaginatedController", "index")
	method.TopLevelConstants = true

	model := snapshot.Model{
		Name: "Article", TableName: "articles", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		NativeRelationMethods: []string{"order"},
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "created_at", Type: "datetime"},
		},
	}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{model}}
	plan := lowerQuery(vm, snap, method)
	if plan == nil || plan.Limit == nil || *plan.Limit != 12 || plan.OffsetParam != "page" || plan.PageLimit != 12 {
		t.Fatalf("unexpected pagination plan: %+v", plan)
	}
}
