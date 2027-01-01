package pure

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

// The shortcuts' variants for Rails 8.2, tested on the mini Rails of the
// other tests with what 8.2 changed.

// TestArelRails82: a model's table has no name of its own, an empty OR is
// 1=0, and an attribute may wrap the values of an IN list in SQL.
func TestArelRails82(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Arel: 0})
	src := replaceAll(t, miniArel,
		"MAJOR = 8; MINOR = 1", "MAJOR = 8; MINOR = 2",
		`    attr_accessor :name
    attr_reader :table_alias
    def initialize(name, as: nil) = (@name = name; @table_alias = as)
`, `    attr_reader :table_alias, :klass
    def initialize(name = nil, as: nil, klass: nil) = (@name = name; @table_alias = as; @klass = klass; freeze)
    def name = @name || @klass&.table_name
`,
		`def visit_Arel_Nodes_Or(o, c) = inject_join(o.children, c, " OR ")`,
		`def visit_Arel_Nodes_Or(o, c) = o.children.empty? ? c << "1=0" : inject_join(o.children, c, " OR ")`,
		`          c << @connection.quote(nil)
        else
          c.add_binds(values, o.proc_for_binds, &bind_block)`, `          c << @connection.quote(nil)
        elsif o.attribute.respond_to?(:comparison_expression)
          inject_join(values.map(&o.proc_for_binds).map { |b| o.attribute.comparison_expression(b) }, c, ", ")
        else
          c.add_binds(values, o.proc_for_binds, &bind_block)`)
	src += `
class Lower < Arel::Attributes::Attribute; def comparison_expression(e) = Sum.new([e]); end
class M; class << self; attr_accessor :table_name; end; self.table_name = "ms"; end
MT = Arel::Table.new(klass: M)
MA = Arel::Table.new(klass: M, as: "m2")
def more = [
  -> { sel(MT, [MT["id"], MA["id"]]) { |s, c| c.source.right = [InnerJoin.new(MA, On.new(Equality.new(MA["id"], MT["id"])))] } },
  -> { sel(T, [T["id"]]) { |s, c| c.wheres = [Or.new([])] } },
  -> { sel(T, [T["id"]]) { |s, c| c.wheres = [Grouping.new(Or.new([lit("x"), Or.new([])]))] } },
  -> { sel(T, [T["id"]]) { |s, c| c.wheres = [And.new([])] } },
  -> { sel(T, [T["id"]]) { |s, c| c.wheres = [HomogeneousIn.new(["1", "2"], Lower.new(T, "id"), :in)] } },
  -> { sel(Arel::Table.new, [T["id"]]) },
]
out = []
[Arel::Visitors::PostgreSQL.new(Conn.new), Arel::Visitors::SQLite.new(Conn.new)].each do |v|
  4.times { out << (queries + more).map { |q| run(v, q.call) } }
  M.table_name = "renamed"
  4.times { out << more.map { |q| run(v, q.call) } }
  M.table_name = "ms"
end
`
	n0, d0 := arelCounts.fast.Load(), arelCounts.differ.Load()
	ruby, fast := runIdiomParity(t, src+"out.map(&:inspect).join(\"\\n\")\n")
	sameLines(t, ruby, fast)
	for _, want := range []string{`\"ms\".\"id\", \"m2\".\"id\" FROM \"ms\" INNER JOIN \"ms\" \"m2\" ON`, `\"renamed\".\"id\"`, `WHERE 1=0`, `(x OR 1=0)`, `IN (SUM($1), SUM($2))`} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	if n := arelCounts.fast.Load() - n0; n < 90 {
		t.Errorf("only %d queries compiled by Go", n)
	}
	if d := arelCounts.differ.Load() - d0; d != 0 {
		t.Errorf("%d shapes differed", d)
	}
}

