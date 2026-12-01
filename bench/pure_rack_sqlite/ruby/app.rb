require "json"
require "sqlite3"

class RackSQLiteApp
  def initialize(db_path, cache_name)
    @db = SQLite3::Database.new(db_path)
    @db.results_as_hash = true
    @cache = ORuby::SharedCache.new(cache_name, max_entries: 1024)
    @json_hdr = { "content-type" => "application/json" }
  end

  def call(env)
    method = env["REQUEST_METHOD"]
    path = env["PATH_INFO"]

    if method == "GET" && path == "/health"
      [200, @json_hdr, ['{"ok":true}']]
    elsif method == "GET" && path == "/posts/cached"
      body = @cache.fetch("posts_v1", 60) do
        rows = @db.execute("SELECT id, title FROM posts ORDER BY id DESC LIMIT 20")
        JSON.generate(rows)
      end
      [200, @json_hdr, [body]]
    elsif method == "GET" && path == "/posts"
      rows = @db.execute("SELECT id, title FROM posts ORDER BY id DESC LIMIT 20")
      [200, @json_hdr, [JSON.generate(rows)]]
    elsif method == "POST" && path == "/posts"
      @db.execute("INSERT INTO posts (title) VALUES (?)", ["bench-post"])
      @cache.delete("posts_v1")
      [201, @json_hdr, ['{"created":true}']]
    else
      [404, @json_hdr, ['{"error":"not_found"}']]
    end
  end
end
