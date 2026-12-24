package pure

import (
	"strings"
	"testing"
)

// miniArel is the part of Rails 8.1's Arel (and ActiveModel::Attribute) that
// arel_fast.go stands in for, as Rails writes it. BoundSqlLiteral scans
// without Regexp, which pure's core does not have.
const miniArel = `
module ActiveRecord; module VERSION; MAJOR = 8; MINOR = 1; end; end
module ActiveModel
  class Attribute
    attr_reader :name, :value
    def initialize(name, value) = (@name = name; @value = value)
    def ==(o) = o.class == self.class && o.name == name && o.value == value
    def inspect = "#<A #{name}=#{value.inspect}>"
    class WithCastValue < Attribute; end
  end
end
module ActiveRecord
  class QueryAttribute < ActiveModel::Attribute
    def nil? = value.nil?
    def unboundable?
      @_unboundable = (value == :inf ? 1 : nil) unless defined?(@_unboundable)
      @_unboundable
    end
  end
end
module Arel
  module Nodes
    class Node; end
    class Unary < Node
      attr_accessor :expr
      def initialize(expr) = @expr = expr
    end
    %w[Limit Offset Lock On Group Grouping Ascending Descending NullsLast Odd].each { |n| const_set(n, Class.new(Unary)) }
    class Binary < Node
      attr_accessor :left, :right
      def initialize(left, right) = (@left = left; @right = right)
    end
    %w[Equality NotEqual As Between In NotIn InnerJoin OuterJoin].each { |n| const_set(n, Class.new(Binary)) }
    class LeadingJoin < InnerJoin; end
    class JoinSource < Binary
      def initialize(l, r = []) = super
      def empty? = !left && right.empty?
    end
    class TableAlias < Binary
      alias name right
      alias relation left
      alias table_alias name
    end
    class Nary < Node
      attr_reader :children
      def initialize(c) = @children = c
    end
    And = Class.new(Nary)
    Or = Class.new(Nary)
    class Distinct < Node; end
    class Function < Node
      attr_accessor :expressions, :distinct
      def initialize(e) = (@expressions = e; @distinct = false)
    end
    Count = Class.new(Function)
    Sum = Class.new(Function)
    class BindParam < Node
      attr_reader :value
      def initialize(v) = @value = v
      def nil? = value.nil?
      def unboundable? = value.respond_to?(:unboundable?) && value.unboundable?
    end
    class SqlLiteral < String
      attr_reader :retryable
      def initialize(s, retryable: false) = (@retryable = retryable; super(s))
    end
    class BoundSqlLiteral < Node
      attr_reader :sql_with_placeholders, :positional_binds, :named_binds
      def initialize(s, pos, named) = (@sql_with_placeholders = s; @positional_binds = pos; @named_binds = named)
    end
    class HomogeneousIn < Node
      attr_reader :attribute, :values, :type
      def initialize(v, a, t) = (@values = v; @attribute = a; @type = t)
      def left = attribute
      def casted_values = values.map { |v| v.to_i }
      def proc_for_binds = ->(v) { ActiveModel::Attribute::WithCastValue.new(attribute.name, v) }
    end
    class SelectCore < Node
      attr_accessor :projections, :wheres, :groups, :windows, :comment, :havings, :source, :set_quantifier, :optimizer_hints
      def initialize(rel = nil)
        @source = JoinSource.new(rel)
        @set_quantifier = @optimizer_hints = @comment = nil
        @projections, @wheres, @groups, @havings, @windows = [], [], [], [], []
      end
    end
    class SelectStatement < Node
      attr_reader :cores
      attr_accessor :limit, :orders, :lock, :offset, :with
      def initialize(rel = nil)
        @cores = [SelectCore.new(rel)]
        @orders = []
        @limit = @lock = @offset = @with = nil
      end
    end
  end
  module Attributes
    class Attribute < Struct.new(:relation, :name)
      private def unboundable?(value) = value.respond_to?(:unboundable?) && value.unboundable?
    end
  end
  class Table
    attr_accessor :name
    attr_reader :table_alias
    def initialize(name, as: nil) = (@name = name; @table_alias = as)
    def [](n) = Attributes::Attribute.new(self, n)
  end
  def self.arel_node?(v) = v.is_a?(Nodes::Node) || v.is_a?(Attributes::Attribute) || v.is_a?(Nodes::SqlLiteral)
  module Collectors
    class PlainString
      def initialize = @str = +""
      def value = @str
      def <<(s) = (@str << s; self)
    end
    class SQLString < PlainString
      attr_accessor :preparable, :retryable
      def initialize(*) = (super; @bind_index = 1)
      def add_bind(bind, &)
        self << yield(@bind_index)
        @bind_index += 1
        self
      end
      def add_binds(binds, proc_for_binds = nil, &block)
        self << (@bind_index...@bind_index += binds.size).map(&block).join(", ")
        self
      end
    end
    class Bind
      attr_accessor :retryable
      def initialize = @binds = []
      def <<(s) = self
      def add_bind(b, &) = (@binds << b; self)
      def add_binds(binds, pr = nil, &) = (@binds.concat(pr ? binds.map(&pr) : binds); self)
      def value = @binds
    end
    class Composite
      attr_accessor :preparable
      attr_reader :retryable
      def initialize(l, r) = (@left = l; @right = r)
      def retryable=(r)
        left.retryable = r
        right.retryable = r
        @retryable = r
      end
      def <<(s) = (left << s; right << s; self)
      def add_bind(b, &block) = (left.add_bind(b, &block); right.add_bind(b, &block); self)
      def add_binds(b, pr = nil, &block) = (left.add_binds(b, pr, &block); right.add_binds(b, pr, &block); self)
      def value = [left.value, right.value]
      private
      attr_reader :left, :right
    end
  end
  module Visitors
    class Visitor
      def initialize
        @dispatch = Hash.new { |h, k| h[k] = :"visit_#{k.name.split("::").join("_")}" }.compare_by_identity
      end
      def accept(o, c = nil) = visit(o, c)
      private
      attr_reader :dispatch
      def visit(o, c = nil)
        m = dispatch[o.class]
        unless respond_to?(m, true)
          k = o.class.ancestors.find { |a| respond_to?(dispatch[a], true) }
          raise TypeError, "Cannot visit #{o.class}" unless k
          m = dispatch[o.class] = dispatch[k]
        end
        send(m, o, c)
      end
    end
    class ToSql < Visitor
      def initialize(conn) = (super(); @connection = conn)
      def compile(node, collector = Collectors::SQLString.new)
        $ruby_compiles += 1
        accept(node, collector).value
      end
      private
      def visit_Arel_Nodes_SelectStatement(o, c)
        c = o.cores.inject(c) { |cc, x| visit_Arel_Nodes_SelectCore(x, cc) }
        unless o.orders.empty?
          c << " ORDER BY "
          inject_join(o.orders, c, ", ")
        end
        visit_Arel_Nodes_SelectOptions(o, c)
      end
      def visit_Arel_Nodes_SelectOptions(o, c)
        c = maybe_visit o.limit, c
        c = maybe_visit o.offset, c
        maybe_visit o.lock, c
      end
      def visit_Arel_Nodes_SelectCore(o, c)
        c << "SELECT"
        c = collect_optimizer_hints(o, c)
        c = maybe_visit o.set_quantifier, c
        collect_nodes_for o.projections, c, " "
        if o.source && !o.source.empty?
          c << " FROM "
          c = visit o.source, c
        end
        collect_nodes_for o.wheres, c, " WHERE ", " AND "
        collect_nodes_for o.groups, c, " GROUP BY "
        collect_nodes_for o.havings, c, " HAVING ", " AND "
        collect_nodes_for o.windows, c, " WINDOW "
        maybe_visit o.comment, c
      end
      def collect_optimizer_hints(o, c) = maybe_visit(o.optimizer_hints, c)
      def collect_nodes_for(nodes, c, spacer, connector = ", ")
        unless nodes.empty?
          c << spacer
          inject_join nodes, c, connector
        end
      end
      def visit_Arel_Nodes_Distinct(o, c) = c << "DISTINCT"
      def visit_Arel_Nodes_Offset(o, c) = (c << "OFFSET "; visit(o.expr, c))
      def visit_Arel_Nodes_Limit(o, c) = (c << "LIMIT "; visit(o.expr, c))
      def visit_Arel_Nodes_Lock(o, c) = visit(o.expr, c)
      def visit_Arel_Nodes_Group(o, c) = visit(o.expr, c)
      def visit_Arel_Nodes_Odd(o, c) = (c << "ODD "; visit(o.expr, c))
      def visit_Arel_Nodes_Grouping(o, c)
        return visit(o.expr, c) if o.expr.is_a? Nodes::Grouping
        c << "("
        visit(o.expr, c) << ")"
      end
      def visit_Arel_Nodes_HomogeneousIn(o, c)
        c.preparable = false
        visit o.left, c
        c << (o.type == :in ? " IN (" : " NOT IN (")
        values = o.casted_values
        if values.empty?
          c << @connection.quote(nil)
        else
          c.add_binds(values, o.proc_for_binds, &bind_block)
        end
        c << ")"
      end
      def visit_Arel_Nodes_Ascending(o, c) = visit(o.expr, c) << " ASC"
      def visit_Arel_Nodes_Descending(o, c) = visit(o.expr, c) << " DESC"
      def visit_Arel_Nodes_NullsLast(o, c) = (visit(o.expr, c); c << " NULLS LAST")
      def visit_Arel_Nodes_Count(o, c) = aggregate("COUNT", o, c)
      def visit_Arel_Nodes_Sum(o, c) = aggregate("SUM", o, c)
      def visit_Arel_Nodes_TableAlias(o, c)
        c = visit o.relation, c
        c << " "
        c << quote_table_name(o.name)
      end
      def visit_Arel_Nodes_Between(o, c) = (visit(o.left, c); c << " BETWEEN "; visit(o.right, c))
      def visit_Arel_Nodes_JoinSource(o, c)
        c = visit(o.left, c) if o.left
        if o.right.any?
          c << " " if o.left
          c = inject_join o.right, c, " "
        end
        c
      end
      def visit_Arel_Nodes_OuterJoin(o, c) = (c << "LEFT OUTER JOIN "; visit(o.left, c); c << " "; visit(o.right, c))
      def visit_Arel_Nodes_InnerJoin(o, c)
        c << "INNER JOIN "
        c = visit o.left, c
        return c unless o.right
        c << " "
        visit(o.right, c)
      end
      def visit_Arel_Nodes_On(o, c) = (c << "ON "; visit(o.expr, c))
      def visit_Arel_Table(o, c)
        c << quote_table_name(o.name)
        c << " " << quote_table_name(o.table_alias) if o.table_alias
        c
      end
      def visit_Arel_Nodes_In(o, c) = in_list(o, c, " IN (", "1=0")
      def visit_Arel_Nodes_NotIn(o, c) = in_list(o, c, " NOT IN (", "1=1")
      def in_list(o, c, op, none)
        if Array === o.right
          c.preparable = false
          o.right.delete_if { |v| unboundable?(v) } unless o.right.empty?
          return c << none if o.right.empty?
        end
        visit(o.left, c) << op
        visit(o.right, c) << ")"
      end
      def visit_Arel_Nodes_And(o, c) = inject_join(o.children, c, " AND ")
      def visit_Arel_Nodes_Or(o, c) = inject_join(o.children, c, " OR ")
      def visit_Arel_Nodes_Equality(o, c)
        return c << "1=0" if unboundable?(o.right)
        c = visit o.left, c
        return c << " IS NULL" if o.right.nil?
        c << " = "
        visit o.right, c
      end
      def visit_Arel_Nodes_NotEqual(o, c)
        return c << "1=1" if unboundable?(o.right)
        c = visit o.left, c
        return c << " IS NOT NULL" if o.right.nil?
        c << " != "
        visit o.right, c
      end
      def visit_Arel_Nodes_As(o, c) = (visit(o.left, c); c << " AS "; visit(o.right, c))
      def visit_Arel_Attributes_Attribute(o, c)
        c << quote_table_name(o.relation.table_alias || o.relation.name) << "." << quote_column_name(o.name)
      end
      def bind_block = proc { "?" }
      def visit_ActiveModel_Attribute(o, c) = c.add_bind(o, &bind_block)
      def visit_Arel_Nodes_BindParam(o, c) = c.add_bind(o.value, &bind_block)
      def visit_Arel_Nodes_SqlLiteral(o, c)
        c.preparable = false
        c.retryable &&= o.retryable
        c << o.to_s
      end
      def visit_Arel_Nodes_BoundSqlLiteral(o, c)
        c.retryable = false
        new_bind = lambda do |value|
          if Arel.arel_node?(value)
            visit value, c
          elsif value.is_a?(Array)
            if value.empty?
              c << @connection.quote(nil)
            else
              c.add_binds(value.map { |v| @connection.cast_bound_value(v) }, &bind_block)
            end
          else
            c.add_bind(@connection.cast_bound_value(value), &bind_block)
          end
        end
        s = o.sql_with_placeholders
        n = i = 0
        while i < s.size
          if o.positional_binds
            if s[i] == "?"
              new_bind.call(o.positional_binds[n])
              n += 1
            else
              c << s[i]
            end
            i += 1
          elsif s[i] == ":" && (i == 0 || s[i - 1] != ":") && s[i + 1] && s[i + 1].downcase.between?("a", "z")
            j = i + 1
            j += 1 while j < s.size && (s[j] == "_" || s[j].downcase.between?("a", "z") || s[j].between?("0", "9"))
            new_bind.call(o.named_binds[s[i + 1...j].to_sym])
            i = j
          else
            c << s[i]
            i += 1
          end
        end
        c
      end
      def visit_Integer(o, c) = c << o.to_s
      def visit_Array(o, c) = inject_join(o, c, ", ")
      def quote_table_name(n) = Nodes::SqlLiteral === n ? n : @connection.quote_table_name(n)
      def quote_column_name(n) = Nodes::SqlLiteral === n ? n : @connection.quote_column_name(n)
      def maybe_visit(thing, c)
        return c unless thing
        c << " "
        visit thing, c
      end
      def inject_join(list, c, s)
        list.each_with_index { |x, i| c << s unless i == 0; c = visit(x, c) }
        c
      end
      def unboundable?(v) = v.respond_to?(:unboundable?) && v.unboundable?
      def aggregate(name, o, c)
        c << "#{name}("
        c << "DISTINCT " if o.distinct
        inject_join(o.expressions, c, ", ") << ")"
      end
    end
    class PostgreSQL < ToSql
      private
      def visit_Arel_Nodes_InnerJoin(o, c)
        return super if o.right
        c << "CROSS JOIN "
        visit o.left, c
      end
      def bind_block = proc { |i| "$#{i}" }
    end
    class SQLite < ToSql
      private
      def visit_Arel_Nodes_SelectStatement(o, c)
        o.limit = Nodes::Limit.new(-1) if o.offset && !o.limit
        super
      end
    end
  end
end
$ruby_compiles = 0
class Conn
  def quote(v) = v.nil? ? "NULL" : v.inspect
  def cast_bound_value(v) = v
  def quote_table_name(n) = n.to_s.split(".").map { |x| "\"#{x}\"" }.join(".")
  def quote_column_name(n) = "\"#{n}\""
end
Object.include Arel::Nodes
T = Arel::Table.new("users")
P = Arel::Table.new("blog.posts", as: "p")
def qa(n, v) = ActiveRecord::QueryAttribute.new(n, v)
def lit(s, r = false) = SqlLiteral.new(s, retryable: r)
def sel(rel = T, proj = [lit("*", true)])
  s = SelectStatement.new(rel)
  s.cores[0].projections = proj
  yield s, s.cores[0] if block_given?
  s
end
def run(visitor, node)
  c = Arel::Collectors::Composite.new(Arel::Collectors::SQLString.new, Arel::Collectors::Bind.new)
  c.retryable = true
  c.preparable = true
  r = visitor.compile(node, c)
  [r, c.value, c.preparable, c.retryable]
rescue => e
  [e.class, e.message]
end
def queries
  [
    -> { sel },
    -> { sel(T, [T["id"], T[:name]]) { |s, c| c.wheres = [Equality.new(T["id"], qa("id", 1))]; s.limit = Limit.new(ActiveModel::Attribute::WithCastValue.new("LIMIT", 1)) } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [And.new([Equality.new(T["a"], qa("a", nil)), NotEqual.new(T["b"], qa("b", nil)), NotEqual.new(T["c"], nil), Equality.new(T["d"], BindParam.new(4))])] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [Equality.new(T["a"], qa("a", :inf))] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [In.new(T["a"], [qa("a", 1), qa("a", 2), qa("a", 3)]), NotIn.new(T["b"], [])] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [In.new(T["a"], [qa("a", 1), qa("a", :inf)])] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [In.new(T["a"], sel(P, [P["user_id"]]) { |_, c2| c2.wheres = [Equality.new(P["x"], qa("x", 5))] }), Equality.new(T["z"], qa("z", 6))] } },
    -> { sel(T, [As.new(T["id"], lit("t0_r0", true)), As.new(T["n"], lit("t0_r1", true))]) { |s, c| c.source.right = [InnerJoin.new(P, On.new(Equality.new(P["user_id"], T["id"]))), OuterJoin.new(TableAlias.new(T, "u2"), On.new(And.new([Equality.new(TableAlias.new(T, "u2").then { |a| Arel::Attributes::Attribute.new(a, "id") }, T["id"])]))), LeadingJoin.new(P, On.new(lit("1=1")))] } },
    -> { sel(T, [T["id"]]) { |s, c| c.source.right = [InnerJoin.new(P, nil)] } },
    -> { sel(T, [Count.new([T["id"]]).tap { |f| f.distinct = true }, Sum.new([T["x"]])]) { |s, c| c.set_quantifier = Distinct.new; c.groups = [Group.new(T["a"])]; c.havings = [lit("a > 1")]; s.orders = [Ascending.new(T["a"]), NullsLast.new(Descending.new(T["b"])), lit("c")]; s.offset = Offset.new(3); s.limit = Limit.new(2); s.lock = Lock.new(lit("FOR UPDATE")) } },
    -> { sel(T, [T["id"]]) { |s, c| s.offset = Offset.new(3) } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [Grouping.new(BoundSqlLiteral.new("a = ? OR b IN (?) AND c = ?", [1, [2, 3], T["q"]], nil)), Grouping.new(Grouping.new(Or.new([lit("x"), lit("y", true)])))] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [BoundSqlLiteral.new("a = :one::text AND b = :two_2 AND t > '12:30' AND c = :one", nil, {one: 1, two_2: "x"})] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [BoundSqlLiteral.new("a IN (?)", [[]], nil)] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [HomogeneousIn.new(["1", "2"], T["id"], :in), HomogeneousIn.new(["3"], T["id"], :notin)] } },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [HomogeneousIn.new([], T["id"], :in)] } },
    -> { sel(T, [Odd.new(T["id"])]) },
    -> { sel(T, [T["id"]]) { |s, c| c.wheres = [:nope] } },
    -> { sel(T, [T[lit("raw()")], T["naïve"], lit("'žćč'")]) },
    -> { sel(nil, [1]) },
    -> { T["id"] },
    -> { sel(T, [Between.new(T["id"], And.new([qa("a", 1), qa("a", 2)]))]) },
  ]
end
`

