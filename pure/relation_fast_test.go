package pure

import (
	"strings"
	"testing"
)

// miniRelation is the part of ActiveRecord 8.1 that relation_fast.go stands
// in for, as Rails writes it; $log records the steps that run.
const miniRelation = `
$log = []
module ActiveModel; class Attribute; end; end
module Arel
  module Nodes
    class NodeExpression; end
    class Binary < NodeExpression
      attr_accessor :left, :right
      def initialize(l, r) = (super(); @left = l; @right = r)
      def eql?(o) = self.class == o.class && left == o.left && right == o.right
      alias :== :eql?
      def hash = [self.class, @left, @right].hash
      def inspect = "#{self.class.name.split("::").last}(#{left.inspect} #{right.inspect})"
    end
    class Equality < Binary; end
    class In < Binary; end
  end
  Attribute = Struct.new(:relation, :name) do
    def eq(o) = Nodes::Equality.new(self, o)
    def inspect = "#{relation.name}.#{name}"
  end
  class Table
    attr_reader :name, :klass
    def initialize(n, k) = (@name = n; @klass = k)
    def [](n) = Attribute.new(self, @klass.attribute_aliases[n.to_s] || n.to_s)
    def type_for_attribute(n) = @klass.type_for_attribute(n)
  end
end
module ActiveRecord
  module VERSION; MAJOR = 8; MINOR = 1; end
  class PredicateBuilder
    class BasicObjectHandler
      def initialize(b) = @b = b
      def call(a, v) = a.eq(@b.build_bind_attribute(a.name, v))
    end
    class ArrayHandler
      def initialize(b) = @b = b
      def call(a, v) = Arel::Nodes::In.new(a, v)
    end
    def initialize(table)
      @table = table
      @handlers = []
      register_handler(BasicObject, BasicObjectHandler.new(self))
      [Range, Relation, Array, Set].each { |c| register_handler(c, ArrayHandler.new(self)) }
    end
    def register_handler(c, h) = @handlers.unshift([c, h])
    def [](n, v) = build(@table.arel_table[n], v)
    def build(a, v)
      v = v.id if v.respond_to?(:id)
      if @table.type(a.name).force_equality?(v) then a.eq(build_bind_attribute(a.name, v))
      else @handlers.detect { |k, _| k === v }.last.call(a, v)
      end
    end
    def build_bind_attribute(n, v) = Relation::QueryAttribute.new(n, v, @table.type(n))
    def build_from_hash(h)
      h.flat_map do |k, v|
        if (i = k.rindex(".")) then Arel::Nodes::Equality.new(k[0, i], [k[i + 1, k.size], v])
        elsif v.is_a?(Hash) then Arel::Nodes::Equality.new(k, v)
        elsif (a = @table.associated_with(k)) then self[a, v]
        elsif @table.aggregated_with?(k) then [self["x_#{k}", v], self["y_#{k}", v]]
        else self[k, v]
        end
      end
    end
  end
  class TableMetadata
    attr_reader :arel_table
    def initialize(k, t) = (@klass = k; @arel_table = t)
    def type(n) = @arel_table.type_for_attribute(n)
    def associated_with(n) = @klass._reflect_on_association(n)
    def aggregated_with?(n) = @klass.reflect_on_aggregation(n)
  end
  class UnmodifiableRelation < StandardError; end
  module QueryMethods
    def values = @values.dup
    def where_clause = @values.fetch(:where, Relation::WhereClause.empty)
    def where_clause=(v); assert_modifiable!; @values[:where] = v; end
    def having_clause = @values.fetch(:having, Relation::WhereClause.empty)
    def having_clause=(v); assert_modifiable!; @values[:having] = v; end
    def extending_values = @values.fetch(:extending, [])
    def order_values = @values.fetch(:order, [])
    def where!(o, *r) = (self.where_clause += build_where_clause(o, r); self)
    def having!(o) = (self.having_clause += build_where_clause(o); self)
    def set!(k, v) = (assert_modifiable!; @values[k] = v; self)
    def limit!(v) = set!(:limit, v)
    def order!(*v) = set!(:order, order_values + v)
    def none! = (@none = true; self)
    def null_relation? = @none
    def load! = (@loaded = true; self)
    def build_where_clause(o, rest = [])
      raise ArgumentError, "Unsupported argument type: #{o.class}" unless o.is_a?(Hash)
      $log << :where
      o = o.transform_keys { |k| k = k.to_s; @model.attribute_aliases[k] || k }
      Relation::WhereClause.new(@predicate_builder.build_from_hash(o))
    end
    private def assert_modifiable!
      raise UnmodifiableRelation, "loaded" if @loaded || @arel
    end
  end
  class Relation
    include QueryMethods
    attr_reader :model
    def initialize(m)
      @model = m; @table = m.arel_table; @values = {}; @loaded = false; @none = false
      @predicate_builder = m.predicate_builder
    end
    def merge!(o) = Merger.new(self, o).merge
    def eager_loading? = !!@values[:eager]
    def show = "#{self.class.name} #{@values.map { |k, v| "#{k}=#{v.inspect}" }.join(" ")}#{" none" if @none}"
    class WhereClause
      def self.empty = @empty ||= new([]).freeze
      def initialize(p) = @predicates = p
      def +(o) = WhereClause.new(predicates + o.predicates)
      def empty? = predicates.empty?
      def ==(o) = o.is_a?(WhereClause) && predicates == o.predicates
      def merge(o)
        names = o.predicates.map(&:left)
        WhereClause.new(predicates.reject { |x| names.include?(x.left) } | o.predicates)
      end
      def inspect = predicates.inspect
      protected attr_reader :predicates
    end
    class QueryAttribute < ActiveModel::Attribute
      attr_reader :name, :value, :type
      def initialize(n, v, t) = (@name = n; @value = v; @type = t)
      def ==(o) = o.class == self.class && name == o.name && value == o.value && type == o.type
      alias eql? ==
      def hash = [name, value].hash
      def inspect = "$#{name}:#{value.inspect}/#{type.class.name}"
    end
    class Merger
      attr_reader :relation, :values, :other
      def initialize(r, o) = (@relation = r; @values = o.values; @other = o)
      def merge
        $log << :merge
        relation.limit!(values[:limit]) if values[:limit]
        relation.none! if other.null_relation?
        relation.order!(*other.order_values) if other.order_values.any?
        relation.set!(:extending, other.extending_values) if other.extending_values.any?
        w = relation.where_clause.merge(other.where_clause)
        relation.where_clause = w unless w.empty?
        h = relation.having_clause.merge(other.having_clause)
        relation.having_clause = h unless h.empty?
        relation
      end
    end
  end
  module Reflection
    class AbstractReflection; end
    class MacroReflection < AbstractReflection
      attr_reader :scope, :active_record
      def initialize(k, s, a) = (@klass = k; @scope = s; @active_record = a)
      def klass = @klass
    end
    class AssociationReflection < MacroReflection; def has_scope? = scope; end
    class BelongsToReflection < AssociationReflection; end
    class HasOneReflection < AssociationReflection; end
    class HasManyReflection < AssociationReflection; end
    class ThroughReflection < AssociationReflection; end
  end
  module Associations
    class Association
      attr_reader :reflection, :target
      def initialize(r, strict = false) = (@reflection = r; @disable_joins = false; @strict = strict)
      def klass = reflection.klass
      def scope = ($log << :scope; target_scope.merge!(association_scope))
      def load_target = @target = find_target(async: false)
      private
      def target_scope = Relation.new(klass).merge!(klass.default)
      def association_scope = Relation.new(klass).where!("owner_id" => 7)
      def violates_strict_loading? = @strict
      def find_target(async: false)
        raise "strict" if violates_strict_loading?
        scope = self.scope
        return [:scope, scope.show, async] if skip_statement_cache?(scope)
        [:statement, async]
      end
      def skip_statement_cache?(scope)
        reflection.has_scope? || scope.eager_loading? || klass.scope_attributes? || reflection.active_record.default_scopes.any?
      end
    end
    class SingularAssociation < Association
      private def find_target(async: false) = super.then(&:first)
    end
    class CollectionAssociation < Association
      def scope = super
      def load_target = @target = [find_target, target]
    end
  end
end
class Type; def force_equality?(v) = v == "force"; end
class T2 < Type; end
class Model
  class << self
    attr_accessor :attribute_aliases, :default_scopes, :assocs, :aggr, :current, :global, :default
    def inherited(c)
      super
      c.attribute_aliases = { "al" => "a" }; c.default_scopes = []; c.assocs = { owner: "owner_id" }; c.aggr = { money: 1 }
      c.default = ActiveRecord::Relation.new(c)
    end
    def table_name = name.downcase
    def arel_table = @arel_table ||= Arel::Table.new(table_name, self)
    def predicate_builder = @pb ||= ActiveRecord::PredicateBuilder.new(ActiveRecord::TableMetadata.new(self, arel_table))
    def type_for_attribute(n) = (@types ||= Hash.new { |h, k| h[k] = k == "b" ? T2.new : Type.new })[n]
    def _reflect_on_association(n) = assocs[n.to_sym]
    def _reflections = assocs
    def reflect_on_aggregation(n) = aggr[n.to_sym]
    def scope_attributes? = current || default_scopes.any?
    def global_current_scope = global
  end
end
class A < Model; end
class B < Model; end
$out = []
def show = (r = yield; r.respond_to?(:show) ? r.show : r.inspect) rescue "#{$!.class}:#{$!.message}"
`

