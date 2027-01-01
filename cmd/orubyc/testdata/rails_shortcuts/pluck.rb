# The same pluck and pick again, in and out of Rails' query cache: results,
# their types, the queries that ran and the notifications (pure/pluck_fast.go).
require "active_record"
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
ActiveRecord::Migration.verbose = false
LINES = []
def show(l) = LINES << "#{l} #{begin; r = yield; "#{r.class} #{r.inspect}"; rescue => e; "#{e.class}: #{e.message}"; end}"
v82 = ActiveRecord::VERSION::MINOR >= 2
ActiveRecord::Schema.define { create_table(:its) { |t| t.string :name; t.integer :n; t.decimal :d, precision: 8, scale: 2; t.datetime :at; t.boolean :ok; t.string :type; t.json :js } }
class It < ActiveRecord::Base; self.inheritance_column = nil; enum :n, { low: 1, high: 2 }; alias_attribute :title, :name; end
class Sti < ActiveRecord::Base; self.table_name = "its"; end
class StiB < Sti; end
class Dft < ActiveRecord::Base; self.table_name = "its"; self.inheritance_column = nil; default_scope { where(name: "a1") }; end
t0 = Time.utc(2026, 1, 2, 3, 4, 5)
6.times { |i| It.create!(name: "a#{i % 3}", n: i % 2 + 1, d: i + 0.5, at: t0 + i, ok: i.even?, type: i > 3 ? "StiB" : nil, js: { "k" => i }) }
log = []
ActiveSupport::Notifications.subscribe("sql.active_record") { |*, p| log << [p[:name], p[:sql], p[:cached], p[:row_count], (p[:type_casted_binds].respond_to?(:call) ? p[:type_casted_binds].call : p[:type_casted_binds])] }
cnt, mx = Arel.sql("count(*)"), Arel.sql("max(at)")
qs = { ver: -> { It.pick(cnt, mx) }, verr: -> { It.pick(Arel.sql("count(*)", retryable: true), mx) }, cnt: -> { It.pick(cnt) }, all: -> { It.pluck(:id, :name, :n, :d, :at, :ok, :js) }, id: -> { It.pluck(:id) }, ids: -> { It.ids }, n: -> { It.pluck(:n) }, title: -> { It.pluck(:title) }, str: -> { It.pluck("name") },
  lit: -> { It.pluck(Arel.sql("name")) }, lit2: -> { It.pluck(Arel.sql("its.at"), Arel.sql("d")) }, l0: -> { It.limit(0).pluck(:id) }, l2: -> { It.limit(2).pluck(:at) }, l3: -> { It.limit(3).pluck(:at) }, sti: -> { StiB.pluck(:id) }, stip: -> { Sti.pick(cnt) }, dft: -> { Dft.pluck(:id) }, uns: -> { Dft.unscoped.pluck(:id) },
  whr: -> { It.where(name: "a1").pick(cnt, mx) }, ord: -> { It.order(:id).pluck(:d) }, dis: -> { It.distinct.pluck(:name) }, none: -> { It.none.pluck(:id) }, lock: -> { It.lock.pluck(:id) }, scp: -> { It.where(n: 1).scoping { It.pluck(:id) } }, tbl: -> { It.pluck(It.arel_table[:d]) }, raw: -> { It.pluck("max(id)") rescue $!.class }, bad: -> { It.pluck(Arel.sql("nope_x")) rescue $!.class },
  loaded: -> { It.all.load.pluck(:id, :d) }, conn: -> { ActiveRecord::Base.lease_connection.unprepared_statement { It.limit(2).pluck(:id) } }, unc: -> { It.uncached { It.pick(cnt, mx) } }, sql: -> { It.with_connection { |c| c.select_all("SELECT 1 AS one").rows } }, async: -> { It.async_pluck(:id).value }, skip: -> { It.all.skip_query_cache!.pluck(:id) } }
round = ->(n) { n.times { qs.each { |k, q| log.clear; show(k) { r = q.call; [r, r.inspect, r.frozen?, log.dup] } } } }
round.(2)
It.cache { round.(4); It.create!(name: "new", n: 2, d: 9, at: t0 + 99); round.(3); It.where(name: "new").delete_all; round.(2); qs.each { |k, q| show(k) { a = q.call; a << 1 if a.is_a?(Array) && !a.frozen?; q.call } } }
It.cache { ActiveRecord::Base.transaction { It.create!(name: "tx", n: 1); round.(2); raise ActiveRecord::Rollback }; round.(2) }
It.connection.change_column(:its, :name, :integer) rescue LINES << "cc #{$!.class}"
It.reset_column_information; It.cache { round.(3) }
It.attribute :d, :string; It.cache { round.(3) }
if v82; ActiveRecord.shuffle_unordered_selects = true; It.cache { 3.times { show(:shuf) { [It.pluck(:id).sort, It.limit(1).pluck(:id).size] } } }; ActiveRecord.shuffle_unordered_selects = false; end
It.connection.execute("ALTER TABLE its RENAME TO its2"); It.table_name = "its2"; It.cache { round.(3) }
puts LINES
