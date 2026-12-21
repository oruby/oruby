package codegen

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type pollPlan struct {
	query        *queryPlan
	cacheControl string
	fusedSQL     string
	fusedArgs    []string
	fusedFields  sqlProjection
}

const pollAggregateExpr = "COUNT(*), COALESCE(MAX(id), 0)"

// lowerPollAction recognizes the standard Rails conditional JSON stats/polling
// endpoint:
//
//	stats = Current.user.<assoc>.pluck(Arel.sql("COUNT(*), COALESCE(MAX(id), 0)")).first
//	...
//	response.headers["Cache-Control"] = "private, no-cache"
//	if stale?(etag: etag, public: false)
//	  render json: { unread: count > 0, count: count, last_id: max_id }
//	end
func lowerPollAction(vm *pure.MrbState, snap *snapshot.Snapshot, auth *authPlan, action snapshot.Method) *pollPlan {
	if auth == nil || !action.TopLevelConstants {
		return nil
	}
	d, rawOps := decodeOuterIrepOps(vm, action)
	if d == nil || len(rawOps) < 15 {
		return nil
	}
	ops := make([]pure.Insn, 0, len(rawOps))
	for _, op := range rawOps {
		if op.Op != pure.OpDEBUG {
			ops = append(ops, op)
		}
	}
	for _, op := range ops {
		switch op.Op {
		case pure.OpSETIV, pure.OpSETGV, pure.OpSETCV, pure.OpSETCONST, pure.OpLAMBDA, pure.OpBLOCK:
			return nil
		}
	}
	syms := map[string]bool{}
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		syms[sym] = true
		switch sym {
		case "params", "session", "cookies", "redirect_to", "head",
			"save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete":
			return nil
		}
	}
	for _, req := range []string{"pluck", "first", "Arel", "sql", "response", "headers", "stale?", "etag", "public", "render", "json", "unread", "count", "last_id"} {
		if !syms[req] {
			return nil
		}
	}
	hasAgg := false
	cacheControl := ""
	for i, p := range d.irep.Pool {
		if p.Type != pure.PoolStr && p.Type != pure.PoolSStr {
			continue
		}
		s := string(p.Str)
		if s == pollAggregateExpr {
			hasAgg = true
		}
		if s == "Cache-Control" && i+1 < len(d.irep.Pool) {
			next := d.irep.Pool[i+1]
			if next.Type == pure.PoolStr || next.Type == pure.PoolSStr {
				val := string(next.Str)
				if strings.HasPrefix(val, "private") {
					cacheControl = val
				}
			}
		}
	}
	if !hasAgg || cacheControl == "" {
		return nil
	}

	bindings := auth.bindings(snap)
	contextKey := ""
	assocName := ""
	for i := 0; i+2 < len(ops); i++ {
		if ops[i].Op == pure.OpGETCONST {
			reg := ops[i].A
			key := d.symbol(ops[i].B) + "." + d.symbol(ops[i+1].B)
			if _, ok := bindings[key]; ok && d.call(ops[i+1], reg, d.symbol(ops[i+1].B), 0) &&
				d.call(ops[i+2], reg, d.symbol(ops[i+2].B), 0) {
				contextKey = key
				assocName = d.symbol(ops[i+2].B)
				break
			}
		} else if d.selfCall(ops[i], ops[i].A) {
			reg := ops[i].A
			key := d.symbol(ops[i].B)
			if strings.HasPrefix(key, "current_") {
				if _, ok := bindings[key]; ok && d.call(ops[i+1], reg, d.symbol(ops[i+1].B), 0) {
					contextKey = key
					assocName = d.symbol(ops[i+1].B)
					break
				}
			}
		}
	}
	if contextKey == "" || assocName == "" {
		return nil
	}
	b := bindings[contextKey]
	if b.model == nil {
		return nil
	}
	assoc := associationByName(b.model, assocName)
	if assoc == nil || assoc.Macro != "has_many" || assoc.Polymorphic {
		return nil
	}
	target := modelByName(snap, assoc.ClassName)
	if target == nil || target.Adapter != b.model.Adapter {
		return nil
	}
	if auth.input(snap, queryInput{Name: contextKey + "." + b.model.PrimaryKey, Type: "int64", Current: true}) == "" {
		return nil
	}
	return &pollPlan{
		query: &queryPlan{
			Model: target,
			Source: &relationSource{
				Owner:       b.model,
				Association: assoc.Name,
				ID:          queryInput{Name: contextKey + "." + b.model.PrimaryKey, Type: "int64", Current: true},
			},
			Aggregate:     pollAggregateExpr,
			DefaultScoped: true,
			Complex:       true,
		},
		cacheControl: cacheControl,
	}
}

func fusePollQuery(snap *snapshot.Snapshot, page *compiledPage) bool {
	if page.poll == nil || page.auth == nil || page.auth.query.Model.Adapter != "postgresql" {
		return false
	}
	for _, model := range snap.Models {
		if model.TableName == "ibis_identity" || model.TableName == "ibis_context_rows" {
			return false
		}
	}
	f := &fusedQuery{}
	identitySource, contextAlias, ok := f.composeFusedContext(snap, page)
	if !ok {
		return false
	}
	pollSQL, ok := f.composeCapturedRelation(snap, page.auth, page.poll.query, "", "", projectionReferences(f.identity, contextAlias))
	if !ok {
		return false
	}
	page.poll.fusedSQL = identitySource + "SELECT " + contextAlias + ".*, ibis_agg.c0, ibis_agg.c1 FROM " + contextAlias + " JOIN LATERAL (" + pollSQL + ") AS ibis_agg(c0, c1) ON true"
	page.poll.fusedArgs = f.args
	page.poll.fusedFields = f.identity
	return true
}

func emitPollLoader(b *bytes.Buffer, snap *snapshot.Snapshot, page *compiledPage) {
	poll := page.poll
	if poll.fusedSQL != "" {
		fmt.Fprintf(b, "const %sPollSQL = %q\n", page.name, poll.fusedSQL)
		fmt.Fprintf(b, "func %sPollLoad(ctx context.Context, db *ibisdb.Pool, identityID int64) (identity %s, count int64, maxID int64, err error) {\n",
			page.name, modelType(page.auth.query.Model.Name))
		for _, init := range poll.fusedFields.init {
			fmt.Fprintln(b, init)
		}
		scan := append(poll.fusedFields.scan(), "&count", "&maxID")
		fmt.Fprintf(b, "err = db.QueryRow(ctx, %sPollSQL, %s).Scan(%s)\nreturn identity, count, maxID, err\n}\n",
			page.name, strings.Join(poll.fusedArgs, ", "), strings.Join(scan, ", "))
		return
	}
	sqlText, args, _ := railsQuery(snap, poll.query)
	fmt.Fprintf(b, "const %sPollSQL = %q\n", page.name, sqlText)
	if poll.query.Model.Adapter == "postgresql" {
		fmt.Fprintf(b, "func %sPollLoad(ctx context.Context, db *ibisdb.Pool, input0 int64) (count int64, maxID int64, err error) {\n", page.name)
		fmt.Fprintf(b, "err = db.QueryRow(ctx, %sPollSQL%s).Scan(&count, &maxID)\nreturn count, maxID, err\n}\n", page.name, args)
		return
	}
	fmt.Fprintf(b, "func %sPollLoad(ctx context.Context, stmt *sql.Stmt, input0 int64) (count int64, maxID int64, err error) {\n", page.name)
	fmt.Fprintf(b, "err = stmt.QueryRowContext(ctx%s).Scan(&count, &maxID)\nreturn count, maxID, err\n}\n", args)
}