const relationParityRun = `
def rel(m = A) = ActiveRecord::Relation.new(m)
OPTS = [{ a: 1 }, { "a" => 1 }, { a: nil }, { b: "s" }, { b: :sym }, { a: true, b: false }, { al: 2 }, { "al" => 2 }, { owner: 3 }, { money: 4 },
  { "t.a" => 5 }, { t: { a: 1 } }, { a: [1, 2] }, { a: 1..2 }, { a: 1.5 }, { a: "force" }, {}, { a: 1, "b" => 2, c: nil }, { 5 => 1 }, "str", nil]
3.times do
  [A, B].each { |m| OPTS.each { |o| $out << show { rel(m).where!(o) } << show { rel(m).where!(o).where!(a: 9) } << show { rel(m).having!(o) } } }
end
# an association defined later under a column's name, an alias, another handler
$out << show { rel.where!(late: 1) } << show { rel.where!(late: 1) }
A.assocs[:late] = "late_id"
$out << show { rel.where!(late: 1) } << show { rel.where!(late: 1) }
$out << show { rel.where!(la: 1) }; A.attribute_aliases = A.attribute_aliases.merge("la" => "a"); $out << show { rel.where!(la: 1) } << show { rel.where!(la: 1) }
B.predicate_builder.register_handler(Integer, ActiveRecord::PredicateBuilder::ArrayHandler.new(nil))
$out << show { rel(B).where!(a: 1) }
MK = [-> { rel }, -> { rel.where!(a: 1) }, -> { rel.where!(a: 1).where!(b: 2) }, -> { rel.where!(a: 2) }, -> { rel.where!(a: 1).where!(a: 1) },
  -> { rel.limit!(3) }, -> { rel.where!(b: 1).limit!(3) }, -> { rel.order!(:x) }, -> { rel.none! }, -> { rel.set!(:extending, []) },
  -> { rel.set!(:extending, []).where!(c: 1) }, -> { rel.set!(:extending, [1]) }, -> { rel.having!(a: 1) }, -> { rel.where!(a: 1).load! }, -> { rel.load! },
  -> { rel(B).where!(a: 4) }]
2.times do
  MK.each { |x| MK.each { |y| l, r = x.call, y.call; $out << show { l.merge!(r) } << l.show << r.show << l.equal?((l.merge!(r) rescue nil)) } }
end
# what is merged stays its owner's
l, r = rel, rel.where!(a: 1); l.merge!(r); l.where!(b: 2); $out << l.show << r.show
class Own < ActiveRecord::Relation; def where_clause = ActiveRecord::Relation::WhereClause.new([Arel::Nodes::Equality.new(1, 2)]); end
$out << show { rel.merge!(Own.new(A)) } << show { Own.new(A).merge!(rel.where!(a: 1)) }
class Own2 < ActiveRecord::Relation; def build_where_clause(*) = super({ z: 1 }); end
$out << show { Own2.new(A).where!(a: 1) }
R = ActiveRecord::Reflection
AS = ActiveRecord::Associations
def loads
  [R::BelongsToReflection, R::HasOneReflection, R::HasManyReflection, R::ThroughReflection].each do |rc|
    [nil, -> { 1 }].each do |s|
      [AS::SingularAssociation, AS::CollectionAssociation].each do |ac|
        as = ac.new(rc.new(B, s, A)); $out << show { as.load_target } << show { as.load_target } << show { as.scope }
        as = ac.new(rc.new(B, s, A), true); $out << show { as.load_target } << show { as.scope }
      end
    end
  end
end
loads
B.default_scopes = [1]; loads; B.default_scopes = []
A.default_scopes = [1]; loads; A.default_scopes = []
B.current = 1; loads; B.current = nil
B.global = 1; loads; B.global = nil
B.default = rel(B).set!(:eager, true); $out << "eager"; B.default = rel(B)
class AS2 < AS::SingularAssociation; def scope = ActiveRecord::Relation.new(A).set!(:eager, true); end
$out << show { AS2.new(R::HasOneReflection.new(B, nil, A)).load_target }
$steps = $log.tally.sort.inspect
class ActiveRecord::Relation::Merger; def merge = "patched"; end
$out << show { rel.merge!(rel) }
class ActiveRecord::PredicateBuilder; def build_from_hash(h) = ["patched"]; end
$out << show { rel.where!(a: 1) }
loads
`

