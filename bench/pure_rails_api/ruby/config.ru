require "active_record"

db_path = ENV.fetch("RAILS_BENCH_DB")
ActiveRecord::Base.establish_connection(
  adapter: "sqlite3",
  database: db_path,
  pool: 32,
  timeout: 5000
)
ActiveRecord::Base.connection.execute("PRAGMA journal_mode=WAL;")
ActiveRecord::Base.connection.execute("PRAGMA synchronous=NORMAL;")
ActiveRecord::Base.connection.execute("PRAGMA busy_timeout=5000;")

unless ActiveRecord::Base.connection.table_exists?(:posts)
  ActiveRecord::Schema.define do
    create_table :posts do |t|
      t.string :title, null: false
      t.text :body
      t.timestamps
    end
  end
end

class Post < ActiveRecord::Base
end

if Post.count == 0
  20.times do |i|
    Post.create!(title: "seed-#{i}", body: "hello-#{i}")
  end
end

require_relative "app"
run RAILS_BENCH_APP
