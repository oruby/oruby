# Loaded associations and attributes, read in every state a record can be in
# (pure/record_fast.go). Each step runs several times: a call site takes its
# shortcut on a later call than the first.
require "active_record"
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
ActiveRecord::Migration.verbose = false
LINES = []
def val(v) = v.is_a?(ActiveRecord::Base) ? "#{v.class}##{v.id}" : v.is_a?(Hash) ? "{" + v.map { |k, x| "#{k.inspect}#{k.frozen? ? "f" : ""}=>#{val(x)}" }.join(", ") + "}" : v.is_a?(Array) ? "[" + v.map { val(_1) }.join(", ") + "]" : "#{v.class}:#{v.inspect}:#{v.is_a?(String) ? v.encoding : ""}#{v.frozen? ? "f" : ""}"
def show(l) = LINES << "#{l} #{begin; val(yield); rescue => e; "#{e.class}: #{e.message}"; end}"
ActiveRecord::Schema.define do
  create_table(:authors) { |t| t.string :name; t.string :type; t.integer :boss_id; t.timestamps }
  create_table(:posts) { |t| t.string :title; t.integer :author_id; t.boolean :ok; t.boolean :nope; t.datetime :at; t.date :day; t.decimal :price, precision: 8, scale: 2; t.float :f; t.json :js; t.text :tags; t.integer :state, default: 1; t.binary :bin; t.string :owner_type; t.integer :owner_id; t.string :slug; t.bigint :big }
  create_table(:bios) { |t| t.integer :author_id; t.string :text }
  create_table(:codes, id: false) { |t| t.string :code, primary_key: true; t.string :label }
  create_table(:uses) { |t| t.string :code_id }
end
class Loud < ActiveModel::Type::String; def deserialize(v) = v && super.upcase; end
class Odd < ActiveModel::Type::Integer; def deserialize(v) = v && raise(ArgumentError, "odd #{v}"); end
class Author < ActiveRecord::Base; has_many :posts; has_one :bio; belongs_to :boss, class_name: "Author", optional: true; has_one :boss_bio, through: :boss, source: :bio; end
class Writer < Author; end
class Post < ActiveRecord::Base
  belongs_to :author, optional: true; belongs_to :owner, polymorphic: true, optional: true; belongs_to :gone, class_name: "NoSuchClass", optional: true, foreign_key: :author_id
  belongs_to(:old_author, class_name: "Author", foreign_key: :author_id, optional: true, deprecated: { mode: :raise })
  serialize :tags, coder: JSON; enum :state, { draft: 0, live: 1 }; attribute :slug, Loud.new; attribute :extra, :integer, default: 7; alias_attribute :heading, :title
