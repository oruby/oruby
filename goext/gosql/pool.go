package gosql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// connector makes a driver's connections ready for use: database/sql opens
// them when it needs one, and each gets its session settings once.
type connector struct {
	driver.Connector
	dialect ConnConfigurer
	cfg     map[string]any
}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.dialect.ConfigureConn(ctx, driverExecer{conn}, c.cfg); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// driverExecer is a driver's own connection as an Execer.
type driverExecer struct{ conn driver.Conn }

func (e driverExecer) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	x, ok := e.conn.(driver.ExecerContext)
	if !ok || len(args) > 0 {
		return nil, fmt.Errorf("gosql: %T cannot run %q while connecting", e.conn, query)
	}
	return x.ExecContext(ctx, query, nil)
}

// dsnConnector is for a driver without connectors of its own.
type dsnConnector struct {
	driver driver.Driver
	dsn    string
}

func (c dsnConnector) Connect(context.Context) (driver.Conn, error) { return c.driver.Open(c.dsn) }
func (c dsnConnector) Driver() driver.Driver                        { return c.driver }

// openDB is sql.Open for dialect, whose settings in cfg every connection gets.
func openDB(dialect Dialect, dsn string, cfg map[string]any) (*sql.DB, error) {
	db, err := sql.Open(dialect.SQLDriver(), dsn)
	if err != nil {
		return nil, err
	}
	cc, ok := dialect.(ConnConfigurer)
	if !ok {
		return db, nil
	}
	drv := db.Driver()
	_ = db.Close() // it was opened to find the driver, and has not connected
	var base driver.Connector = dsnConnector{drv, dsn}
	if d, ok := drv.(driver.DriverContext); ok {
		if base, err = d.OpenConnector(dsn); err != nil {
			return nil, err
		}
	}
	return sql.OpenDB(connector{base, cc, cfg}), nil
}

// StateClosed closes a pool Ruby left open when its interpreter ends.
func (p *goSQLPool) StateClosed() { _ = p.db.Close() }

// goSQLPool is a sql.DB shared by threads: each statement, or each checkout,
// has a connection for itself.
type goSQLPool struct {
	driver  string
	dialect Dialect
	db      *sql.DB
	wait    time.Duration // for a free connection; 0: as long as it takes
	size    int
}

// GCLeaf tells pure's collector there is no Ruby Value inside.
func (*goSQLPool) GCLeaf() {}

func (p *goSQLPool) acquire(ctx context.Context) (*sql.Conn, error) {
	if p.wait <= 0 {
		return p.db.Conn(ctx)
	}
	waitCtx, cancel := context.WithTimeout(ctx, p.wait)
	defer cancel()
	conn, err := p.db.Conn(waitCtx)
	if err != nil && waitCtx.Err() != nil && ctx.Err() == nil {
		return nil, fmt.Errorf("no connection within %v from a pool of %d: %w", p.wait, p.size, context.DeadlineExceeded)
	}
	return conn, err
}

// giveBack returns conn to its pool as the next user expects it: outside a
// transaction and without prepared statements. One that cannot be is closed.
func giveBack(d Dialect, conn *sql.Conn, prepared bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var status byte
	if s, ok := d.(TxStater); ok {
		status = s.TxStatus(conn)
	}
	var err error
	if status != 'I' { // or unknown, as with MySQL, where it does no harm
		_, err = conn.ExecContext(ctx, "ROLLBACK")
	}
	if err == nil && prepared {
		_, err = conn.ExecContext(ctx, "DEALLOCATE ALL")
	}
	if err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn }) // makes database/sql close it
	}
	_ = conn.Close()
}

// txControl are the statements that begin or end a transaction.
var txControl = map[string]bool{
	"BEGIN": true, "START": true, "COMMIT": true, "END": true, "ROLLBACK": true, "ABORT": true, "SAVEPOINT": true, "RELEASE": true,
}

var errTxControl = errors.New("a transaction needs one connection: use transaction or checkout")

// run runs one statement on any free connection.
func (p *goSQLPool) run(ctx context.Context, query string, binds []any, noRows bool) (res *Result, acquired bool, err error) {
	conn, err := p.acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	res, err = runStatement(ctx, p.dialect, conn, query, binds, RunOptions{NoRows: noRows})
	if _, ok := p.dialect.(TxStater); ok {
		giveBack(p.dialect, conn, false) // several statements may have begun one
	} else {
		_ = conn.Close()
	}
	return res, true, err
}

func getPool(mrb *oruby.MrbState, self oruby.Value) (*goSQLPool, error) {
	p, ok := rb.Get[*goSQLPool](mrb, self)
	if !ok || p == nil {
		return nil, errors.New("GoSQL::Pool is not initialized")
	}
	return p, nil
}

// seconds is a Ruby number of seconds, 0 for nil.
func seconds(mrb *oruby.MrbState, v oruby.Value) (time.Duration, error) {
	if v.IsNil() {
		return 0, nil
	}
	if !v.IsInteger() && !v.IsFloat() { // ActiveSupport's 5.seconds
		f, err := rt.Funcall(mrb, v, "to_f")
		if err != nil {
			return 0, err
		}
		v = f
	}
	if v.IsInteger() {
		return time.Duration(v.Int64()) * time.Second, nil
	}
	return time.Duration(v.Float64() * float64(time.Second)), nil
}

