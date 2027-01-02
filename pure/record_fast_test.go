package pure

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

// miniRecord is what pure/record_fast.go stands in for, as Rails 8.1 has it
// (the real gems: cmd/orubyc/testdata/rails_shortcuts/records.rb).
const miniRecord = `
module ActiveModel
  module Type
    class Value; def deserialize(v) = cast(v); def cast(v) = (cast_value(v) unless v.nil?); private def cast_value(v) = v; end
    class Integer < Value; def deserialize(v) = v.nil? || v == "" ? nil : v.to_i; end
    class String < Value; private def cast_value(v) = case v when true then "t" when false then "f" else ::String.new(v.to_s) end; end
    class Boolean < Value; private def cast_value(v) = v == "" ? nil : ![false, 0, "0", "f"].include?(v); end
  end
  class LazyAttributeSet
    def initialize(values, types, extra) = (@values = values; @types = types; @additional_types = extra; @attributes = {}; @casted_values = {})
    def fetch_value(name)
      if a = @attributes[name] then return a end
      @casted_values.fetch(name) do
        raise KeyError, name unless @values.key?(name)
        @casted_values[name] = @additional_types.fetch(name, @types[name]).deserialize(@values[name])
      end
    end
    def write(name, v) = @attributes[name] = v
    def to_hash = (@values.keys | @types.keys).to_h { |k| [k, @values.key?(k) ? fetch_value(k) : "no #{k}"] }
  end
end
module ActiveRecord
  module VERSION; MAJOR = 8; MINOR = 1; end
  class Result; class IndexedRow
    def initialize(i, r) = (@column_indexes = i; @row = r)
    def key?(k) = @column_indexes.key?(k)
    def [](k) = (i = @column_indexes[k]) && @row[i]
    def keys = @column_indexes.keys
  end; end
  module Reflection
    class MacroReflection; def initialize(k, fk, dep = nil) = (@klass = k; @foreign_key = fk; @deprecated = dep); attr_reader :klass, :foreign_key; def deprecated? = @deprecated; end
    class AssociationReflection < MacroReflection; end
    class BelongsToReflection < AssociationReflection; end
    class HasOneReflection < AssociationReflection; end
    class HasManyReflection < AssociationReflection; end
  end
  module Associations
    module Deprecation; def self.guard(r) = (yield; $log << "deprecated" if r.deprecated?; nil); end
    class Association
      def initialize(o, r) = (@owner = o; @reflection = r; @loaded = false; @stale_state = nil)
      attr_reader :reflection
      def target = @target
      def put(t) = (@target = t; @loaded = true; @stale_state = stale_state; self)
      def stale_target? = @loaded && @stale_state != stale_state
      def stale_state = nil
    end
    class SingularAssociation < Association
      def reader = ($log << "reload" and put(:reloaded) if !@loaded || stale_target?; target)
    end
    class BelongsToAssociation < SingularAssociation; def stale_state = @owner._read_attribute(@reflection.foreign_key); end
    class HasOneAssociation < SingularAssociation; end
    def association(name) = (@association_cache[name] or raise "no #{name}")
    def association_instance_get(n) = @association_cache[n]
    def deprecated_associations_api_guard(a, n) = Deprecation.guard(a.reflection) { n }
  end
  module AttributeMethods
    module Read; def _read_attribute(n, &b) = @attributes.fetch_value(n, &b); def _read_attribute!(n) = @attributes.fetch_value(n); end
    def attributes = @attributes.to_hash
  end
end
AR = ActiveRecord; T = ActiveModel::Type
class Rec
  include AR::Associations, AR::AttributeMethods, AR::AttributeMethods::Read
  attr_reader :association_cache
  def set = @attributes
  def initialize(a) = (@attributes = a; @association_cache = {})
  def boss = (a = association(:boss); deprecated_associations_api_guard(a, :boss); a.reader)
end
class Loud < T::String; def deserialize(v) = super.to_s.upcase; end
class Bad < T::Integer; def deserialize(v) = raise(ArgumentError, "bad #{v}"); end
TYPES = { "id" => T::Integer.new, "name" => T::String.new, "ok" => T::Boolean.new, "loud" => Loud.new, "boss_id" => T::Integer.new }
IDX = TYPES.keys.each_with_index.to_h
def rec(row, types = TYPES) = Rec.new(ActiveModel::LazyAttributeSet.new(AR::Result::IndexedRow.new(IDX, row), types, {}))
$log = []
def try = yield.inspect rescue "#{$!.class} #{$!.message}"
def work
  out = []
  [[1, "Ann", 1, "x", 7], [2, "B\u00f6", 0, nil, "8"], ["3", nil, "f", "y", nil], [nil, 5, true, "", 0]].each do |row|
    r = rec(row); b = rec([7, "Boss", 1, "", nil])
    3.times { out << try { TYPES.keys.map { r._read_attribute(_1) } }; out << try { r.attributes }; out << try { r._read_attribute!("none") }; out << try { r.set.fetch_value("name") } }
    out << r._read_attribute("name").equal?(r._read_attribute("name")) << r.attributes["name"].equal?(r._read_attribute("name"))
    r._read_attribute("name")&.<<("!"); out << r.attributes
    bt = AR::Associations::BelongsToAssociation.new(r, AR::Reflection::BelongsToReflection.new(Rec, "boss_id"))
    r.association_cache[:boss] = bt.put(b)
    3.times { out << r.boss.equal?(b) << r.association(:boss).equal?(bt) << try { r.association(:no) } << try { r.association("boss") } }
    r.set.write("boss_id", 99); 2.times { out << try { r.boss } }
    one = AR::Associations::HasOneAssociation.new(r, AR::Reflection::HasOneReflection.new(Rec, "x", true)); r.association_cache[:boss] = one
    2.times { out << try { r.boss } }; one.put(nil); 2.times { out << try { r.boss } }
  end
  bad = rec([1, "a", 1, "", 2], TYPES.merge("id" => Bad.new)); 3.times { out << try { bad._read_attribute("id") } << try { bad.attributes } }
  out << $log.size
end
res = Array.new(3) { work }.flatten.map(&:inspect)
class Rec; def _read_attribute(n) = n == "name" ? "mine" : super; end
res += work.flatten.map(&:inspect)
module Pre; def association(n) = (($log << n); super); end
Rec.prepend(Pre); res += work.flatten.map(&:inspect)
T::String.class_eval { private def cast_value(v) = "cast #{v}" }
res += work.flatten.map(&:inspect)
AR::Associations::SingularAssociation.class_eval { def reader = :patched }
res += work.flatten.map(&:inspect)
res.join("\n")
`

