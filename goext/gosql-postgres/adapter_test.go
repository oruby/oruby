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
