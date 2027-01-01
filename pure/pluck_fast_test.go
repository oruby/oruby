package pure

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

// miniPluck is the part of ActiveRecord 8.1 that pluck_fast.go stands in
// for, as Rails writes it. $log has the notifications and queries.
const miniPluck = `
$log = []
module Arel
  module Nodes
    class SqlLiteral < String
      attr_reader :retryable
      def initialize(s, retryable: false) = (@retryable = retryable; super(s))
    end
  end
  def self.sql(s, retryable: false) = Nodes::SqlLiteral.new(s, retryable: retryable)
  class Attribute
    attr_reader :table, :name
    def initialize(t, n) = (@table = t; @name = n)
    def type_caster = @table.klass.attribute_types[@name]
  end
  class Table
    attr_reader :klass
    def initialize(k) = @klass = k
    def [](n) = Attribute.new(self, n)
  end
end
module ActiveModel
  module Type
    class Value
      def deserialize(v) = cast(v)
      def cast(v) = (cast_value(v) unless v.nil?)
      private def cast_value(v) = v
    end
    class Int < Value; def deserialize(v) = v&.to_i; end
    class Boom < Value; def deserialize(v) = v == "bad" ? raise("cannot cast") : v; end
  end
end
module ActiveRecord
  class << self; attr_accessor :shuffle_unordered_selects; end
  module VERSION; MAJOR = 8; MINOR = 1; end
  class Result
    attr_reader :columns, :rows, :column_types
    def initialize(c, r, t = {}) = (@columns = c; @rows = r; @column_types = t)
    def cast_values(types)
      return rows.map { |(v)| types.first.deserialize(v) } if columns.one?
      rows.map { |vs| Array.new(vs.size) { |i| types[i].deserialize(vs[i]) } }
    end
  end
  module ConnectionAdapters
    module DatabaseStatements
      def to_sql_and_binds(arel, binds = [], preparable = nil, retry_ = false)
        cols = arel[:select].map { |c| c.is_a?(Arel::Attribute) ? "#{c.table.klass.table_name}.#{c.name}" : c.to_s }
        limit = arel[:limit]
        sql = "SELECT #{cols.join(", ")} FROM #{arel[:table].klass.table_name}"
        sql += prepared_statements ? " LIMIT ?" : " LIMIT #{limit}" if limit
        [sql.freeze, limit && prepared_statements ? [limit] : [], preparable, retry_]
      end
      def select_all(arel, name = nil, binds = [])
        sql, binds = to_sql_and_binds(arel, binds)
        $log << [:db, sql, name, binds]
        run(sql, binds)
      end
    end
    module QueryCache
      class Store
        attr_accessor :enabled
        def initialize = @map = {}
        def [](k) = @map[k]
        def fetch(k) = @map[k] ||= yield
        def clear = @map.clear
      end
      def query_cache = @query_cache ||= Store.new
      def query_cache_enabled = query_cache.enabled
      def select_all(arel, name = nil, binds = [])
        return super unless query_cache_enabled
        sql, binds = to_sql_and_binds(arel, binds)
        hit = true
        res = query_cache.fetch(query_key(sql, binds)) { hit = false; super(arel, name) }
        $log << [:cached, sql, name, binds] if hit
        res.dup
      end
      private
        def query_key(sql, binds) = binds.empty? ? sql : [sql, binds]
        def lookup_sql_cache(sql, name, binds)
          result = query_cache[query_key(sql, binds)]
          $log << [:cached, sql, name, binds] if result
          result
        end
    end
    class Fake
      include DatabaseStatements
      prepend QueryCache
      attr_accessor :prepared_statements, :rows, :columns, :types
      def initialize = (@prepared_statements = true; @types = {})
      def run(sql, binds) = Result.new(columns, rows.map(&:dup), types)
    end
  end
  module SpawnMethods; def spawn = clone; end
  module QueryMethods
    def arel = { select: @values[:select], limit: @values[:limit], table: @table, lock: @values[:lock], where: @values[:where] }
    def arel_columns(cols) = cols.map { |c| c.is_a?(Symbol) || c.instance_of?(String) ? (model.columns_hash.key?((n = model.attribute_aliases[c.to_s] || c.to_s)) ? @table[n] : Arel.sql(n)) : c }
    def select_values=(v); @values[:select] = v; end
    def limit(n) = spawn.tap { |r| r.values[:limit] = n }
    def where(x) = spawn.tap { |r| r.values[:where] = x }
  end
  module Calculations
    def pluck(*names)
      return [] if @none
      return records.map { |r| r.values_at(*names) } if @loaded
      return [:joined] if has_include?(names.first)
      relation = spawn
      columns = relation.arel_columns(names)
      relation.select_values = columns
      result = model.with_connection { |c| c.select_all(relation.arel, "#{model.name} Pluck") }
      type_cast_pluck_values(result, columns)
    end
    def pick(*names) = limit(1).pluck(*names).then(&:first)
    private
      def has_include?(n) = !!@values[:includes]
      def type_cast_pluck_values(result, columns)
        types = columns.map.with_index do |c, i|
          (c.type_caster if c.respond_to?(:type_caster)) || model.attribute_types.fetch(result.columns[i]) { result.column_types[i] || DEFAULT }
        end
        result.cast_values(types)
      end
  end
  DEFAULT = ActiveModel::Type::Value.new
  class Relation
    include SpawnMethods, QueryMethods, Calculations
    attr_reader :model, :values
    attr_accessor :records
    def initialize(m, values = {}) = (@model = m; @table = m.arel_table; @values = values; @loaded = @none = @async = @delegate_to_model = false)
    def initialize_copy(o) = @values = @values.dup
    def flag(n, v = true) = (instance_variable_set(n, v); self)
  end
end
CONN = ActiveRecord::ConnectionAdapters::Fake.new
class Model
  class << self
    attr_accessor :table_name, :attribute_types, :attribute_aliases, :conn
    def columns_hash = attribute_types
    def arel_table = @arel_table ||= Arel::Table.new(self)
    def with_connection = yield(conn || CONN)
    def all = ActiveRecord::Relation.new(self)
  end
end
I = ActiveModel::Type::Int.new
class Emoji < Model; self.table_name = "emojis"; self.attribute_types = { "id" => I, "name" => ActiveModel::Type::Value.new }; self.attribute_aliases = { "nick" => "name" }; end
class Other < Model; self.table_name = "others"; self.attribute_types = { "id" => ActiveModel::Type::Value.new, "name" => I }; self.attribute_aliases = {}; end
COUNT = "count(*)"; MAX = "max(id)"
$out = []
def show
  $log.clear
  r = begin; yield; rescue => e; [e.class, e.message]; end
  $out << [r, $log.dup].inspect
end
def db(cols, *rows, types: {}) = (CONN.columns = cols; CONN.rows = rows; CONN.types = types; CONN.query_cache.clear)
def cache(on = true) = (CONN.query_cache.enabled = on; CONN.query_cache.clear)
def two(m) = m.all.pick(Arel.sql(COUNT), Arel.sql(MAX))
`

