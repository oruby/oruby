require "sqlite3"

module BlogStore
  def self.open(path)
    @db = SQLite3::Database.new(path)
    @db.results_as_hash = true
    @db.execute_batch(<<~SQL)
      PRAGMA foreign_keys = ON;
      CREATE TABLE IF NOT EXISTS posts (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        title TEXT NOT NULL,
        body TEXT NOT NULL
      );
      CREATE TABLE IF NOT EXISTS comments (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
        body TEXT NOT NULL
      );
      CREATE INDEX IF NOT EXISTS comments_post_id ON comments(post_id);
    SQL
  end

  def self.db
    @db
  end
end
