# Relations, association loads and their SQL, by ActiveRecord itself.
require "active_record"
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
ActiveRecord::Migration.verbose = false
ActiveRecord::Schema.define do
  create_table(:users) { |t| t.string :name; t.integer :age; t.boolean :admin; t.datetime :seen_at }
  create_table(:posts) { |t| t.belongs_to :user; t.string :title; t.integer :kind, default: 0; t.decimal :price, precision: 8, scale: 2; t.string :type }
  create_table(:comments) { |t| t.belongs_to :subject, polymorphic: true; t.belongs_to :user; t.text :body }
  create_table(:tags) { |t| t.string :name }
  create_table(:posts_tags, id: false) { |t| t.belongs_to :post; t.belongs_to :tag }
end
class User < ActiveRecord::Base
  has_many :posts
  has_many :titled, -> { where.not(title: nil).order(:title) }, class_name: "Post"
  has_many :post_comments, through: :posts, source: :comments
  has_one :last_post, -> { order(id: :desc) }, class_name: "Post"
end
class Post < ActiveRecord::Base
  belongs_to :user, optional: true
  has_many :comments, as: :subject
  has_and_belongs_to_many :tags
  enum :kind, { draft: 0, live: 1 }
  scope :cheap, -> { where(price: ..10) }
end
class Note < Post; end
class Comment < ActiveRecord::Base
  belongs_to :subject, polymorphic: true
  belongs_to :user, optional: true
end
class Tag < ActiveRecord::Base; end

3.times do |i|
  u = User.create!(name: "u#{i}'\"", age: 20 + i, admin: i == 1, seen_at: Time.utc(2026, 1, 2 + i))
  2.times do |k|
    p = (k == 0 ? Post : Note).create!(user: u, title: k == 0 ? "t#{i}" : nil, kind: k, price: 5 * i + k)
    p.comments.create!(user: u, body: "c#{i}#{k}")
    p.tags << Tag.create!(name: "g#{i}#{k}")
  end
end

U, P = User.arel_table, Post.arel_table
RELATIONS = {
  all: -> { Post.all }, one: ->(i) { Post.where(id: i) }, nul: -> { Post.where(title: nil) },
  list: ->(i) { Post.where(id: [i, i + 1]) }, mixed: -> { Post.where(id: [1, nil, 3]) }, none: -> { Post.where(id: []) },
  range: ->(i) { Post.where(price: i..(i + 5)) }, excl: ->(i) { User.where(age: i...22) }, open: ->(i) { User.where(age: (20 + i)..) },
  not: ->(i) { Post.where.not(id: i) }, notnul: -> { Post.where.not(title: nil) }, nor: ->(i) { Post.where.not(id: i, title: "t1") },
  or: ->(i) { Post.where(id: i).or(Post.where(title: "t2")) }, str: -> { Post.where("title LIKE ?", "t%") }, raw: -> { Post.where("1 = 1") },
  named: ->(i) { Post.where("id > :i", i: i) }, enum: -> { Post.live }, scope: -> { Post.cheap.live }, sti: -> { Note.all },
  bool: -> { User.where(admin: true) }, time: -> { User.where(seen_at: Time.utc(2026, 1, 3)) }, quote: -> { User.where(name: "u1'\"") },
  cast: -> { Post.where(id: "2") }, big: -> { Post.where(id: 2**70) }, bigs: -> { Post.where(id: [1, 2**70]) }, junk: -> { Post.where(id: "x") },
  order: -> { Post.order(:title, id: :desc) }, inorder: -> { Post.in_order_of(:id, [3, 1]) }, reorder: -> { Post.order(:id).reorder(price: :desc) },
  limit: ->(i) { Post.order(:id).limit(i).offset(1) }, offset: -> { Post.order(:id).offset(2) }, distinct: -> { Post.select(:kind).distinct },
  select: -> { Post.select(:id, "title AS t") }, group: -> { Post.group(:kind).select("kind, COUNT(*) AS n") }, having: -> { Post.group(:user_id).having("COUNT(*) > 1").select(:user_id) },
  joins: -> { Post.joins(:user).where(users: { admin: true }) }, left: -> { User.left_joins(:posts).where(posts: { id: nil }) }, tags: -> { Post.joins(:tags).where(tags: { name: "g00" }) },
  deep: -> { User.joins(posts: :comments).distinct }, sub: -> { User.where(id: Post.live.select(:user_id)) }, exists: -> { User.where(Post.where(P[:user_id].eq(U[:id])).arel.exists) },
  merge: -> { Post.joins(:user).merge(User.where(age: 21).order(:age)) }, merge2: -> { Post.where(id: 1).merge(Post.where(id: 2, title: "t1")) }, unscope: -> { Post.where(id: 1).live.unscope(where: :id) },
  rewhere: -> { Post.where(id: 1).rewhere(id: 2) }, eager: -> { Post.eager_load(:user).order(:id) }, incl: -> { Post.includes(:user, :tags).order(:id) }, comment: -> { Post.where(id: 1).annotate("a */ b") },
  gt: ->(i) { Post.where(P[:id].gt(i).and(P[:title].matches("t%"))) }, lit: -> { Post.where(P[:id].eq(Arel.sql("2"))) }, assoc: -> { Post.where(user: User.first) },
  poly: -> { Comment.where(subject: Post.first) }, from: -> { Post.from(Post.live, :posts) }, cte: -> { Post.with(x: Post.live).from("x AS posts") }, nulls: -> { Post.order(P[:title].asc.nulls_last) },
  tuple: -> { Post.where([:id, :kind] => [[1, 0], [2, 1]]) }, null_rel: -> { Post.none }, lock: -> { Post.lock.where(id: 1) }, distinct_on: -> { Post.where(id: [2, 2, 1]).distinct.order(:id) },
}
ASSOCIATIONS = {
  posts: ->(u) { u.posts }, titled: ->(u) { u.titled }, through: ->(u) { u.post_comments.order(:id) }, last: ->(u) { u.last_post }, back: ->(u) { u.posts.first.user },
  where: ->(u) { u.posts.where(kind: :live) }, comments: ->(u) { u.posts.first.comments }, tags: ->(u) { u.posts.first.tags }, subject: ->(u) { u.post_comments.first.subject },
  size: ->(u) { u.posts.size }, count: ->(u) { u.posts.count }, sum: ->(u) { u.posts.sum(:price) }, ids: ->(u) { u.post_ids }, find: ->(u) { u.posts.find_by(title: nil) },
}