const miniPluckRun = `
db(["c", "m"], ["3", "7"], ["4", "8"])
3.times { show { two(Emoji) } }                       # no query cache
cache
4.times { show { two(Emoji) } }
2.times { show { two(Other) } }                       # another model
3.times { |i| CONN.query_cache.clear; CONN.rows = [["r#{i}", nil]]; 3.times { show { two(Emoji) } } }  # new rows
db(["c", "m"], ["3", "7"], ["4", "8"], types: { 0 => I })
4.times { show { two(Emoji) } }                       # the result's own types
db(["c", "m"], ["3", "7"], ["4", "8"], types: { 1 => I })
4.times { show { two(Emoji) } }
4.times { show { Emoji.all.pluck(Arel.sql(COUNT), Arel.sql(MAX)) } }
4.times { show { Emoji.all.limit(2).pluck(Arel.sql(COUNT), Arel.sql(MAX)) } }
db(["c", "m", "id"], ["3", "7", "9"])
4.times { show { Emoji.all.pluck(Arel.sql(COUNT), Arel.sql(MAX), :id) } }
db(["id"], ["1"], ["2"], [nil])
4.times { show { Emoji.all.pluck(:id) } }; 4.times { show { Other.all.pluck(:id) } }
4.times { show { Emoji.all.pluck(Arel.sql("id")) } }  # the type by the column's name
4.times { show { Emoji.all.pluck("id") } }            # a String is a column, not SQL
Other.attribute_aliases = { "name" => "id" }; 4.times { show { Other.all.pluck(:name) } }; Other.attribute_aliases = {}
4.times { show { Emoji.all.limit(1).pluck(:id) } }; 4.times { show { Emoji.all.limit(2).pluck(:id) } }
db(["name"], ["a"])
4.times { show { Emoji.all.pluck(:nick) } }; 4.times { show { Emoji.all.pluck(:nope) } }; 4.times { show { Emoji.all.pluck("name") } }
4.times { show { Emoji.all.pluck(Arel.sql("x", retryable: true)) } }; 4.times { show { Emoji.all.pluck(Arel.sql("x")) } }
db(["id"])
4.times { show { Emoji.all.pluck(:id) } }             # no rows
# relations that are not plain
db(["id"], ["1"])
3.times { show { Emoji.all.where("x").pluck(:id) }; show { Emoji.all.flag(:@none).pluck(:id) }; show { r = Emoji.all.flag(:@loaded); r.records = [{ id: 5 }]; r.pluck(:id) } }
3.times { show { r = Emoji.all; r.values[:includes] = [:x]; r.pluck(:id) } }
# a changed table name, types and connection
Emoji.table_name = "renamed"; 3.times { show { Emoji.all.pluck(:id) } }; Emoji.table_name = "emojis"
old = Emoji.attribute_types; Emoji.attribute_types = { "id" => ActiveModel::Type::Value.new }; 4.times { show { Emoji.all.pluck(:id) } }; Emoji.attribute_types = old
4.times { show { Emoji.all.limit(1).pluck(:id) } }; CONN.prepared_statements = false; 4.times { show { Emoji.all.limit(1).pluck(:id) } }; CONN.prepared_statements = true
# a type that raises, only when the rows change
Emoji.attribute_types = { "id" => ActiveModel::Type::Boom.new }; 3.times { show { Emoji.all.pluck(:id) } }
CONN.query_cache.clear; CONN.rows = [["bad"]]; 3.times { show { Emoji.all.pluck(:id) } }; Emoji.attribute_types = old
# results are new objects each time
db(["id"], ["1"]); 3.times { Emoji.all.pluck(:id) }; show { Emoji.all.pluck(:id) << 1; Emoji.all.pluck(:id) }
CONN.rows = [["new"]]; CONN.query_cache.enabled = false; 2.times { show { Emoji.all.pluck(:id) } }; CONN.query_cache.enabled = true; show { Emoji.all.pluck(:id) }  # uncached { }
cache(false); 2.times { show { Emoji.all.pluck(:id) } }
# the rows may be shuffled
cache; db(["id"], ["1"]); 3.times { show { Emoji.all.pluck(:id) } }
SHUFFLE
# an app's own versions
class Sub < ActiveRecord::Relation; def arel_columns(c) = c.map { |x| Arel.sql("own_#{x}") }; end
4.times { show { Sub.new(Emoji).pluck(:id) } }
class ActiveRecord::Relation; def spawn = ($log << :spawned; super); end
3.times { show { Emoji.all.pluck(:id) } }
class ActiveRecord::Relation; remove_method :spawn; end
4.times { show { Emoji.all.pluck(:id) } }
module ActiveRecord::QueryMethods; def arel_columns(c) = c.map { |x| Arel.sql("patched_#{x}") }; end
4.times { show { Emoji.all.pluck(:id) } }
$out.join("\n")
`