func definePool(mrb *oruby.MrbState, mod oruby.RClass) {
	cls := mrb.DefineClassUnder(mod, "Pool", mrb.ObjectClass())
	rb.DataClass(cls)

	// __open(driver, config, size, checkout_timeout, idle_timeout, max_lifetime)
	cls.DefineMethod("__open", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		driverName, dialect, dsn, cfg, raised := connectArgs(mrb, args.Item(0), args.Item(1))
		if raised != nil {
			return raised
		}
		size, err := rb.Int(mrb, args.Item(2))
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		if size < 1 {
			return mrb.Raise(mrb.EArgumentError(), "a pool needs a size of at least 1")
		}
		var times [3]time.Duration
		for i := range times {
			if times[i], err = seconds(mrb, args.Item(3+i)); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if s, ok := dialect.(interface{ OneConnection(dsn string) bool }); ok && s.OneConnection(dsn) {
			size, times[1], times[2] = 1, 0, 0
		}
		p := &goSQLPool{driver: driverName, dialect: dialect, wait: times[0], size: int(size)}
		if p.db, err = openDB(dialect, dsn, cfg); err != nil {
			return raiseGoSQLError(mrb, dialect, err, true)
		}
		p.db.SetMaxOpenConns(p.size)
		p.db.SetMaxIdleConns(p.size)
		p.db.SetConnMaxIdleTime(times[1])
		p.db.SetConnMaxLifetime(times[2])
		runtime.SetFinalizer(p, func(p *goSQLPool) { go p.db.Close() })
		rb.Set(mrb, self, p)
		return self
	}, mrb.ArgsReq(6))

	statement := func(name string, noRows bool) {
		cls.DefineMethod(name, func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			p, err := getPool(mrb, self)
			if err != nil {
				return raiseGoSQLError(mrb, nil, err, true)
			}
			args := mrb.GetArgs()
			query, err := rubyToS(mrb, args.Item(0), "to_s")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if verb, _ := Classify(query, backslashEscapes(p.dialect)); txControl[verb] {
				return mrb.Raise(mrb.EArgumentError(), errTxControl.Error())
			}
			var binds []any
			if args.Len() > 1 {
				if binds, err = rubyBindsToGo(mrb, args.Item(1)); err != nil {
					return mrb.RaiseError(err)
				}
			}
			ctx := mrb.GoContext()
			var res *Result
			var acquired bool
			mrb.Blocking(func() { res, acquired, err = p.run(ctx, query, binds, noRows) })
			if err != nil {
				return raiseRunError(mrb, ctx, p.dialect, err, !acquired && !errors.Is(err, context.DeadlineExceeded))
			}
			return mrb.DataWrapInterface(rb.ClassPath(mrb, "GoSQL::Result"), res).Value()
		}, mrb.ArgsArg(1, 1))
	}
	statement("query", false)
	statement("execute", false)
	statement("exec", true)

	// __checkout gives a Connection, whose close gives it back
	cls.DefineMethod("__checkout", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		p, err := getPool(mrb, self)
		if err != nil {
			return raiseGoSQLError(mrb, nil, err, true)
		}
		ctx := mrb.GoContext()
		c := &goSQLConn{driver: p.driver, dialect: p.dialect, pool: p}
		mrb.Blocking(func() {
			if c.conn, err = p.acquire(ctx); err == nil {
				// also if the waiting thread is gone by now
				runtime.SetFinalizer(c, func(c *goSQLConn) { go c.close() })
			}
		})
		if err != nil {
			return raiseRunError(mrb, ctx, p.dialect, err, !errors.Is(err, context.DeadlineExceeded))
		}
		return mrb.DataWrapInterface(rb.ClassPath(mrb, "GoSQL::Connection"), c).Value()
	}, mrb.ArgsNone())

	cls.DefineMethod("begin_sql", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		if p, err := getPool(mrb, self); err == nil {
			if d, ok := p.dialect.(interface{ BeginSQL() string }); ok {
				return mrb.StrNew(d.BeginSQL())
			}
		}
		return mrb.StrNew("BEGIN")
	}, mrb.ArgsNone())

	cls.DefineMethod("stats", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		p, err := getPool(mrb, self)
		if err != nil {
			return raiseGoSQLError(mrb, nil, err, true)
		}
		s := p.db.Stats()
		h := mrb.HashNew()
		for _, kv := range []struct {
			name string
			n    int64
		}{{"size", int64(p.size)}, {"open", int64(s.OpenConnections)}, {"in_use", int64(s.InUse)}, {"idle", int64(s.Idle)}, {"waits", s.WaitCount}} {
			mrb.HashSet(h, mrb.SymbolValue(mrb.Intern(kv.name)), mrb.Int64Value(kv.n))
		}
		return h.Value()
	}, mrb.ArgsNone())

	cls.DefineMethod("close", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		if p, err := getPool(mrb, self); err == nil {
			mrb.Blocking(func() { _ = p.db.Close() })
		}
		return mrb.NilValue()
	}, mrb.ArgsNone())
}
