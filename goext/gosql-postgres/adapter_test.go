package gosqlpostgres

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/oruby/oruby/goext/internal/gemtest"
)

// testConfig is a scratch database's configuration as a Ruby Hash literal,
// e.g. { adapter: "gosql_postgres", host: "/tmp", database: "scratch" }
func testConfig(t *testing.T) string {
	t.Helper()
	config := os.Getenv("GOSQL_TEST_POSTGRES")
	if config == "" {
		t.Skip("GOSQL_TEST_POSTGRES is not set")
	}
	return config
}

func TestActiveRecord(t *testing.T) {
	gemtest.ActiveRecord(t, "gosql/postgres", "postgres", testConfig(t))
}

func TestConnection(t *testing.T) {
	gemtest.Connection(t, "gosql/postgres", "postgres", testConfig(t))
}

// a libpq option pgx does not know must not reach the server, which refuses it
func TestLibpqOptions(t *testing.T) {
	d := postgresDialect{}
	for _, key := range []string{"keepalives", "keepalives_idle", "keepalives_interval", "keepalives_count"} {
		if dsn, err := d.BuildDSN(map[string]any{key: int64(1)}); err != nil || strings.Contains(dsn, key) {
			t.Errorf("%s: %q, %v", key, dsn, err)
		}
	}
	for key, value := range map[string]string{"sslcrl": "/x", "gssencmode": "require", "ssl_min_protocol_version": "TLSv1.3"} {
		if dsn, err := d.BuildDSN(map[string]any{key: value}); err == nil {
			t.Errorf("%s=%s is not refused: %q", key, value, dsn)
		}
	}
	if dsn, _ := d.BuildDSN(map[string]any{"fallback_application_name": "f"}); !strings.Contains(dsn, "application_name=f") {
		t.Error(dsn)
	}
	for _, host := range []string{"::1", "[::1]"} {
		if dsn, _ := d.BuildDSN(map[string]any{"host": host}); !strings.HasPrefix(dsn, "postgres://[::1]:5432") {
			t.Error(dsn)
		}
	}
}

// connections Ruby dropped without close are closed by the garbage collector
func TestDroppedConnections(t *testing.T) {
	config := testConfig(t)
	stop := make(chan struct{})
	defer close(stop)
	go func() { // Go's collector finds what Ruby's let go
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				runtime.GC()
			}
		}
	}()
	gemtest.Run(t, "CONFIG = "+config+`
		require "gosql/postgres"
		c = GoSQL.connect("postgres", CONFIG.merge(application_name: "zz_count"))
		count = -> { c.query("SELECT COUNT(*) FROM pg_stat_activity WHERE application_name = 'zz_drop'").rows[0][0] }
		def drop
			i = 0
			while i < 10
				GoSQL.connect("postgres", CONFIG.merge(application_name: "zz_drop"))
				i += 1
			end
		end
		drop
		raise "not open: #{count.call}" if count.call == 0
		100.times { GC.start; break if count.call <= 1; sleep 0.05 }
		raise "still open: #{count.call}" if count.call > 1
	`)
}

func TestPool(t *testing.T) {
	config := testConfig(t)
	gemtest.Pool(t, "gosql/postgres", "postgres", config)
	gemtest.Run(t, "CONFIG = "+config+`
		require "gosql/postgres"
		pool = GoSQL.pool("postgres", CONFIG.merge(variables: { statement_timeout: 4321 }), size: 2)
		# every connection gets the config's settings, once
		both = 2.times.map { Thread.new { pool.checkout { |c| sleep 0.05; c.query("SHOW statement_timeout").rows[0][0] } } }.map(&:value)
		raise both.inspect unless both == ["4321ms", "4321ms"] && pool.stats[:open] == 2
		# a transaction begun behind other statements does not stay open
		pool.query("SELECT 1; BEGIN")
		open = pool.query("SELECT COUNT(*) FROM pg_stat_activity WHERE state LIKE 'idle in%' AND datname = current_database()").rows
		raise open.inspect unless open == [[0]]
		# nor does a prepared statement
		3.times { pool.checkout { |c| c.prepare("s", "SELECT $1::int + 1"); raise "s" unless c.exec_prepared("s", [1]).rows == [[2]] } }
		raise "isolation" unless pool.transaction("BEGIN ISOLATION LEVEL SERIALIZABLE") { |c| c.query("SHOW transaction_isolation").rows } == [["serializable"]]
	`)
}

// decimals and timestamps are decoded in Go to what pg's decoders make of them
func TestDecodeRows(t *testing.T) {
	gemtest.Run(t, "CONFIG = "+testConfig(t)+`
		require "gosql/postgres"
		require "pg"
		c = GoSQL.connect("postgres", CONFIG)
		times = ["2026-01-02 03:04:05", "2026-07-02 03:04:05.123456", "infinity", "-infinity", "0044-03-15 12:00:00 BC", "12026-01-02 03:04:05", "0001-01-01 00:00:00"]
		numbers = %w[0 -0.5 12.50 100000000000000000000000000000.00000000000000000000000001 NaN Infinity -Infinity 1e40 1e-20]
		d = PG::TextDecoder
		check = lambda do |sql, oid, decoder|
			r = c.query(sql)
			text = r.rows
			raise "oid" unless r.type_oid(0) == oid
			got = GoSQL::Postgres.decode_rows(r, { oid => decoder })
			want = text.map { |v,| v && decoder.decode(v) }
			got.map(&:first).zip(want, text) do |a, b, v|
				same = [a, b].map { |x| [x.class, x.inspect, x.frozen?] + (x.is_a?(Time) ? [x.to_i, x.nsec, x.utc_offset, x.utc?, x.zone] : []) }
				raise "#{decoder.class} #{v}: #{same.inspect}" unless same[0] == same[1]
			end
		end
		["UTC", "Asia/Kolkata"].each do |zone|
			c.exec("SET timezone TO '#{zone}'")
			list = times.map { |v| "('#{v}')" }.join(",")
			[d::TimestampUtc, d::TimestampWithoutTimeZone].each { |k| check.("SELECT v::timestamp FROM (VALUES #{list}, (NULL)) t(v)", 1114, k.new) }
			check.("SELECT v::timestamptz FROM (VALUES #{list}, (NULL)) t(v)", 1184, d::TimestampWithTimeZone.new)
		end
		check.("SELECT v::numeric FROM (VALUES #{numbers.map { |v| "('#{v}')" }.join(",")}, (NULL)) t(v)", 1700, d::Numeric.new)
		check.("SELECT DATE '2026-01-02'", 1082, d::Date.new)
		row = GoSQL::Postgres.decode_rows(c.query("SELECT 1, 'x', 1.5, NULL"), {})
		raise row.inspect unless row == [[1, "x", "1.5", nil]]
	`)
}
