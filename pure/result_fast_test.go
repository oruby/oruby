package pure

import (
	"encoding/binary"
	"strings"
	"testing"
)

// miniResults is the part of ActiveRecord 8.1 that result_fast.go stands in
// for, as Rails writes it. $asked counts the types asked for by Ruby.
const miniResults = `
$asked = 0
module Concurrent
  class Map
    def initialize(&b) = (set_backend(b); @default_proc = b)
    def set_backend(b) = (@backend = b ? Hash.new { |_h, k| b.call(self, k) } : {})
    def [](k) = @backend[k]
    def fetch_or_store(k, d = nil)
      return @backend[k] if @backend.key?(k)
      @backend[k] = block_given? ? yield : d
    end
    def clear = (@backend.clear; self)
  end
end
module ActiveRecord
  module VERSION; MAJOR = 8; MINOR = 1; end
  module Type
    class Named
      attr_reader :name
      def initialize(n) = @name = n
      def inspect = "<#{name}>"
    end
    def self.default_value = (@default ||= Named.new("default"))
    class HashLookupTypeMap
      def initialize
        @mapping = {}
        @cache = Concurrent::Map.new { |h, key| h.fetch_or_store(key, Concurrent::Map.new) }
      end
      def fetch(key, *args, &block)
        @cache[key].fetch_or_store(args) { perform_fetch(key, *args, &block) }
      end
      def register_type(key, value = nil, &block)
        @mapping[key] = block || proc { value }
        @cache.clear
      end
      def clear = (@mapping.clear; @cache.clear)
      def key?(key) = @mapping.key?(key)
      private def perform_fetch(type, *args, &block) = @mapping.fetch(type, block).call(type, *args).freeze
    end
  end
  class Result
    attr_reader :columns, :rows, :affected_rows
    def self.empty(affected_rows: nil) = new([].freeze, [].freeze, {}.freeze, affected_rows: affected_rows).freeze
    def initialize(columns, rows, column_types = nil, affected_rows: nil)
      @columns = columns.each(&:-@).freeze
      @rows = rows
      @hash_rows = nil
      @column_types = column_types.freeze
      @types_hash = nil
      @column_indexes = nil
      @affected_rows = affected_rows
    end
    def column_types
      @types_hash ||= begin
        types = {}
        @columns.each_with_index { |name, index| types[name] = types[index] = (@column_types[index] || Type.default_value) }
        types.freeze
      end
    end
    def column_indexes
      @column_indexes ||= begin
        hash = {}
        columns.each_with_index { |c, i| hash[c] = i }
        hash.freeze
      end
    end
    def show
      return [columns, rows, affected_rows, frozen?].inspect if frozen?
      [columns, columns.frozen?, columns.map(&:frozen?), rows, column_types, column_types.frozen?, column_indexes, column_indexes.frozen?, affected_rows, frozen?].inspect
    end
  end
  module ConnectionAdapters
    module PostgreSQL
      module DatabaseStatements
        def run(res) = cast_result(res)
        private def cast_result(result)
          ar_result = if result.fields.empty?
            ActiveRecord::Result.empty(affected_rows: result.cmd_tuples)
          else
            fields = result.fields
            types = Array.new(fields.size)
            fields.size.times do |index|
              types[index] = get_oid_type(result.ftype(index), result.fmod(index), fields[index])
            end
            ActiveRecord::Result.new(fields, result.values, types.freeze, affected_rows: result.cmd_tuples)
          end
          result.clear
          ar_result
        end
      end
    end
    class PostgreSQLAdapter
      include PostgreSQL::DatabaseStatements
      attr_reader :type_map
      private :type_map
      def initialize = (@type_map = Type::HashLookupTypeMap.new; load_types)
      def load_types
        type_map.register_type(20) { |oid, fmod, _| Type::Named.new("int#{fmod}") }
        type_map.register_type("text", Type::Named.new("text"))
        type_map.register_type(25) { |_, *args| type_map.fetch("text", *args) { Type.default_value } } # alias_type
      end
      def reload = (type_map.clear; load_types)
      def register(oid, n) = type_map.register_type(oid, Type::Named.new(n))
      def get_oid_type(oid, fmod, column_name, sql_type = "")
        $asked += 1
        unless type_map.key?(oid)
          run(res([["oid", 20, -1], ["name", 25, -1]], [[oid, "x"]]))
          raise ArgumentError, "no type for #{column_name}" if oid == 666
          register(oid, "loaded#{oid}") if oid < 1000
        end
        type_map.fetch(oid, fmod, sql_type) { Type.default_value.tap { |t| type_map.register_type(oid, t) } }
      end
    end
  end
end
def res(cols, rows, n = rows.size) = FakeResult.make(cols, rows, n)
$out = []
def try(a, *args)
  r = res(*args)
  x = a.run(r)
  $out << x.show << r.cleared?.inspect
  x
rescue => e
  $out << "#{e.class}: #{e.message}"
end
A = ActiveRecord::ConnectionAdapters::PostgreSQLAdapter
a, b = A.new, A.new
b.register(25, "other text")
two = [["id", 20, -1], ["name", 25, -1]]
`

