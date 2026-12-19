package codegen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
)

// BuildSpecs analyzes routes once inside the initialized capture process.
// Rails compiles the distinct typed queries and helper invocation shapes.
func BuildSpecs(snap *snapshot.Snapshot) ([]snapshot.QuerySpec, []snapshot.HelperSpec) {
	pages, _ := analyzePages(snap, nil, true)
	var queries []snapshot.QuerySpec
	var helpers []snapshot.HelperSpec
	seenQueries, seenHelpers := map[string]bool{}, map[string]bool{}
	for _, page := range pages {
		if page.auth != nil {
			spec := querySpec(snap, page.auth.query)
			if !seenQueries[spec.Key] {
				queries = append(queries, spec)
				seenQueries[spec.Key] = true
			}
		}
		if page.plan.readsDB() {
			spec := querySpec(snap, page.plan)
			if !seenQueries[spec.Key] {
				queries = append(queries, spec)
				seenQueries[spec.Key] = true
			}
		}
		for _, spec := range page.helpers {
			if !seenHelpers[spec.Key] {
				helpers = append(helpers, spec)
				seenHelpers[spec.Key] = true
			}
		}
	}
	return queries, helpers
}

func querySpec(snap *snapshot.Snapshot, plan *queryPlan) snapshot.QuerySpec {
	spec := snapshot.QuerySpec{Model: plan.Model.Name, Table: plan.Model.TableName, PrimaryKey: plan.Model.PrimaryKey, Adapter: plan.Model.Adapter}
	inputs := plan.inputs()
	value := func(v any) snapshot.QueryValue {
		if in, ok := v.(queryInput); ok {
			for i, p := range inputs {
				if p == in {
					index := i
					return snapshot.QueryValue{Input: &index, Type: in.Type}
				}
			}
			panic("missing query input")
		}
		return snapshot.QueryValue{Literal: v}
	}
	for _, col := range plan.Columns {
		spec.Columns = append(spec.Columns, col.Name)
	}
	for _, assoc := range plan.Associations {
		target := modelByName(snap, assoc.ClassName)
		a := snapshot.QueryAssociation{Macro: assoc.Macro, Table: target.TableName, ForeignKey: assoc.ForeignKey,
			PrimaryKey: target.PrimaryKey, CountOnly: assoc.CountOnly}
		for _, col := range assoc.Columns {
			a.Columns = append(a.Columns, col.Name)
		}
		spec.Associations = append(spec.Associations, a)
	}
	for _, f := range plan.Filters {
		spec.Filters = append(spec.Filters, snapshot.QueryCondition{Column: f.Column, Value: value(f.Value)})
	}
	for _, o := range plan.Orders {
		spec.Orders = append(spec.Orders, snapshot.QueryOrder{Column: o.Column, Descending: o.Descending})
	}
	if plan.Limit != nil {
		v := value(*plan.Limit)
		spec.Limit = &v
	} else if plan.LimitParam != "" {
		v := value(queryInput{Name: plan.LimitParam, Type: "int64", Nonnegative: true})
		spec.Limit = &v
	}
	if plan.Offset != nil {
		v := value(*plan.Offset)
		spec.Offset = &v
	} else if plan.OffsetParam != "" {
		v := value(queryInput{Name: plan.OffsetParam, Type: "int64", Nonnegative: true})
		spec.Offset = &v
	}
	if plan.UsesScopes {
		for _, step := range plan.Steps {
			operation := snapshot.QueryStep{Name: step.Name, Scope: step.Scope}
			for _, filter := range step.Filters {
				operation.Filters = append(operation.Filters, snapshot.QueryCondition{Column: filter.Column, Value: value(filter.Value)})
			}
			for _, order := range step.Orders {
				operation.Orders = append(operation.Orders, snapshot.QueryOrder{Column: order.Column, Descending: order.Descending})
			}
			if step.Value != nil {
				v := value(step.Value)
				operation.Value = &v
			}
			for _, arg := range step.Args {
				operation.Args = append(operation.Args, value(arg))
			}
			spec.Steps = append(spec.Steps, operation)
		}
	}
	if plan.Param != "" {
		index := -1
		filter := snapshot.QueryCondition{Column: plan.Model.PrimaryKey,
			Value: snapshot.QueryValue{Input: &index, Type: "int64"}}
		spec.Filters = append(spec.Filters, filter)
		if plan.UsesScopes {
			spec.Steps = append(spec.Steps, snapshot.QueryStep{Name: "where", Filters: []snapshot.QueryCondition{filter}})
		}
	}
	data, err := json.Marshal(spec)
	if err != nil {
		panic(err)
	} // all query operands are known scalar values
	sum := sha256.Sum256(data)
	spec.Key = hex.EncodeToString(sum[:])
	return spec
}

// railsQuery returns the authoritative captured SQL and generated Go binding
// expressions when Rails successfully compiled this exact projection.
func railsQuery(snap *snapshot.Snapshot, plan *queryPlan) (string, string, bool) {
	if len(snap.Queries) == 0 {
		return "", "", false
	}
	captured, exists := snap.Queries[querySpec(snap, plan).Key]
	if !exists || captured.SQL == "" || captured.Error != "" {
		return "", "", false
	}
	var args strings.Builder
	inputs := plan.inputs()
	used := map[int]bool{}
	for _, bind := range captured.Binds {
		if bind.Input != nil {
			index := *bind.Input
			if index == -1 && plan.Param != "" {
				args.WriteString(", id")
			} else if index >= 0 && index < len(inputs) {
				fmt.Fprintf(&args, ", input%d", index)
			} else {
				return "", "", false
			}
			used[index] = true
			continue
		}
		raw := string(bind.Value)
		switch {
		case raw == "null":
			args.WriteString(", nil")
		case raw == "true" || raw == "false":
			args.WriteString(", " + raw)
		case strings.HasPrefix(raw, `"`):
			var v string
			if json.Unmarshal(bind.Value, &v) != nil {
				return "", "", false
			}
			args.WriteString(", " + strconv.Quote(v))
		default:
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return "", "", false
			}
			fmt.Fprintf(&args, ", int64(%d)", v)
		}
	}
	if plan.Param != "" && !used[-1] {
		return "", "", false
	}
	for i := range inputs {
		if !used[i] {
			return "", "", false
		}
	}
	return captured.SQL, args.String(), true
}

func queryCaptureIssue(snap *snapshot.Snapshot, plan *queryPlan) string {
	if captured, ok := snap.Queries[querySpec(snap, plan).Key]; ok {
		return captured.Error
	}
	return snap.QueryCaptureError
}