func pluckParity(t *testing.T, src string, want uint64) string {
	t.Helper()
	n0, d0 := pluckCounts.hits.Load(), pluckCounts.differ.Load()
	ruby, fast := runIdiomParity(t, src)
	sameLines(t, ruby, fast)
	if n := pluckCounts.hits.Load() - n0; n < want {
		t.Errorf("only %d calls answered by Go", n)
	}
	if d := pluckCounts.differ.Load() - d0; d != 0 {
		t.Errorf("%d shapes differed", d)
	}
	for _, w := range []string{"cannot cast", `[:db, "SELECT count(*), max(id) FROM emojis LIMIT ?", "Emoji Pluck", [1]]`, `[:cached, "SELECT renamed.id FROM renamed"`, "own_id", "patched_id", ":spawned"} {
		if !strings.Contains(ruby, w) {
			t.Errorf("no %s in the result", w)
		}
	}
	return ruby
}

// TestRepeatedPluckParity: the same results, queries and notifications with
// and without the shortcut.
func TestRepeatedPluckParity(t *testing.T) {
	pluckParity(t, miniPluck+strings.Replace(miniPluckRun, "SHUFFLE", "", 1), 45)
}

// TestRepeatedPluckRails82: the query cache has keys of its own class and a
// query's rows can be shuffled.
func TestRepeatedPluckRails82(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Repeats: 0})
	src := replaceAll(t, miniPluck, "MAJOR = 8; MINOR = 1", "MAJOR = 8; MINOR = 2",
		"        attr_accessor :enabled\n", "        attr_accessor :enabled\n        Key = Struct.new(:sql, :binds)\n",
		"binds.empty? ? sql : [sql, binds]", "binds.empty? ? sql : Store::Key.new(sql, binds)",
		"        res.dup\n", "        ActiveRecord.shuffle_unordered_selects ? Result.new(res.columns, res.rows.reverse, res.column_types) : res.dup\n")
	shuffle := `db(["id"], ["1"], ["2"]); 3.times { show { Emoji.all.pluck(:id) } }; ActiveRecord.shuffle_unordered_selects = true; 3.times { show { Emoji.all.pluck(:id) } }; ActiveRecord.shuffle_unordered_selects = false`
	pluckParity(t, src+strings.Replace(miniPluckRun, "SHUFFLE", shuffle, 1), 45)
}

// TestRepeatedPluckOff: without the part in the build, all of it is Ruby.
func TestRepeatedPluckOff(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{})
	n0 := pluckCounts.hits.Load() + pluckCounts.learned.Load()
	ruby, fast := runIdiomParity(t, miniPluck+strings.Replace(miniPluckRun, "SHUFFLE", "", 1))
	sameLines(t, ruby, fast)
	if n := pluckCounts.hits.Load() + pluckCounts.learned.Load() - n0; n != 0 {
		t.Errorf("%d calls in Go", n)
	}
}
