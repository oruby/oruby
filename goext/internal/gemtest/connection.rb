# What a GoSQL::Connection must do on every database. CONFIG and DB
# ("sqlite", "postgres", "mysql") are given.
require "timeout"
require "bigdecimal"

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

c = GoSQL.connect(DB, CONFIG)
b = DB == "postgres" ? "$1" : "?"
blob, now = { "sqlite" => %w[BLOB DATETIME], "postgres" => %w[BYTEA TIMESTAMP], "mysql" => %w[BLOB DATETIME(6)] }[DB]
id = { "sqlite" => "INTEGER PRIMARY KEY", "postgres" => "SERIAL PRIMARY KEY", "mysql" => "INT AUTO_INCREMENT PRIMARY KEY" }[DB]
c.exec("CREATE TEMPORARY TABLE t (id #{id}, n VARCHAR(50) UNIQUE, x #{blob}, at #{now}, d DATE, ok BOOLEAN)")

# rows come whatever the statement looks like
eq "comment", c.execute("/* app:x */ SELECT 1").rows, [[1]]
eq "line comment", c.execute("-- hi\nSELECT 1").rows, [[1]]
eq "parentheses", c.execute("(SELECT 1) UNION (SELECT 2)").rows.sort, [[1], [2]] unless DB == "sqlite"
eq "RETURNING on its own line", c.execute("INSERT INTO t (n) VALUES ('r')\nRETURNING id").rows, [[1]]
r = c.execute("INSERT INTO t (n) VALUES ('is returning now')")
eq "affected rows", r.affected_rows, 1
eq "insert id", r.last_insert_id, 2 unless DB == "postgres"
eq "no rows affected by DDL", c.execute("CREATE TEMPORARY TABLE t2 (i INT)").affected_rows, 0

# values
at = Time.utc(2026, 1, 2, 3, 4, 5, 123456)
c.query("INSERT INTO t (n, x, at, d) VALUES (#{DB == "postgres" ? "$1, $2, $3, $4" : "?, ?, ?, ?"})", ["čć", "\x00\xFF".b, at, "2026-01-02"])
row = c.query("SELECT n, x, at, d, ok FROM t WHERE n = #{b}", ["čć"]).rows[0]
eq "row", row, ["čć", "\x00\xFF".b, "2026-01-02 03:04:05.123456", "2026-01-02", nil]
eq "encodings", row[0, 2].map(&:encoding), [Encoding::UTF_8, Encoding::BINARY]
text = DB == "mysql" ? "CAST(? AS CHAR)" : "CAST(#{b} AS TEXT)"
eq "big Integer", c.query("SELECT #{text}", [2**70]).rows, [[(2**70).to_s]]
eq "Integer as text", c.query("SELECT #{text}", [5]).rows, [["5"]]
eq "BigDecimal", c.query("SELECT #{text}", [BigDecimal("1.5")]).rows, [["1.5"]]
eq "US-ASCII is text", c.query("SELECT #{text}", ["a".dup.force_encoding("US-ASCII")]).rows, [["a"]]
eq "Hash", c.query("SELECT #{text}", [{ a: [1, nil] }]).rows, [['{"a":[1,null]}']]

# a config Hash that lost a key
config = CONFIG.dup
config[:zz] = 1
config.delete(:zz)
GoSQL.connect(DB, config).close

e = raises("unique", GoSQL::Error) { c.exec("INSERT INTO t (n) VALUES ('r')") }
eq "error code", [e.error_number, e.sql_state], { "sqlite" => [2067, ""], "postgres" => [0, "23505"], "mysql" => [1062, "23000"] }[DB]
c.begin_transaction
c.exec("DELETE FROM t")
c.rollback
eq "rollback", c.query("SELECT COUNT(*) FROM t").rows, [[3]]

# a slow query stops at a Timeout, and holds up no other thread
slow = { "sqlite" => "WITH RECURSIVE g(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM g WHERE i<300000000) SELECT count(*) FROM g", "postgres" => "SELECT pg_sleep(9)", "mysql" => "SELECT SLEEP(9)" }[DB]
other = GoSQL.connect(DB, CONFIG)
th = Thread.new { raises("Timeout", Timeout::Error) { Timeout.timeout(0.6) { other.query(slow) } } }
sleep 0.1
started = Time.now
other.closed?
other.last_insert_id
other.affected_rows
raise "waited #{Time.now - started} s for the query" if Time.now - started > 0.2
th.value
other.close
eq "closed", [other.closed?, other.active?], [true, false]
raises("closed", GoSQL::Error::ConnectionError) { other.query("SELECT 1") }
c.close
