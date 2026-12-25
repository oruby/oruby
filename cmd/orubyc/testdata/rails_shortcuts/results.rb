# cast_result, by the PostgreSQL adapter itself over a server the test plays:
# the SQL is the list of columns (name:oid:modifier) and the rows.
if ENV["REAL_MAP"] # the gem's Concurrent::Map in place of pure's own, as in an application packed with its gems
  lib = "#{ENV["RAILS_GEMS_DIR"]}/concurrent-ruby-1.3.8/lib/concurrent-ruby"
  $LOAD_PATH << lib
  require "concurrent/collection/map/non_concurrent_map_backend"
  # pure's own of this file: the gem's locks up when a default block writes to the map
  $LOAD_PATH.delete(lib)
  require "concurrent/collection/map/synchronized_map_backend"
  $LOAD_PATH << lib
  load "#{lib}/concurrent/map.rb"
  $LOADED_FEATURES << "concurrent/map"
end
require "active_record"
require "active_record/connection_adapters/postgresql_adapter"
ActiveRecord::Result # loaded, as in an application that has started
puts Concurrent::Map.instance_method(:fetch_or_store).source_location.nil?
$pg = PG.connect(host: "127.0.0.1", port: ENV.fetch("PG_PORT").to_i, dbname: "x", user: "x")
# not in the adapter itself: a class with replaced methods is left to Ruby
class Adapter < ActiveRecord::ConnectionAdapters::PostgreSQLAdapter
  def map = type_map
  def cast(res) = cast_result(res)
  def warn(*) = nil
  def load_additional_types(oids) = nil # asks the catalog tables
end
def adapter
  a = Adapter.allocate
  a.instance_variable_set(:@type_map, ActiveRecord::Type::HashLookupTypeMap.new)
  types(a)
end
# as the adapter does once it has asked pg_type
def types(a)
  Adapter.initialize_type_map(a.map)
  { 16 => "bool", 17 => "bytea", 19 => "name", 20 => "int8", 23 => "int4", 25 => "text", 701 => "float8", 1042 => "bpchar", 1043 => "varchar", 1082 => "date",
    1114 => "timestamp", 1184 => "timestamptz", 1700 => "numeric", 2950 => "uuid", 3802 => "jsonb" }.each { |oid, name| a.map.alias_type(oid, name) }
  a
end
def show(r)
  types = ->(h) { h.map { |k, t| [k, t.class.name, t.limit, t.precision, t.scale] } }
  [r.columns, r.columns.frozen?, r.columns.map(&:frozen?), r.rows, types.(r.column_types), r.column_types.frozen?, r.column_indexes, r.column_indexes.frozen?,
   r.affected_rows, r.frozen?, r.to_a, r.cast_values, r.indexed_rows.map(&:to_h)].inspect
end
def try(a, sql)
  res = $pg.exec(sql)
  r = a.cast(res)
  puts "#{sql}: #{show(r)} #{res.cleared?}"
  r
rescue => e
  puts "#{sql}: #{e.class}: #{e.message}"
end
A, B = adapter, adapter
B.map.register_type(25, ActiveRecord::Type::Integer.new)
QUERIES = ["id:20:-1,name:25:-1|1,a|2,b", "id:23:-1|7", "id:23:-1,id:25:-1|1,dup", "ok:16:-1,f:701:-1,s:1043:24|t,1.5,x", "d:1700:655366,i:1700:655364|1.25,3",
  "t:1114:3,z:1184:-1,d:1082:-1|2026-01-02 03:04:05.678,2026-01-02 03:04:05+00,2026-01-02", "j:3802:-1,u:2950:-1|{\"a\":1},00000000-0000-0000-0000-000000000001",
  "odd:99999:-1|x", "id:20:-1,odd:99998:5|1,x", "n:19:-1,c:1042:9,b:17:-1|x,y,\\x00ff", "", "id:20:-1,name:25:-1"]
4.times { QUERIES.each { |q| try(A, q); try(B, q) } }
A.map.register_type(25, ActiveRecord::Type::Boolean.new) # every type is looked up again
3.times { QUERIES.each { |q| try(A, q) } }
A.map.clear
types(A)
3.times { QUERIES.each { |q| try(A, q) } }
x, y = try(A, QUERIES[0]), try(A, QUERIES[0])
x.rows << ["3", "z"]
puts y.rows.inspect
100.times { |i| try(A, "c#{i}:1043:#{i + 4},name:25:-1|v,x") }
