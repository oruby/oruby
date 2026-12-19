package codegen

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
)

func TestCapturedRailsSQLBinding(t *testing.T) {
	product := snapshot.Model{Name: "Product", TableName: "products", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "supplier_id", Type: "integer"}, {Name: "name", Type: "string"}}}
	supplier := snapshot.Model{Name: "Supplier", TableName: "suppliers", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "name", Type: "string"}}}
	assoc := &snapshot.Association{Name: "supplier", Macro: "belongs_to", ClassName: "Supplier", ForeignKey: "supplier_id"}
	plan := &queryPlan{Model: &product, Columns: product.Columns, Orders: []orderTerm{{Column: "id"}},
		Filters: []queryFilter{{Column: "name", Value: queryInput{Name: "name", Type: "string"}}}, LimitParam: "limit",
		Associations: []associationPlan{{Association: assoc, Columns: supplier.Columns}}}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{product, supplier}}
	spec := querySpec(snap, plan)
	if len(spec.Associations) != 1 || spec.Associations[0].Table != "suppliers" || spec.Limit == nil ||
		spec.Limit.Input == nil || *spec.Limit.Input != 1 {
		t.Fatalf("unexpected query specification: %+v", spec)
	}
	if querySpec(snap, plan).Key != spec.Key {
		t.Fatal("unstable query fingerprint")
	}
	filter, limit := 0, 1
	snap.Queries = map[string]snapshot.CapturedQuery{spec.Key: {
		SQL:   "SELECT from_rails WHERE filter=$1 AND literal=$2 LIMIT $3",
		Binds: []snapshot.CapturedBind{{Input: &filter}, {Value: json.RawMessage("9223372036854775807")}, {Input: &limit}},
	}}
	sql, args, ok := railsQuery(snap, plan)
	if !ok || sql != "SELECT from_rails WHERE filter=$1 AND literal=$2 LIMIT $3" ||
		args != ", input0, int64(9223372036854775807), input1" {
		t.Fatalf("%q %q %v", sql, args, ok)
	}
	var source bytes.Buffer
	emitQuery(&source, snap, &compiledPage{name: "products", plan: plan})
	for _, want := range []string{"SELECT from_rails", "db.Query(ctx, productsSQL, input0, int64(9223372036854775807), input1)",
		"record.Supplier = &IbisSupplier{}", "&record.Supplier.ID, &record.Supplier.Name"} {
		if !strings.Contains(source.String(), want) {
			t.Fatalf("missing %q in %s", want, source.String())
		}
	}
	// A new projection must not reuse a captured statement with a different
	// result shape or bind recipe.
	plan.Columns = plan.Columns[:1]
	if _, _, ok := railsQuery(snap, plan); ok {
		t.Fatal("stale query template accepted")
	}
}