// miniRelation82 is miniRelation as Rails 8.2 has it.
func miniRelation82(t *testing.T) string {
	return replaceAll(t, miniRelation,
		"MAJOR = 8; MINOR = 1", "MAJOR = 8; MINOR = 2",
		"    def values = @values.dup\n", "    def values = @values.dup\n    def values_for_merge = @values\n",
		"@values = o.values; @other = o)", "@values = o.values_for_merge; @other = o)",
		"        $log << :merge\n", `        $log << :merge
        return relation if values.empty? && !other.null_relation? && relation.where_clause.empty? && relation.having_clause.empty?
        return relation if values.equal?(relation.values_for_merge)
`,
		"def scope = ($log << :scope;", "def scope(routes = nil) = ($log << :scope;",
		"scope = self.scope\n", "scope = self.scope([:routes])\n",
		"def scope = super", "def scope(routes = nil) = super",
		"reflection.active_record.default_scopes.any?", "reflection.active_record.has_default_scope?",
		"    def scope_attributes? =", "    attr_accessor :own_default\n    def has_default_scope? = default_scopes.any? || !!own_default\n    def scope_attributes? =",
		`k == "b" ? T2.new : Type.new`, `{ "b" => T2, "q" => T3, "r" => T4 }.fetch(k, Type).new`,
		"class T2 < Type; end\n", `class T2 < Type; end
module ActiveRecord
  module Type; module QueryPredicates; def query_predicates? = true; end; end
  class AssociationRoute
    def initialize(pairs, more, fixed) = (@reference_pairs = pairs; @constraint_pairs = more; @fixed = fixed; freeze)
    def each_reference(&) = @reference_pairs.each(&)
    def each_constraint(&) = @constraint_pairs.each(&)
    def destination_fixed_values = @fixed
    class Reverse < AssociationRoute; end
  end
end
class T3 < Type; include ActiveRecord::Type::QueryPredicates; end
class T4 < T3; def query_predicates? = false; end
`,
		"      v = v.id if v.respond_to?(:id)\n", `      v = v.id if v.respond_to?(:id)
      return Arel::Nodes::Equality.new([:lower, a], [:lower, v]) if (ty = @table.type(a.name)).is_a?(Type::QueryPredicates) && ty.query_predicates?
`)
}

// TestRelationRails82: the merger reads the other relation's own values,
// find_target passes routes, and a type may bring its own comparison.
func TestRelationRails82(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Relations: railsparts.AssociationRoutes})
	run := replaceAll(t, relationParityRun, "def scope = ActiveRecord::Relation.new(A)", "def scope(routes = nil) = ActiveRecord::Relation.new(A)",
		"R = ActiveRecord::Reflection\n", `
4.times { $out << show { rel.where!(q: 1) } << show { rel.where!(r: 1, a: 2) } << show { rel.where!(a: 1, "q" => nil) } }
[-> { rel }, -> { rel.where!(a: 1) }, -> { rel.where!(a: 1).where!(a: 1) }, -> { rel.where!(a: 1).where!(a: 2) }, -> { rel.where!(a: 1).load! }, -> { rel.order!(:x) }].each do |m|
  l = m.call; $out << "self" << show { l.merge!(l) } << l.show
end
R = ActiveRecord::Reflection
`, "B.current = 1; loads;", "A.own_default = 1; loads; A.own_default = nil\nB.current = 1; loads;")
	m0, w0, n0, d0 := relCounts.merges.Load(), relCounts.wheres.Load(), relCounts.targets.Load(), relCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniRelation82(t)+run+"$out.join(\"\\n\")\n")
	sameLines(t, ruby, fast)
	if !strings.Contains(ruby, "Equality([:lower, a.q] [:lower, 1])") || !strings.Contains(ruby, "$r:1/T4") {
		t.Error("no type with its own comparison in the result")
	}
	m, w, n := relCounts.merges.Load()-m0, relCounts.wheres.Load()-w0, relCounts.targets.Load()-n0
	if m < 150 || w < 300 || n < 10 {
		t.Errorf("too few by Go: %d merges, %d wheres, %d loads", m, w, n)
	}
	if d := relCounts.differ.Load() - d0; d != 0 {
		t.Errorf("%d wheres differed", d)
	}
}

