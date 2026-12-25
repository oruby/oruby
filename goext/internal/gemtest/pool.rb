# What a GoSQL::Pool must do on every database. CONFIG and DB ("sqlite",
# "postgres", "mysql") are given.
require "timeout"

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

SLOW = { "sqlite" => "WITH RECURSIVE g(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM g WHERE i<3000000) SELECT count(*) FROM g", "postgres" => "SELECT pg_sleep(0.3)", "mysql" => "SELECT SLEEP(0.3)" }[DB]
b = DB == "postgres" ? "$1" : "?"

pool = GoSQL.pool(DB, CONFIG, size: 3, checkout_timeout: 5)
eq "nothing opened yet", pool.stats[:open], 0
pool.exec("DROP TABLE IF EXISTS gosql_pool")
pool.exec("CREATE TABLE gosql_pool (n INTEGER)")
count = -> { pool.query("SELECT COUNT(*) FROM gosql_pool").rows[0][0] }
eq "affected rows", pool.exec("INSERT INTO gosql_pool VALUES (#{b})", [1]).affected_rows, 1
eq "query", pool.query("SELECT n FROM gosql_pool WHERE n = #{b}", [1]).rows, [[1]]
eq "one after another", pool.stats.values_at(:size, :open, :in_use, :idle), [3, 1, 0, 1]

# threads share the connections
threads = 12.times.map { |i| Thread.new { 10.times { pool.exec("INSERT INTO gosql_pool VALUES (#{b})", [i]) }; pool.query("SELECT #{i}").rows[0][0] } }
eq "threads", threads.map(&:value), (0..11).to_a
eq "their rows", count.call, 121
raise "too many: #{pool.stats}" if pool.stats[:open] > 3 || pool.stats[:in_use] != 0

# slow ones run side by side, and one more waits for its turn
threads = 4.times.map { Thread.new { pool.query(SLOW) } }
threads.each(&:value)
eq "all three", pool.stats[:open], 3

# transactions
eq "a transaction's value", pool.transaction { |c| c.exec("DELETE FROM gosql_pool"); :done }, :done
eq "committed", count.call, 0
raises("its exception", KeyError) { pool.transaction { |c| c.exec("INSERT INTO gosql_pool VALUES (1)"); raise KeyError } }
[1].each { pool.transaction { |c| c.exec("INSERT INTO gosql_pool VALUES (1)"); break } }
pool.checkout { |c| c.begin_transaction; c.exec("INSERT INTO gosql_pool VALUES (1)") }
eq "rolled back", count.call, 0
eq "nothing in use", pool.stats[:in_use], 0
raises("BEGIN", ArgumentError) { pool.query("/* x */ begin") }
raises("COMMIT", ArgumentError) { pool.exec("COMMIT") }
raises("a failed statement", GoSQL::Error) { pool.query("SELECT nothing FROM nowhere") }
eq "after it", pool.query("SELECT 1").rows, [[1]]

# a connection is the block's only
kept = pool.checkout { |c| eq("in use", pool.stats[:in_use], 1); c }
eq "closed after the block", kept.closed?, true
raises("used after the block", GoSQL::Error::ConnectionError) { kept.query("SELECT 1") }
pool.checkout(&:close)
eq "closed in the block", pool.stats[:in_use], 0

# waiting for a connection
small = GoSQL.pool(DB, CONFIG, size: 1, checkout_timeout: 0.2)
small.checkout do
  e = raises("no free connection", GoSQL::Error::TimeoutError) { small.query("SELECT 1") }
  eq "says why", e.message.include?("no connection within 200ms from a pool of 1"), true
end
eq "free again", small.query("SELECT 1").rows, [[1]]
patient = GoSQL.pool(DB, CONFIG, size: 1, checkout_timeout: nil)
patient.checkout do
  raises("Timeout", Timeout::Error) { Timeout.timeout(0.1) { patient.query("SELECT 1") } }
end
order = []
first = Thread.new { patient.checkout { |c| order << 1; sleep 0.1; c.query(SLOW); order << 2 } }
sleep 0.02
patient.query("SELECT 1")
order << 3
first.join
eq "waited for the other thread", order, [1, 2, 3]
killed = Thread.new { patient.checkout { sleep } }
sleep 0.05
killed.kill
killed.join
eq "given back by a killed thread", patient.query("SELECT 1").rows, [[1]]

# a Timeout in a statement costs its connection at most
raises("Timeout in a query", Timeout::Error) { Timeout.timeout(0.05) { patient.query({ "postgres" => "SELECT pg_sleep(9)", "mysql" => "SELECT SLEEP(9)" }[DB] || SLOW.sub("3000000", "300000000")) } }
eq "after the Timeout", patient.query("SELECT 1").rows, [[1]]

raises("size 0", ArgumentError) { GoSQL.pool(DB, CONFIG, size: 0) }
pool.exec("DROP TABLE gosql_pool")
[pool, small, patient].each(&:close)
raises("a closed pool", GoSQL::Error::ConnectionError) { pool.query("SELECT 1") }