const resultParityRun = `
20.times { |i| try(a, two, [[i, "n#{i}"], [i + 1, nil]]); try(b, two, [[i, "b"]]) }
3.times { try(a, [["id", 20, 4], ["name", 25, -1]], []) }              # another modifier
3.times { try(a, [["id", 20, -1], ["id", 25, -1]], [[1, "dup"]]) }    # a name twice
3.times { try(a, [], [], 7) }                                          # no columns
3.times { try(a, [["m", 700, -1], ["t", 25, -1]], [[1.5, "x"]]) }      # a type to load, then known
3.times { try(a, [["t", 25, -1], ["m", 701, -1], ["u", 5000, -1]], [["x", 1, 2]]) }
3.times { try(a, [["bad", 666, -1]], [[1]]) }                          # raises
3.times { try(a, two, [[1, "x"]]) }
a.register(25, "new text")                                             # every type is looked up again
3.times { try(a, two, [[1, "x"]]) }
a.reload
3.times { try(a, two, [[1, "x"]]); try(b, two, [[1, "x"]]) }
x, y = try(a, two, [[1, "x"]]), try(a, two, [[2, "y"]])
$out << [x.rows, y.rows, x.columns == y.columns].inspect
x.rows << [3, "z"]
$out << y.rows.inspect
$out << (begin; x.columns << "more"; rescue => e; e.class.name; end)
r = res(two, [[1, "x"]]); r.clear
$out << (begin; a.run(r); rescue => e; "#{e.class} #{e.message}"; end)
$out << (begin; a.run(res(two, :raise)); rescue => e; "#{e.class} #{e.message}"; end)
200.times { |i| try(a, [["c#{i}", 20, i], ["name", 25, -1]], [[i, "x"]]); GC.start if i % 50 == 0 }
class Own < A
  def get_oid_type(oid, fmod, name, t = "") = ActiveRecord::Type::Named.new("own #{name}")
end
o = Own.new
3.times { try(o, two, [[1, "x"]]) }                                    # an adapter with its own types
$fast_asked = $asked
module Patch
  def initialize(*, **) = (super; @rows = [["patched"]])
end
ActiveRecord::Result.prepend(Patch)
3.times { try(a, two, [[1, "x"]]) }
`

// fakeResult is a driver's result with the methods cast_result calls.
type fakeResult struct {
	names    []string
	oids     []uint32
	mods     []int32
	rows     Value
	affected Value
	cleared  bool
}