end
class Bio < ActiveRecord::Base; belongs_to :author; end
class Code < ActiveRecord::Base; self.primary_key = "code"; end
class Use < ActiveRecord::Base; belongs_to :code, optional: true; end
class Mine < ActiveRecord::Base; self.table_name = "posts"; def _read_attribute(n, &b) = n.to_s == "title" ? "mine" : super; def title = "t:#{super}"; belongs_to :author, optional: true; end
class Plain < ActiveRecord::Base; self.table_name = "posts"; belongs_to :author, optional: true; def author = super || :nobody; end
class OddPost < ActiveRecord::Base; self.table_name = "posts"; attribute :big, Odd.new; end
T0 = Time.utc(2026, 1, 2, 3, 4, 5, 678_900)
a1 = Author.create!(name: "Ann"); a2 = Writer.create!(name: "B\u00f6b", boss: a1); Bio.create!(author: a1, text: "bio")
Code.create!(code: "x1", label: "X"); Use.create!(code_id: "x1"); Use.create!
6.times { |i| Post.create!(title: i == 3 ? nil : "p#{i}\u00e9", author: [a1, a2, nil][i % 3], ok: i.even?, nope: nil, at: T0 + i, day: Date.new(2026, 2, i + 1), price: i + 0.25, f: i / 3.0, js: { "a" => [i] }, tags: ["t#{i}"], state: i % 2, bin: "\xff\x00#{i}".b, owner: i.odd? ? a1 : nil, slug: "sl#{i}", big: 2**40 + i) }
ATTRS = %w[id title author_id ok nope at day price f js tags state bin owner_type owner_id slug big]
STEPS = {
  attrs: ->(p) { p.attributes }, attrs_same: ->(p) { [p.attributes["title"].equal?(p.title), p.attributes.equal?(p.attributes)] }, each: ->(p) { ATTRS.map { p.public_send(_1) } },
  aref: ->(p) { ATTRS.map { p[_1] } + [p[:heading], p.heading, p.extra] }, read: ->(p) { ATTRS.map { p._read_attribute(_1) } + [p._read_attribute("nil_such"), p._read_attribute(:title)] },
  reada: ->(p) { ATTRS.map { p.read_attribute(_1) } }, q: ->(p) { [p.title?, p.ok?, p.live?] }, before: ->(p) { p.attributes_before_type_cast }, slice: ->(p) { p.slice(:id, :title, :heading) },
  author: ->(p) { p.author }, assoc: ->(p) { [p.association(:author).loaded?, p.association(:author).equal?(p.association(:author)), p.author.equal?(p.author)] }, owner: ->(p) { p.owner },
  nosuch: ->(p) { p.association(:zip) }, str: ->(p) { p.association("author").loaded? }, gone: ->(p) { p.gone }, old: ->(p) { p.old_author }, name: ->(p) { [p.author&.name, p.author&.boss, p.author&.bio, p.author&.boss_bio] },
  stale: ->(p) { p.author; p.author_id = Author.first.id; x = p.author; p.author_id = nil; y = p.author; p.author_id = Author.last.id; [x, y, p.author, p.changes] },
  set: ->(p) { p.author; p.author = Author.last; [p.author, p.author_id, p.changed] }, setnil: ->(p) { p.author = nil; [p.author, p.author_id, p.association(:author).loaded?] },
  inplace: ->(p) { p.title.to_s; p.title&.<<("!"); p.js["b"] = 1; p.tags << "z"; [p.changed.sort, p.changes, p.attributes] }, inhash: ->(p) { p.attributes["title"]&.<<("?"); [p.title, p.changed, p.attributes["title"]] },
  hset: ->(p) { h = p.attributes; h["title"] = "other"; h.delete("id"); [p.title, p.id, p.attributes.size] }, assign: ->(p) { p.title = :sym; p.ok = "f"; p.big = "12x"; [p.title, p.ok, p.big, p.attributes, p.changed] }, after: ->(p) { p.title = "n"; p.restore_attributes; [p.title, p.attributes, p.changed?] },
  write: ->(p) { p[:f] = "1.5"; p.write_attribute(:title, 5); [p.f, p.title, p._read_attribute("f")] }, frozen: ->(p) { p.attributes; p.freeze; [p.title, p.attributes, (p.title = "x")] }, dup: ->(p) { p.title; d = p.dup; d.title&.<<("d"); [d.id, d.title, p.title, d.attributes, d.author] },
  clone: ->(p) { c = p.clone; c.title = "c"; [p.title, c.title, p.attributes["title"]] }, reload: ->(p) { p.title = "zz"; p.author; p.reload; [p.title, p.association(:author).loaded?, p.author] }, reset: ->(p) { p.author; p.association(:author).reset; [p.association(:author).loaded?, p.author] },
  save: ->(p) { Post.transaction { p.update!(title: "saved", author: Author.last); x = [p.title, p.author, p.attributes["title"], p.saved_changes.keys.sort]; p.title; LINES << val(x); raise ActiveRecord::Rollback }; [p.title, p.changed] }, marshal: ->(p) { q = Marshal.load(Marshal.dump(p)); [q.title, q.attributes == p.attributes, q.author] },
  json: ->(p) { p.as_json }, eq: ->(p) { [p == Post.find(p.id), p.hash == Post.find(p.id).hash, p.to_param, p.cache_key] }, has: ->(p) { [p.has_attribute?(:title), p.attribute_present?(:title), p.attribute_names.size] }, strict: ->(p) { p.strict_loading!; p.author },
  becomes: ->(p) { q = p.becomes(Plain); [q.title, q.author, q.attributes.size] }, tz: ->(p) { Time.use_zone("Tokyo") { p.at } }, type: ->(p) { p.author.class }, insp: ->(p) { p.inspect }, promise: ->(p) { p.association(:author).async_load_target if p.association(:author).respond_to?(:async_load_target); p.author }
}
def sets = { all: -> { Post.order(:id).to_a }, inc: -> { Post.includes(:author, :owner).order(:id).to_a }, eager: -> { Post.eager_load(:author).order(:id).to_a }, some: -> { Post.select(:id, :title).order(:id).to_a }, noid: -> { Post.select(:title, :author_id).order(:id).to_a }, more: -> { Post.select("posts.*, 1 + 1 AS two, 'x' AS title2").order(:id).to_a }, alias: -> { Post.select("id, 5 AS title, author_id").order(:id).to_a }, sql: -> { Post.find_by_sql("SELECT * FROM posts ORDER BY id") }, new: -> { [Post.new, Post.new(title: "n", author: Author.first)] }, mine: -> { Mine.order(:id).to_a }, plain: -> { Plain.order(:id).to_a } }
2.times { sets.each { |k, mk| STEPS.each { |s, f| mk.call.each_with_index { |p, i| next if i > 3; show("#{k} #{s} #{i}") { f.call(p) }; show("#{k} #{s} #{i} again") { f.call(p) } if i < 2 } } } }
sets[:more].call.each { |p| show("two") { [p.two, p["two"], p.title2, p.attributes["two"], p._read_attribute("two")] } }
3.times { OddPost.order(:id).each { |p| show("odd") { p.big }; show("odd attrs") { p.attributes }; show("odd read") { p._read_attribute("big") } } }
3.times { Author.order(:id).each { |a| show("h1") { [a.bio, a.bio.equal?(a.bio), a.posts.map(&:title), a.association(:bio).loaded?, a.boss_bio] }; show("h1set") { a.bio = nil; a.bio } if a.id == 99 } }
3.times { Use.order(:id).each { |u| show("str key") { [u.code, u.code.equal?(u.code), (u.code_id = +"x1"; u.code), (u.code_id = "zz"; u.code)] } } }
aa = Author.find(a1.id); aa.bio; aa.bio = Bio.new(text: "two"); show("has_one set") { [aa.bio.text, aa.bio.author.equal?(aa), aa.association(:bio).loaded?] }
# Rails' methods replaced while in use
p1 = Post.includes(:author).first; 3.times { p1.author; p1.title; p1.attributes }
Post.class_eval { def _read_attribute(n, ...) = n == "author_id" ? 2 : super }
3.times { show("own read") { [p1.author_id, p1.author, p1.title, p1._read_attribute("author_id")] } }
module Patch; def association(n) = (LINES << "assoc #{n}"; super); end
Post.include(Patch); 2.times { show("inc") { p1.author } }; Post.prepend(Patch); 3.times { show("prep") { p1.author } }
ActiveRecord::Associations::SingularAssociation.class_eval { def reader = :patched }; 3.times { show("patched") { [p1.author, Bio.first.author] } }
Writer.attribute :name, Loud.new; 3.times { show("retyped") { Author.order(:id).map(&:name) } }
ActiveModel::Type::String.class_eval { private def cast_value(v) = "cast #{v}" }; 3.times { show("type") { [Author.first.name, Author.first.attributes.except("created_at", "updated_at")] } }
puts LINES