// TestRelationParity builds and merges relations and loads associations with
// the catalog off and on, and checks that the steps were in fact skipped.
func TestRelationParity(t *testing.T) {
	m0, w0, n0, d0 := relCounts.merges.Load(), relCounts.wheres.Load(), relCounts.targets.Load(), relCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniRelation+relationParityRun+"$out.join(\"\\n\") + \"\\nsteps #{$steps}\"\n")
	r, f := strings.Split(ruby, "\n"), strings.Split(fast, "\n")
	for i := range r[:len(r)-1] {
		if i >= len(f) || r[i] != f[i] {
			t.Fatalf("catalog changes result %d:\nruby: %.400q\nfast: %.400q", i, r[i], f[min(i, len(f)-1)])
		}
	}
	for _, want := range []string{`Equality(a.a $a:1/Type)`, `$b:"s"/T2`, `a.owner_id`, `a.late_id`, `UnmodifiableRelation`, `ArgumentError`, `limit=3`, ` none`,
		`:statement`, `:scope`, `strict`, `patched`} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	m, w, n := relCounts.merges.Load()-m0, relCounts.wheres.Load()-w0, relCounts.targets.Load()-n0
	t.Logf("%d results; by Go: %d merges, %d wheres, %d loads; ruby %s, fast %s", len(r), m, w, n, r[len(r)-1], f[len(f)-1])
	if m < 150 || w < 300 || n < 10 {
		t.Errorf("too few by Go: %d merges, %d wheres, %d loads", m, w, n)
	}
	if d := relCounts.differ.Load() - d0; d != 0 {
		t.Errorf("%d wheres differed", d)
	}
}