const arelParityRun = `
def pass(v) = queries.map { |q| run(v, q.call) }
pg, lite = Arel::Visitors::PostgreSQL.new(Conn.new), Arel::Visitors::SQLite.new(Conn.new)
out = 5.times.map { [pass(pg), pass(lite)] }
out << out.uniq.size
module Quoted; def quote_column_name(n) = "[#{n}]"; end
Conn.prepend(Quoted)
out << 3.times.map { pass(lite) }.uniq
# a subclass, and a class changed after its queries were checked
class OddLimit < Limit; def expr = 88; end
class OddTable < Arel::Table; def name = "odd"; end
odd = -> { [run(pg, sel(T, [T["id"]]) { |s, _| s.limit = OddLimit.new(5) }), run(pg, sel(T, [OddTable.new("t")["id"]]))] }
plain = -> { [run(pg, sel(T, [T["id"]]) { |s, _| s.limit = Limit.new(5) }), run(pg, sel(T, [T["id"]]))] }
out << 3.times.map { plain.call } << 3.times.map { odd.call }
class Arel::Nodes::Limit; def expr = 66; end
out << 3.times.map { plain.call }
# patched nodes and visitors keep their own SQL, whatever it depends on
class Arel::Nodes::Offset; def expr = 77; end
out << 3.times.map { pass(pg) }.uniq
class Arel::Nodes::Function; def expressions = [Arel::Nodes::SqlLiteral.new("patched_function")]; end
out << 3.times.map { pass(pg) }.uniq
class Arel::Visitors::PostgreSQL
  private def visit_Arel_Nodes_Limit(o, c) = (c << "FETCH "; visit(o.expr, c))
end
out << 3.times.map { pass(pg) }.uniq
class Arel::Visitors::ToSql
  private def visit_Arel_Table(o, c) = c << (o.name == "users" ? "patched_users" : quote_table_name(o.name))
end
out << 3.times.map { pass(pg) + pass(lite) }.uniq
`

