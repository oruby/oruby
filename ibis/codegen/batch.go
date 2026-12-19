package codegen

import (
	"bytes"
	"fmt"

	"github.com/oruby/oruby/ibis/snapshot"
)

func postgresCollectionSQL(target *snapshot.Model, assoc associationPlan) string {
	return selectSQL(target, assoc.Columns, "") + " WHERE " + quoteSQL(assoc.ForeignKey) +
		" = ANY($1) ORDER BY " + quoteSQL(target.PrimaryKey) + " ASC"
}

// emitPostgresBatchLoader groups independent read-only queries on a single
// pooled PostgreSQL connection. Each result set retains its existing typed
// projection and order. The named return propagates any error reported while
// draining or closing the batch, before the native handler writes a response.
func emitPostgresBatchLoader(b *bytes.Buffer, snap *snapshot.Snapshot, page *compiledPage, inputDecls, argument, recordInit, extraScan string) {
	plan := page.plan
	fmt.Fprintf(b, "func %sLoad(ctx context.Context, db *ibisdb.Pool, id int64%s) (records []%s, err error) {\n", page.name, inputDecls, modelType(plan.Model.Name))
	batchParent := plan.Param != "" && len(plan.Filters) == 0
	if batchParent {
		b.WriteString("var batch ibisdb.Batch\n")
		fmt.Fprintf(b, "batch.Queue(%sSQL%s)\n", page.name, argument)
		for i, assoc := range plan.Associations {
			if assoc.Macro == "has_many" && !assoc.CountOnly {
				fmt.Fprintf(b, "batch.Queue(%sChildrenSQL%d, id)\n", page.name, i)
			}
		}
		emitBatchStart(b)
		b.WriteString("rows, err := results.Query(); if err != nil { return nil, err }; defer rows.Close()\n")
	} else {
		fmt.Fprintf(b, "rows, err := db.Query(ctx, %sSQL%s); if err != nil { return nil, err }; defer rows.Close()\n", page.name, argument)
	}
	emitParentRows(b, plan, recordInit, extraScan)
	if plan.Param != "" {
		b.WriteString("if len(records) != 1 { return records, nil }\n")
		if !batchParent {
			b.WriteString("var batch ibisdb.Batch\n")
			for i, assoc := range plan.Associations {
				if assoc.Macro == "has_many" && !assoc.CountOnly {
					fmt.Fprintf(b, "batch.Queue(%sChildrenSQL%d, id)\n", page.name, i)
				}
			}
			emitBatchStart(b)
		}
	} else {
		// Collection association queries require the actual parent IDs. Once
		// loaded, their child queries have independent inputs and can be batched.
		b.WriteString("if len(records) == 0 { return records, nil }\n")
		pk := goIdent(plan.Model.PrimaryKey)
		fmt.Fprintf(b, "ids := make([]int64, len(records)); indexes := make(map[int64]int, len(records)); for i := range records { ids[i] = records[i].%s; indexes[records[i].%s] = i }\nvar batch ibisdb.Batch\n", pk, pk)
		for _, assoc := range plan.Associations {
			if assoc.Macro == "has_many" && !assoc.CountOnly {
				fmt.Fprintf(b, "batch.Queue(%q, ids)\n", postgresCollectionSQL(modelByName(snap, assoc.ClassName), assoc))
			}
		}
		emitBatchStart(b)
	}
	for _, assoc := range plan.Associations {
		if assoc.Macro != "has_many" || assoc.CountOnly {
			continue
		}
		field := goIdent(assoc.Name)
		fmt.Fprintf(b, `{
children, err := results.Query(); if err != nil { return nil, err }; defer children.Close()
for children.Next() { var child %s; if err := children.Scan(%s); err != nil { return nil, err }
`, modelType(assoc.ClassName), scanArguments(assoc.Columns, "child"))
		if plan.Param != "" {
			fmt.Fprintf(b, "records[0].%s = append(records[0].%s, child); records[0].ibisCount%s++\n", field, field, field)
		} else {
			fmt.Fprintf(b, "if i, ok := indexes[child.%s]; ok { records[i].%s = append(records[i].%s, child); records[i].ibisCount%s++ }\n", goIdent(assoc.ForeignKey), field, field, field)
		}
		b.WriteString("}; if err := children.Err(); err != nil { return nil, err }; children.Close()\n}\n")
	}
	b.WriteString("return records, nil\n}\n")
}

func emitBatchStart(b *bytes.Buffer) {
	b.WriteString(`results := db.SendBatch(ctx, &batch)
defer func() { if closeErr := results.Close(); err == nil && closeErr != nil { records = nil; err = closeErr } }()
`)
}