// miniRecord82 is the same for Rails 8.2, whose records keep their row by
// position.
func miniRecord82(t *testing.T) string {
	from := miniRecord[strings.Index(miniRecord, "  class LazyAttributeSet\n"):strings.Index(miniRecord, "module ActiveRecord\n")]
	return replaceAll(t, miniRecord, "MINOR = 1", "MINOR = 2", from, `
  class IndexedRow; UNSET = Object.new; end
  class Ctx; def initialize(t, i) = (@types = t; @indexes = i); attr_reader :types, :indexes; end
  class LazyIndexedAttributeSet
    UNCAST = Object.new
    def initialize(row, types) = (@row = row; @ctx = Ctx.new(types.values, IDX); @indexes = IDX; @casted_values = Array.new(row.size, UNCAST); @attributes = nil)
    def fetch_value(n) = (i = @indexes[n]) && fetch_value_at(i)
    def fetch_value!(n) = (i = @indexes[n]) ? fetch_value_at(i) : raise(KeyError, n)
    def fetch_value_at(i)
      return @casted_values[i] unless @casted_values[i].equal?(UNCAST)
      if @attributes && @attributes[i] then return @attributes[i] end
      @casted_values[i] = @ctx.types[i].deserialize(@row[i])
    end
    def write(n, v) = (@casted_values[@indexes[n]] = UNCAST; (@attributes ||= [])[@indexes[n]] = v)
    def to_hash = @indexes.keys.to_h { |k| [k, fetch_value(k)] }
  end
end
`, "  module Associations\n", `  module Key; class Single; def initialize(n) = @name = n; def map_value = yield(@name); end; end
  module Associations
`, "def stale_state = @owner._read_attribute(@reflection.foreign_key)", "def initialize(o, r) = (super; @foreign_key = Key::Single.new(r.foreign_key)); def stale_state = @foreign_key.map_value { |k| @owner._read_attribute!(k) }",
		"def _read_attribute!(n) = @attributes.fetch_value(n);", "def _read_attribute!(n) = @attributes.fetch_value!(n); def _read_attribute_at!(i) = @attributes.fetch_value_at(i);",
		"ActiveModel::LazyAttributeSet.new(AR::Result::IndexedRow.new(IDX, row), types, {})", "ActiveModel::LazyIndexedAttributeSet.new(row, types)",
		"out << try { r.attributes };", "out << try { r.attributes } << try { [0, 1, 4, 9, -1].map { |i| r._read_attribute_at!(i) } };")
}

func TestRecordParity(t *testing.T) {
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Records: railsparts.SlotRows})
	reads := recordCounts.reads.Load()
	r82, f82 := runIdiomParity(t, miniRecord82(t))
	sameLines(t, r82, f82)
	if recordCounts.reads.Load()-reads < 100 {
		t.Errorf("Rails 8.2: only %d attributes by Go", recordCounts.reads.Load()-reads)
	}
	withRailsParts(t, map[string]railsparts.Variant{railsparts.Records: 0})
	n := recordCounts.associations.Load() + recordCounts.reads.Load()
	r, c, h := recordCounts.readers.Load(), recordCounts.casts.Load(), recordCounts.hashes.Load()
	ruby, fast := runIdiomParity(t, miniRecord)
	sameLines(t, ruby, fast)
	if !strings.Contains(ruby, "reload") && !strings.Contains(ruby, ":reloaded") {
		t.Error("no stale association among the cases")
	}
	if recordCounts.associations.Load()+recordCounts.reads.Load() == n || recordCounts.readers.Load() == r || recordCounts.casts.Load() == c || recordCounts.hashes.Load() == h {
		t.Errorf("Go answered nothing of a kind: %d %d %d %d", recordCounts.associations.Load()+recordCounts.reads.Load()-n,
			recordCounts.readers.Load()-r, recordCounts.casts.Load()-c, recordCounts.hashes.Load()-h)
	}
	// of another Rails they stay off
	withRailsParts(t, map[string]railsparts.Variant{})
	n = recordCounts.associations.Load()
	runIdiomParity(t, miniRecord)
	if recordCounts.associations.Load() != n {
		t.Error("Go answered without a checked Rails")
	}
}
