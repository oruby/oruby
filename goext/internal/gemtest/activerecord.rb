# What an ActiveRecord adapter must do, for GoSQL's three. CONFIG and DB
# ("sqlite", "postgres", "mysql") are given.
def eq(what, got, want)
  raise "#{what}: got #{got.inspect}, want #{want.inspect}" unless got == want
end

def raises(what, cls)
  yield
rescue cls => e
  e
else
  raise "#{what}: #{cls} not raised"
end

ActiveRecord::Base.establish_connection(CONFIG)
def db = ActiveRecord::Base.connection

eq "adapter name", db.adapter_name, { "sqlite" => "SQLite", "postgres" => "PostgreSQL", "mysql" => "Mysql2" }[DB]
eq "tagged query", db.select_value("/* app:x */ SELECT 1"), 1
db.drop_table(:gosql_comments, if_exists: true)
db.drop_table(:gosql_posts, if_exists: true)

ActiveRecord::Schema.verbose = false
ActiveRecord::Schema.define do
  create_table(:gosql_posts) do |t|
    t.string :title, null: false, limit: 50
    t.integer :n, default: 7
    t.bigint :big
    t.boolean :ok, default: true
    t.decimal :price, precision: 10, scale: 2
    t.float :f
    t.date :d
    t.datetime :at, precision: 6
    t.binary :bin
    t.text :meta
    t.timestamps
    t.index :title, unique: true
  end
  create_table(:gosql_comments) do |t|
    t.references :post, null: false, foreign_key: { to_table: :gosql_posts }
    t.string :text
  end
end

class Post < ActiveRecord::Base
  self.table_name = "gosql_posts"
  has_many :comments
  attribute :meta, :json
end

class Comment < ActiveRecord::Base
  self.table_name = "gosql_comments"
  belongs_to :post
end

eq "column types", Post.columns.map(&:type), [:integer, :string, :integer, :integer, :boolean, :decimal, :float, :date, :datetime, :binary, :text, :datetime, :datetime]
eq "index", db.indexes(:gosql_posts).map { |i| [i.columns, i.unique] }, [[["title"], true]]
eq "foreign key", db.foreign_keys(:gosql_comments).map(&:to_table), ["gosql_posts"]

at = Time.utc(2026, 1, 2, 3, 4, 5, 123456)
bin = "\x00\xFF\\'".b
values = { title: "čć 'q\\", big: 2**62, ok: false, price: BigDecimal("12.50"), f: 1.5, d: Date.new(2026, 1, 2), at: at, bin: bin, meta: { "a" => [1, nil, "ž"] } }
post = Post.create!(values).reload
values.each { |name, value| eq name, post.public_send(name), value }
eq "binary encoding", post.bin.encoding, Encoding::BINARY
values.except(:meta, :f).each { |name, value| eq "where #{name}", Post.where(name => value).count, 1 }
eq "Integer for a text column", Post.where(title: 5).count, 0
eq "maximum", Post.maximum(:at), at
eq "sum", Post.sum(:n), 7
eq "update_all", Post.update_all(n: 9), 1
eq "rows matched, not changed", Post.where(n: 9).update_all(n: 9), 1

raises("unique", ActiveRecord::RecordNotUnique) { Post.create!(title: post.title) }
raises("not null", ActiveRecord::NotNullViolation) { Post.insert!({ title: nil }) }
raises("foreign key", ActiveRecord::InvalidForeignKey) { Comment.insert!({ post_id: 999_999, text: "x" }) }
raises("syntax", ActiveRecord::StatementInvalid) { db.execute("SELEC 1") }
raises("length", ActiveRecord::ValueTooLong) { Post.create!(title: "x" * 60) } unless DB == "sqlite"

Post.transaction do
  Post.create!(title: "a")
  Post.transaction(requires_new: true) do
    Post.create!(title: "b")
    raise ActiveRecord::Rollback
  end
  raises("unique in a savepoint", ActiveRecord::RecordNotUnique) { Post.transaction(requires_new: true) { Post.create!(title: "a") } }
  Post.create!(title: "c")
end
eq "savepoints", Post.order(:id).pluck(:title), [post.title, "a", "c"]

Post.upsert({ title: "a", n: 77 }, **(DB == "mysql" ? {} : { unique_by: :title }))
eq "upsert", Post.find_by(title: "a").n, 77
post.comments.create!(text: "t")
eq "includes", Post.includes(:comments).find(post.id).comments.map(&:text), ["t"]
eq "delete", Comment.where(text: "t").delete_all, 1

db.insert_fixtures_set({ "gosql_posts" => [{ "title" => "f1", "created_at" => at, "updated_at" => at }, { "title" => "f2", "created_at" => at, "updated_at" => at }] }, ["gosql_comments"])
eq "several statements at once", Post.where(title: %w[f1 f2]).count, 2

db.add_column(:gosql_posts, :extra, :string, default: "it's")
Post.reset_column_information
eq "added column", Post.first.extra, "it's"
db.remove_column(:gosql_posts, :extra)
Post.reset_column_information
eq "after a removed column", Post.find(post.id).title, post.title

require "timeout"
slow = { "sqlite" => "WITH RECURSIVE g(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM g WHERE i<300000000) SELECT count(*) FROM g", "postgres" => "SELECT pg_sleep(9)", "mysql" => "SELECT SLEEP(9)" }[DB]
raises("Timeout", Timeout::Error) { Timeout.timeout(0.1) { db.select_value(slow) } }
eq "after a Timeout", Post.count, 5

if DB == "postgres"
  db.create_table(:gosql_pt, id: :uuid, force: true) { |t| t.jsonb :j; t.integer :nums, array: true; t.string :words, array: true; t.interval :iv; t.timestamptz :tz }
  pt = Class.new(ActiveRecord::Base) { self.table_name = "gosql_pt"; def self.name = "Pt"; attribute :j, :jsonb }
  values = { j: { "k" => 1 }, nums: [1, nil, 3], words: ["a\"b", "c,d", "\\"], iv: 1.day, tz: at }
  row = pt.create!(values).reload
  values.each { |name, value| eq name, row.public_send(name), value }
  eq "execute", db.execute("SELECT 1 AS a, 'x' AS b").to_a, [{ "a" => 1, "b" => "x" }]
  e = raises("DETAIL", ActiveRecord::RecordNotUnique) { Post.create!(title: "a") }
  eq "cause", [e.cause.class.name, e.message.include?("DETAIL:  Key (title)=(a) already exists.")], ["PG::UniqueViolation", true]
  db.drop_table(:gosql_pt)
end

db.reconnect!
eq "after a reconnect", db.select_value("SELECT 1"), 1
db.drop_table(:gosql_comments, if_exists: true)
db.drop_table(:gosql_posts, if_exists: true)
