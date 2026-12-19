package codegen

import (
	"bytes"
	"go/format"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
)

func TestPostgresAssociationBatchGeneration(t *testing.T) {
	parent := snapshot.Model{Name: "Entry", TableName: "entries", PrimaryKey: "id", Adapter: "postgresql", Columns: []snapshot.Column{{Name: "id", Type: "integer"}}}
	note := snapshot.Model{Name: "Note", TableName: "notes", PrimaryKey: "id", Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "entry_id", Type: "integer"}}}
	tag := snapshot.Model{Name: "Tag", TableName: "tags", PrimaryKey: "id", Columns: note.Columns}
	count := snapshot.Model{Name: "Visit", TableName: "visits", PrimaryKey: "id"}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{parent, note, tag, count}}
	plan := &queryPlan{Model: &parent, Columns: parent.Columns, Param: "id", Associations: []associationPlan{
		{Association: &snapshot.Association{Name: "notes", ClassName: "Note", Macro: "has_many", ForeignKey: "entry_id"}, Columns: note.Columns},
		{Association: &snapshot.Association{Name: "visits", ClassName: "Visit", Macro: "has_many", ForeignKey: "entry_id"}, CountOnly: true},
		{Association: &snapshot.Association{Name: "tags", ClassName: "Tag", Macro: "has_many", ForeignKey: "entry_id"}, Columns: tag.Columns},
	}}
	page := &compiledPage{name: "entries", plan: plan}
	generate := func() string {
		var b bytes.Buffer
		b.WriteString("package main\n")
		emitQuery(&b, snap, page)
		formatted, err := format.Source(b.Bytes())
		if err != nil {
			t.Fatalf("invalid generated loader: %v\n%s", err, b.String())
		}
		return string(formatted)
	}
	if got := plan.postgresBatchSize(); got != 3 {
		t.Fatalf("primary-key batch size = %d", got)
	}
	detail := generate()
	for _, want := range []string{"batch.Queue(entriesSQL, id)", "batch.Queue(entriesChildrenSQL0, id)", "batch.Queue(entriesChildrenSQL2, id)", "results := db.SendBatch(ctx, &batch)", "closeErr := results.Close()", "err = closeErr", "if len(records) != 1", "records[0].Notes", "records[0].Tags"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("missing %q in detail loader:\n%s", want, detail)
		}
	}
	if strings.Contains(detail, "batch.Queue(entriesChildrenSQL1") || strings.Contains(detail, "db.Query(ctx") {
		t.Fatal("detail loader should batch only full association queries and the parent")
	}

	// A scoped primary-key lookup must authorize the parent before
	// requesting any child data. The independent child queries still batch.
	plan.Filters = []queryFilter{{Column: "owner_id", Value: queryInput{Name: "Viewer.account.id", Type: "int64", Current: true}}}
	if got := plan.postgresBatchSize(); got != 2 {
		t.Fatalf("scoped detail batch size = %d", got)
	}
	scoped := generate()
	guard := strings.Index(scoped, "if len(records) != 1")
	childLoad := strings.Index(scoped, "batch.Queue(entriesChildrenSQL0, id)")
	if guard < 0 || childLoad <= guard || strings.Contains(scoped, "batch.Queue(entriesSQL") ||
		!strings.Contains(scoped, "db.Query(ctx, entriesSQL, id, input0)") {
		t.Fatalf("scoped loader must establish the parent before batching children:\n%s", scoped)
	}
	plan.Filters = nil

	plan.Param = ""
	plan.Orders = []orderTerm{{Column: "id"}}
	if got := plan.postgresBatchSize(); got != 2 {
		t.Fatalf("collection batch size = %d", got)
	}
	collection := generate()
	for _, want := range []string{"rows, err := db.Query(ctx, entriesSQL)", "if len(records) == 0", "ids := make([]int64, len(records))", "indexes := make(map[int64]int, len(records))", "= ANY($1)", "results := db.SendBatch(ctx, &batch)", "indexes[child.EntryID]", "records[i].Notes", "records[i].Tags"} {
		if !strings.Contains(collection, want) {
			t.Fatalf("missing %q in collection loader:\n%s", want, collection)
		}
	}
	if strings.Count(collection, "indexes :=") != 1 || strings.Count(collection, "batch.Queue(") != 2 {
		t.Fatal("child batches should share the parent ID index")
	}

	// A single dependent collection query gets no round-trip savings.
	plan.Associations = plan.Associations[:2]
	if got := plan.postgresBatchSize(); got != 0 {
		t.Fatalf("single collection load batch size = %d", got)
	}
	if strings.Contains(generate(), "SendBatch") {
		t.Fatal("single collection query should stay direct")
	}
	plan.Param = "id"
	if got := plan.postgresBatchSize(); got != 2 {
		t.Fatalf("single detail association batch size = %d", got)
	}
	parent.Adapter = "sqlite3"
	if got := plan.postgresBatchSize(); got != 0 || strings.Contains(generate(), "SendBatch") {
		t.Fatal("SQLite should retain its prepared-statement path")
	}
}