// TestAssociationScopeRails82: the conditions come from the association's route.
func TestAssociationScopeRails82(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Relations: railsparts.AssociationRoutes})
	scope := replaceAll(t, miniAssociationScope,
		"      def join_foreign_key = from\n", `      def join_foreign_key = from
      attr_accessor :more, :options
      def association_route_chain(origin_class: nil, destination_class: nil)
        $log << :routes
        pairs = Array(from).zip(Array(key))
        [type ? AssociationRoute::Reverse.new(pairs, more || [], { type => origin_class.polymorphic_name }) : AssociationRoute.new(pairs, more || [], {})]
      end
`,
		"def self.scope(a) = INSTANCE.scope(a)", "def self.scope(a, routes = nil) = INSTANCE.scope(a, routes)",
		"lambda { |v| v }", "lambda { |owner, c| owner.read_attr(c) }",
		"def scope(association)\n", "def scope(association, routes = nil)\n",
		"        chain = [", "        routes ||= reflection.association_route_chain(origin_class: owner.class, destination_class: klass)\n        chain = [",
		"scope.extending!(*reflection.extensions)", "scope.extending!(*reflection.extensions) unless reflection.extensions.empty?",
		"last_chain_scope(scope, chain.last, owner)", "last_chain_scope(scope, routes.first, owner)",
		"          scope.set!(:order, item.order_values | scope.order_values)\n", `          scope.set!(:order, item.order_values | scope.order_values)
          scope.set!(:fallback_order, [])
`,
		"        scope.limit!(1) unless", "        scope.set!(:fallback_order, reflection.options[:fallback_order]) if reflection.options[:fallback_order]\n        scope.limit!(1) unless",
		`        Array(reflection.join_primary_key).zip(Array(reflection.join_foreign_key)).each do |k, f|
          scope = scope.where!(k => transform_value(owner._read_attribute(f)))
        end
        scope = scope.where!(reflection.type => transform_value(owner.class.polymorphic_name)) if reflection.type
`, `        reflection.each_constraint { |f, k| scope.set!(:only, [k, @value_transformation.call(owner, f)]) }
        reflection.each_reference { |f, k| scope = scope.where!(k => @value_transformation.call(owner, f)) }
        reflection.destination_fixed_values.each { |k, v| scope = scope.where!(k => v) }
`,
		"  def initialize(h) = @h = h\n", "  def initialize(h) = @h = h\n  def read_attr(n) = _read_attribute(n)\n",
		"scope: nil, type: nil,", "scope: nil, type: nil, more: nil, fb: nil,",
		"r.extend_with = ext\n", "r.extend_with = ext; r.more = more; r.options = fb ? { fallback_order: fb } : {}\n",
		"  $out << x << y <<", "  z = show { with.scope(a, r.association_route_chain(origin_class: Owner, destination_class: m)) }\n  $out << x << y << z <<")
	run := replaceAll(t, associationScopeRun, "      try(rc, m, \"a\", :id)\n", `      try(rc, m, "a", :id)
      try(rc, m, "a", "id", more: [%w[f c]])
      try(rc, m, "a", "id", fb: [:pos])
      try(rc, m, "q", "id")
`)
	n0, d0 := relCounts.scopes.Load(), relCounts.differ.Load()
	for _, check := range []bool{false, true} {
		saved := relCheckAll
		relCheckAll = check
		ruby, fast := runIdiomParity(t, miniRelation82(t)+scope+run+"$out.join(\"\\n\")\n")
		relCheckAll = saved
		sameLines(t, ruby, fast)
		for _, want := range []string{" limit=1", "placeholder", "owner_type", "patched", "missing attribute", "kind", "includes=[] unscope=[]", "order=[] fallback_order=[]", "fallback_order=[:pos]", "only=", ":lower", "in the scope", "order=[:c]"} {
			if !strings.Contains(ruby, want) {
				t.Errorf("no %s in the result", want)
			}
		}
	}
	if n := relCounts.scopes.Load() - n0; n < 400 {
		t.Errorf("only %d scopes by Go", n)
	}
	if d := relCounts.differ.Load() - d0; d != 0 {
		t.Errorf("%d differed", d)
	}
}

