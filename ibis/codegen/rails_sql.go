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
func BuildSpecs(snap *snapshot.Snapshot) ([]snapshot.QuerySpec, []snapshot.HelperSpec, []snapshot.TranslationSpec) {
	pages, _ := analyzePages(snap, nil, true)
	var queries []snapshot.QuerySpec
	var helpers []snapshot.HelperSpec
	var translations []snapshot.TranslationSpec
	seenTranslations := map[snapshot.TranslationSpec]bool{}
	seenQueries, seenHelpers := map[string]bool{}, map[string]bool{}
	addQuery := func(plan *queryPlan) {
		spec := querySpec(snap, plan)
		if !seenQueries[spec.Key] {
			queries = append(queries, spec)
			seenQueries[spec.Key] = true
		}
	}
	for _, page := range pages {
		if page.auth != nil {
			for _, record := range page.auth.records() {
				addQuery(record.query)
			}
			for _, guard := range page.auth.guards {
				for _, term := range guard.terms {
					if term.query != nil {
						addQuery(term.query)
					}
				}
			}
		}
		if page.plan.readsDB() {
			addQuery(page.plan)
		}
		if page.poll != nil {
			addQuery(page.poll.query)
		}
		if expanded := fusionProjection(page); expanded != nil && expanded != page.plan {
			addQuery(expanded)
		}
		if page.locale != nil {
			for _, spec := range page.locale.specs() {
				if !seenTranslations[spec] {
					translations = append(translations, spec)
					seenTranslations[spec] = true
				}
			}
		}
		for _, spec := range page.helpers {
			if !seenHelpers[spec.Key] {
				helpers = append(helpers, spec)
				seenHelpers[spec.Key] = true
			}
		}
	}
	return queries, helpers, translations
}

func querySpec(snap *snapshot.Snapshot, plan *queryPlan) snapshot.QuerySpec {
	spec := relationSpec(snap, plan, plan.inputs())
	data, err := json.Marshal(spec)
	if err != nil {
		panic(err) // all query operands are known scalar values
	}
	sum := sha256.Sum256(data)
	spec.Key = hex.EncodeToString(sum[:])
	return spec
}

func relationSpec(snap *snapshot.Snapshot, plan *queryPlan, inputs []queryInput) snapshot.QuerySpec {
	spec := snapshot.QuerySpec{Model: plan.Model.Name, Table: plan.Model.TableName, PrimaryKey: plan.Model.PrimaryKey, Adapter: plan.Model.Adapter, Exists: plan.Exists, ExistsDirect: plan.ExistsDirect, DefaultScoped: plan.DefaultScoped, Aggregate: plan.Aggregate}
	value := func(v any) snapshot.QueryValue {
		if child, ok := v.(*queryPlan); ok {
			subquery := relationSpec(snap, child, inputs)
			return snapshot.QueryValue{Subquery: &subquery}
		}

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
	if plan.Source != nil {
		spec.Source = &snapshot.QuerySource{Model: plan.Source.Owner.Name, Association: plan.Source.Association, ID: value(plan.Source.ID)}
	}
	if len(plan.Columns) != 0 {
		for _, col := range plan.Columns {
			spec.Columns = append(spec.Columns, col.Name)
		}
	} else {
		spec.Columns = []string{}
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
		spec.Filters = append(spec.Filters, snapshot.QueryCondition{Table: f.Table, Column: f.Column, Value: value(f.Value)})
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
	if plan.UsesScopes || plan.Complex {
		for _, step := range plan.Steps {
			operation := snapshot.QueryStep{Name: step.Name, Scope: step.Scope, Joins: step.Joins}
			for _, filter := range step.Filters {
				operation.Filters = append(operation.Filters, snapshot.QueryCondition{Table: filter.Table, Column: filter.Column, Value: value(filter.Value)})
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
		if plan.UsesScopes || plan.Complex {
			spec.Steps = append(spec.Steps, snapshot.QueryStep{Name: "where", Filters: []snapshot.QueryCondition{filter}})
		}
	}
	return spec
}

// railsQuery returns the authoritative captured SQL and generated Go binding
// expressions when Rails successfully compiled this exact projection.
func railsQuery(snap *snapshot.Snapshot, plan *queryPlan) (string, string, bool) {
	captured, args, ok := railsQueryBindings(snap, plan)
	if !ok {
		return "", "", false
	}
	argument := ""
	for _, arg := range args {
		argument += ", " + arg
	}
	return captured.SQL, argument, true
}

// railsQueryBindings retains each binding as a separate expression so query
// composition can consume positions without parsing Go literals.
func railsQueryBindings(snap *snapshot.Snapshot, plan *queryPlan) (snapshot.CapturedQuery, []string, bool) {
	captured, exists := snap.Queries[querySpec(snap, plan).Key]
	if !exists || captured.SQL == "" || captured.Error != "" {
		return snapshot.CapturedQuery{}, nil, false
	}
	var args []string
	inputs := plan.inputs()
	used := map[int]bool{}
	for _, bind := range captured.Binds {
		if bind.Input != nil {
			index := *bind.Input
			if index == -1 && plan.Param != "" {
				args = append(args, "id")
			} else if index >= 0 && index < len(inputs) {
				args = append(args, fmt.Sprintf("input%d", index))
			} else {
				return snapshot.CapturedQuery{}, nil, false
			}
			used[index] = true
			continue
		}
		raw := string(bind.Value)
		switch {
		case raw == "null":
			args = append(args, "nil")
		case raw == "true" || raw == "false":
			args = append(args, raw)
		case strings.HasPrefix(raw, `"`):
			var v string
			if json.Unmarshal(bind.Value, &v) != nil {
				return snapshot.CapturedQuery{}, nil, false
			}
			args = append(args, strconv.Quote(v))
		default:
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return snapshot.CapturedQuery{}, nil, false
			}
			args = append(args, fmt.Sprintf("int64(%d)", v))
		}
	}
	if plan.Param != "" && !used[-1] {
		return snapshot.CapturedQuery{}, nil, false
	}
	for i := range inputs {
		if !used[i] {
			return snapshot.CapturedQuery{}, nil, false
		}
	}
	return captured, args, true
}

func queryCaptureIssue(snap *snapshot.Snapshot, plan *queryPlan) string {
	if captured, ok := snap.Queries[querySpec(snap, plan).Key]; ok {
		return captured.Error
	}
	return snap.QueryCaptureError
}