// TestArelCompileParity compiles the queries of miniArel with the catalog
// off and on: the same SQL, binds and collector flags, also after a visitor
// or the connection is patched.
func TestArelCompileParity(t *testing.T) {
	ruby0 := arelCounts.ruby.Load()
	fast0, differ0 := arelCounts.fast.Load(), arelCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniArel+arelParityRun+"out.inspect\n")
	if ruby != fast {
		i := 0
		for i < len(ruby) && i < len(fast) && ruby[i] == fast[i] {
			i++
		}
		t.Fatalf("catalog changes the result at %d:\nruby: %.300s\nfast: %.300s", i, ruby[max(i-150, 0):], fast[max(i-150, 0):])
	}
	for _, want := range []string{
		`SELECT \"users\".\"id\", \"users\".\"name\" FROM \"users\" WHERE \"users\".\"id\" = $1 LIMIT $2`,
		`a = $1::text AND b = $2 AND t > '12:30' AND c = $3`,
		`a = ? OR b IN (?, ?) AND c = \"users\".\"q\"`, `CROSS JOIN`, `patched_users`, `patched_function`, `OFFSET 77`, `LIMIT 88`, `LIMIT 66`, `\"odd\".`, `FETCH `, `[id]`,
	} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	t.Logf("%d by Go, %d by Ruby", arelCounts.fast.Load()-fast0, arelCounts.ruby.Load()-ruby0)
	if n := arelCounts.fast.Load() - fast0; n < 115 {
		t.Errorf("only %d queries compiled by Go", n)
	}
	// the subclasses and the patched Limit and Offset, whose readers the walk
	// does not call: only the check of a new shape can tell
	if arelCounts.differ.Load() == differ0 {
		t.Error("no shape differed")
	}
}