func (r *fakeResult) AppendColumns(b []byte) ([]byte, bool) {
	if r.cleared || len(r.names) == 0 {
		return b, false
	}
	le := binary.LittleEndian
	b = le.AppendUint32(b, uint32(len(r.names)))
	for i, n := range r.names {
		b = le.AppendUint32(b, r.oids[i])
		b = le.AppendUint32(b, uint32(r.mods[i]))
		b = append(le.AppendUint32(b, uint32(len(n))), n...)
	}
	return b, true
}

func defineFakeResult(mrb *MrbState) {
	c := mrb.DefineClass("FakeResult", mrb.objectClass)
	get := func(v Value) *fakeResult { return mrb.DataGetInterface(v).(*fakeResult) }
	c.DefineClassMethodV("make", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		r := &fakeResult{rows: a[1], affected: a[2]}
		for _, col := range a[0].ary().slice() {
			f := col.ary().slice()
			r.names = append(r.names, f[0].String())
			r.oids = append(r.oids, uint32(f[1].Int()))
			r.mods = append(r.mods, int32(f[2].Int()))
		}
		v := mrb.DataWrapInterface(c, r).Value()
		mrb.ivSetBasic(v.basic(), mrb.Intern("@rows"), a[1]) // keeps them alive
		return v
	}, ArgsAny())
	def := func(name string, f func(r *fakeResult) Value) {
		c.DefineMethodV(name, func(mrb *MrbState, self Value) Value {
			r := get(self)
			if r.cleared && name != "cleared?" {
				return mrb.Raise(mrb.ClassGet("ArgumentError"), "result has been cleared")
			}
			return f(r)
		}, ArgsAny())
	}
	def("fields", func(r *fakeResult) Value {
		out := mrb.AryNew()
		for _, n := range r.names {
			s := mrb.StrNew(n)
			s.basic().frozen = true // as pg does
			mrb.AryPush(out, s)
		}
		return out
	})
	def("ftype", func(r *fakeResult) Value { return IntValue(int64(r.oids[mrb.GetArgsFirst().Int()])) })
	def("fmod", func(r *fakeResult) Value { return IntValue(int64(r.mods[mrb.GetArgsFirst().Int()])) })
	def("values", func(r *fakeResult) Value {
		if r.rows.Type() == MrbTTSymbol {
			return mrb.Raise(mrb.ClassGet("ArgumentError"), "cannot decode")
		}
		return r.rows
	})
	def("cmd_tuples", func(r *fakeResult) Value { return r.affected })
	def("clear", func(r *fakeResult) Value { r.cleared = true; return nilValue })
	def("cleared?", func(r *fakeResult) Value { return BoolValue(r.cleared) })
}

func TestCastResultParity(t *testing.T) {
	bin := compile(t, miniResults+resultParityRun+"$out.join(\"\\n\") + \"\\nasked #{$fast_asked}\"\n", false)
	run := func(off bool) string {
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
		return mrb.String(v)
	}
	ruby := run(true)
	h0, m0 := resCounts.hits.Load(), resCounts.made.Load()
	fast := run(false)
	hits, made := resCounts.hits.Load()-h0, resCounts.made.Load()-m0
	r, f := strings.Split(ruby, "\n"), strings.Split(fast, "\n")
	for i := range r[:len(r)-1] {
		if i >= len(f) || r[i] != f[i] {
			t.Fatalf("result %d:\nruby: %.600q\nfast: %.600q", i, r[i], f[min(i, len(f)-1)])
		}
	}
	for _, want := range []string{"<int-1>", "<int4>", "<other text>", "<new text>", "<loaded700>", "<default>", "<own id>", "patched",
		"ArgumentError: no type for bad", "FrozenError", "ArgumentError result has been cleared", "ArgumentError cannot decode"} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	t.Logf("%d results, %d from the table, %d made; ruby %s, fast %s", len(r), hits, made, r[len(r)-1], f[len(f)-1])
	// the first four lines alone repeat known columns 19+19+2+2 times
	if hits < 42 || made > 240 || r[len(r)-1] == f[len(f)-1] {
		t.Errorf("not done by Go: %d from the table, %d made", hits, made)
	}
}