// TestCastResultRails82: types the adapter does not know are loaded in one
// query for all columns.
func TestCastResultRails82(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Results: railsparts.TypesAtOnce})
	src := replaceAll(t, miniResults, "MAJOR = 8; MINOR = 1", "MAJOR = 8; MINOR = 2",
		"            types = Array.new(fields.size)\n", `            types = Array.new(fields.size)
            missing = fields.size.times.map { |i| result.ftype(i) }.reject { |o| type_map.key?(o) }
            load_all(missing) unless missing.empty?
`,
		"      def reload =", `      def load_all(oids)
        $loads << oids
        run(res([["oid", 20, -1], ["name", 25, -1]], [[0, "x"]]))
        raise ArgumentError, "no type for #{oids}" if oids.include?(666)
        oids.each { |o| register(o, o < 1000 ? "loaded#{o}" : "default") }
      end
      def reload =`, "$asked = 0\n", "$asked = 0\n$loads = []\n")
	// Rails deprecates methods of the adapter, which defines them again
	src += "class A; def odd = 1; def odd = 2; end\n"
	run := replaceAll(t, resultParityRun, "a.reload\n", "a.reload\n3.times { try(a, [[\"m\", 700, -1], [\"n\", 701, 2], [\"t\", 25, -1], [\"o\", 702, -1]], [[1, 2, 3, 4]]) }\n",
		"$fast_asked = $asked\n", "$out << $loads.inspect\n$fast_asked = $asked\n")
	bin := compile(t, src+run+"$out.join(\"\\n\") + \"\\nasked #{$fast_asked}\"\n", false)
	eval := func(off bool) []string {
		saved := idiomsOff
		idiomsOff = off
		defer func() { idiomsOff = saved }()
		mrb := Open()
		defer mrb.Close()
		defineFakeResult(mrb)
		v, err := mrb.LoadIrepBytes(bin)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(mrb.String(v), "\n")
	}
	h0 := resCounts.hits.Load()
	r, f := eval(true), eval(false)
	last := len(r) - 1
	sameLines(t, strings.Join(r[:last], "\n"), strings.Join(f[:len(f)-1], "\n"))
	if text := strings.Join(r, "\n"); !strings.Contains(text, "[700, 701, 702]") || !strings.Contains(text, "no type for [666]") {
		t.Error("no types loaded at once")
	}
	if hits := resCounts.hits.Load() - h0; hits < 42 || r[last] == f[len(f)-1] {
		t.Errorf("not done by Go: %d from the table", hits)
	}
}

// TestCastResultPatchedAdapter: the adapter's own lookup of types, defined
// again, is the one that runs.
func TestCastResultPatchedAdapter(t *testing.T) {
	run := "3.times { try(a, two, [[1, \"x\"]]) }\nclass A; def get_oid_type(oid, fmod, name, t = \"\") = ActiveRecord::Type::Named.new(\"mine\"); end\n" +
		"3.times { try(a, two, [[1, \"x\"]]) }\n$out.join(\"\\n\")\n"
	bin := compile(t, miniResults+run, false)
	mrb := Open()
	defer mrb.Close()
	defineFakeResult(mrb)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(mrb.String(v), `"name" => <mine>`); n != 3 {
		t.Errorf("%d results by the adapter's new method, want 3:\n%s", n, mrb.String(v))
	}
}