# the SQL as sent, with its binds
$sent = []
ActiveSupport::Notifications.subscribe("sql.active_record") do |*, e|
  $sent << [e[:sql], e[:binds].map { |b| b.respond_to?(:value_for_database) ? b.value_for_database : b }]
end
def text(v)
  case v
  when ActiveRecord::Base then [v.class.name, v.attributes]
  when ActiveRecord::Relation, Array then v.to_a.map { |x| text(x) }
  else v
  end
end
def try(name)
  $sent.clear
  r = yield
  puts "#{name}: #{text(r).inspect} #{$sent.inspect}"
rescue => e
  puts "#{name}: #{e.class}: #{e.message.lines.first} #{$sent.inspect}"
end

# PostgreSQL's visitor, over an adapter that was never connected
require "active_record/connection_adapters/postgresql_adapter"
PG_VISITOR = Arel::Visitors::PostgreSQL.new(ActiveRecord::ConnectionAdapters::PostgreSQLAdapter.allocate)
def pg(rel)
  c = Arel::Collectors::Composite.new(Arel::Collectors::SQLString.new, Arel::Collectors::Bind.new)
  c.retryable = true
  sql, binds = PG_VISITOR.compile(rel.arel.ast, c)
  [sql, binds.map { |b| b.respond_to?(:value_for_database) ? b.value_for_database : b }, c.retryable, c.preparable]
end

4.times do |round|
  RELATIONS.each do |name, make|
    rel = -> { make.arity == 0 ? make.call : make.call(round) }
    try(name) { rel.call.to_a }
    try("#{name} to_sql") { rel.call.to_sql }
    try("#{name} calc") { [rel.call.exists?, rel.call.count(:all)] }
    try("#{name} first") { rel.call.first }
  end
  # apart: a change of visitor starts the table of known queries over
  RELATIONS.each { |name, make| 2.times { try("#{name} pg") { pg(make.arity == 0 ? make.call : make.call(round)) } } }
  User.order(:id).each { |u| ASSOCIATIONS.each { |name, get| try(name) { get.call(u) } } }
end
