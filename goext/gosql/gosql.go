package gosql

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/goext/internal/glue"
	"github.com/oruby/oruby/rt"
)

//go:embed gosql.rb
var gosqlRb []byte

//go:generate ../../mruby/build/host/bin/mrbc -o gosql.mrb gosql.rb

//go:embed gosql.mrb
var gosqlMrb []byte

const Version = "0.1.0"

func init() {
	oruby.LazyGem("gosql", initGoSQL)
}

// Ensure initializes the GoSQL module in mrb if it has not been loaded yet
// and returns it. Driver sub-gems call this during lazy initialization.
func Ensure(mrb *oruby.MrbState) oruby.RClass {
	if !mrb.ClassDefined("GoSQL") {
		initGoSQL(mrb)
	}
	return mrb.ModuleGet("GoSQL")
}

// RegisterAdapter makes names ActiveRecord adapters of a driver gem: each is
// required as active_record/connection_adapters/<name>_adapter, which runs
// the gem's Ruby (src, its bytecode mrbc). gosql.rb tells ActiveRecord.
func RegisterAdapter(src, mrbc []byte, names ...string) {
	for i, name := range names {
		path := "active_record/connection_adapters/" + name + "_adapter"
		if i > 0 {
			oruby.GemAlias(path, "active_record/connection_adapters/"+names[0]+"_adapter")
			continue
		}
		oruby.LazyGem(path, func(mrb *oruby.MrbState) any {
			Ensure(mrb)
			if err := glue.LoadE(mrb, "<internal:"+name+">", src, mrbc); err != nil {
				return &oruby.InitError{Err: err}
			}
			return nil
		})
	}
}

func initGoSQL(mrb *oruby.MrbState) any {
	mod := mrb.DefineModule("GoSQL")
	mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew(Version))

	stdErr := mrb.ExcGet("StandardError")
	errCls := mrb.DefineClassUnder(mod, "Error", stdErr)
	mrb.DefineClassUnder(errCls, "ConnectionError", errCls)
	mrb.DefineClassUnder(errCls, "TimeoutError", errCls)

	defineModuleMethods(mrb, mod)
	defineResult(mrb, mod)
	defineConnection(mrb, mod)
	definePool(mrb, mod)

	glue.Load(mrb, "<internal:gosql>", gosqlRb, gosqlMrb)
	return nil
}

// ---------------------------------------------------------------------------
// Error & conversion helpers
// ---------------------------------------------------------------------------

// raiseGoSQLError raises err as a GoSQL::Error; connErr makes it a
// ConnectionError whatever it is.
func raiseGoSQLError(mrb *oruby.MrbState, dialect Dialect, err error, connErr bool) oruby.MrbValue {
	clsPath := "GoSQL::Error"
	switch {
	case connErr || connLost(dialect, err):
		clsPath = "GoSQL::Error::ConnectionError"
	case errors.Is(err, context.DeadlineExceeded):
		clsPath = "GoSQL::Error::TimeoutError"
	}
	message := err.Error()
	var errNum int
	var sqlState string
	var fields map[string]string
	if dialect != nil {
		if n, s, ok := dialect.ErrorCode(err); ok {
			errNum, sqlState = n, s
		}
		if d, ok := dialect.(ErrorDescriber); ok {
			if m, f, ok := d.DescribeError(err); ok {
				message, fields = m, f
			}
		}
	}
	cls := rb.ClassPath(mrb, clsPath)
	exc, newErr := rt.Funcall(mrb, cls.Value(), "new", mrb.StrNew(message))
	if newErr != nil {
		return mrb.RaiseError(newErr)
	}
	mrb.IVSet(exc, mrb.Intern("@error_number"), oruby.Int(errNum))
	mrb.IVSet(exc, mrb.Intern("@sql_state"), mrb.StrNew(sqlState))
	h := mrb.HashNew()
	for k, v := range fields {
		mrb.HashSet(h, mrb.StrNew(k), mrb.StrNew(v))
	}
	mrb.IVSet(exc, mrb.Intern("@fields"), h.Value())
	mrb.ExcRaise(exc)
	return mrb.NilValue()
}

// raiseRunError raises what ended a statement: a signal's exception or the
// Timeout.timeout block's own if one stopped it, else err.
func raiseRunError(mrb *oruby.MrbState, ctx context.Context, dialect Dialect, err error, connErr bool) oruby.MrbValue {
	if serr := mrb.CheckSignals(); serr != nil {
		return mrb.RaiseError(serr)
	}
	if ctx.Err() != nil {
		if terr := mrb.ContextErr(ctx); terr != nil {
			return mrb.RaiseError(terr)
		}
	}
	return raiseGoSQLError(mrb, dialect, err, connErr)
}

func rubyHashToGoMap(mrb *oruby.MrbState, h oruby.Value) (map[string]any, error) {
	out := map[string]any{}
	if !h.IsHash() {
		return out, nil
	}
	// a copy: to_s below runs Ruby, which may change the Hash
	for _, kv := range append([][2]oruby.Value(nil), oruby.RHashEntries(h)...) {
		if kv[0].Type() == oruby.MrbTTUndef { // a deleted entry
			continue
		}
		k, err := rubyToS(mrb, kv[0], "to_s")
		if err != nil {
			return nil, err
		}
		if out[k], err = rubyToGoValue(mrb, kv[1]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func rubyToS(mrb *oruby.MrbState, v oruby.Value, method string, args ...interface{}) (string, error) {
	s, err := rt.Funcall(mrb, v, method, args...)
	if err != nil {
		return "", err
	}
	return mrb.String(s), nil
}

func rubyToGoValue(mrb *oruby.MrbState, v oruby.Value) (any, error) {
	switch v.Type() {
	case oruby.MrbTTFalse:
		if v.IsNil() {
			return nil, nil
		}
		return false, nil
	case oruby.MrbTTTrue:
		return true, nil
	case oruby.MrbTTInteger:
		return v.Int64(), nil
	case oruby.MrbTTFloat:
		return v.Float64(), nil
	case oruby.MrbTTString:
		if oruby.StrBinary(v) { // or US-ASCII, which is text
			enc, err := rt.Funcall(mrb, v, "encoding")
			if err != nil {
				return nil, err
			}
			if name, err := rubyToS(mrb, enc, "to_s"); err != nil || name == "ASCII-8BIT" || name == "BINARY" {
				return append([]byte{}, v.Bytes()...), err
			}
		}
		return v.String(), nil
	case oruby.MrbTTSymbol:
		return mrb.SymName(v.Symbol()), nil
	case oruby.MrbTTHash:
		return rubyHashToGoMap(mrb, v)
	case oruby.MrbTTArray:
		return rubyArrayToGoSlice(mrb, v)
	}
	// a Time, or what acts like one (ActiveSupport::TimeWithZone)
	if mrb.RespondTo(v, mrb.Intern("nsec")) && mrb.RespondTo(v, mrb.Intern("strftime")) && mrb.RespondTo(v, mrb.Intern("to_i")) {
		sec, err := rt.Funcall(mrb, v, "to_i")
		if err != nil {
			return nil, err
		}
		nsec, err := rt.Funcall(mrb, v, "nsec")
		if err != nil {
			return nil, err
		}
		return time.Unix(sec.Int64(), nsec.Int64()).UTC(), nil
	}
	if mrb.ClassOf(v).Name() == "BigDecimal" {
		return rubyToS(mrb, v, "to_s", mrb.StrNew("F")) // not 0.15e1
	}
	return rubyToS(mrb, v, "to_s") // an Integer over 64 bits, a Date
}

func rubyArrayToGoSlice(mrb *oruby.MrbState, v oruby.Value) ([]any, error) {
	items := append([]oruby.Value(nil), oruby.RArraySlice(v)...)
	out := make([]any, len(items))
	for i, item := range items {
		var err error
		if out[i], err = rubyToGoValue(mrb, item); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func goToRubyValue(mrb *oruby.MrbState, v any) oruby.Value {
	switch x := v.(type) {
	case nil:
		return mrb.NilValue()
	case int64:
		return mrb.Int64Value(x)
	case uint64:
		return mrb.Uint64Value(x)
	case float64:
		return mrb.FloatValue(x)
	case bool:
		return mrb.BoolValue(x)
	case []byte:
		s := mrb.BytesValue(x)
		_, _ = rt.Funcall(mrb, s, "force_encoding", mrb.StrNew("BINARY"))
		return s
	case string:
		return mrb.StrNew(x)
	default:
		return mrb.StrNew(fmt.Sprint(x))
	}
}

// ResultOf is the Result of a GoSQL::Result.
func ResultOf(mrb *oruby.MrbState, v oruby.Value) (*Result, bool) {
	r, ok := rb.Get[*Result](mrb, v)
	return r, ok && r != nil
}

// RubyValue is a Result's value in Ruby.
func RubyValue(mrb *oruby.MrbState, v any) oruby.Value { return goToRubyValue(mrb, v) }

func rubyBindsToGo(mrb *oruby.MrbState, v oruby.Value) ([]any, error) {
	if !v.IsArray() {
		return nil, nil
	}
	return rubyArrayToGoSlice(mrb, v)
}

// ---------------------------------------------------------------------------
// Module methods on GoSQL
// ---------------------------------------------------------------------------

func defineModuleMethods(mrb *oruby.MrbState, mod oruby.RClass) {
	mrb.DefineModuleFunction(mod, "drivers", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		drivers := AllDrivers()
		ary := mrb.AryNewCapa(len(drivers))
		for _, d := range drivers {
			mrb.AryPush(ary, mrb.StrNew(d))
		}
		return ary
	}, mrb.ArgsNone())

	mrb.DefineModuleFunction(mod, "escape", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		d := resolveDialect(mrb.String(args.Item(0)))
		return mrb.StrNew(d.EscapeString(mrb.String(args.Item(1))))
	}, mrb.ArgsReq(2))

	mrb.DefineModuleFunction(mod, "quote_column_name", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		d := resolveDialect(mrb.String(args.Item(0)))
		return mrb.StrNew(d.QuoteColumnName(mrb.String(args.Item(1))))
	}, mrb.ArgsReq(2))

	mrb.DefineModuleFunction(mod, "build_dsn", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		d := resolveDialect(mrb.String(args.Item(0)))
		cfg := args.Item(1)
		var dsn string
		var err error
		if cfg.IsString() {
			dsn = cfg.String()
		} else {
			m, merr := rubyHashToGoMap(mrb, cfg)
			if merr != nil {
				return mrb.RaiseError(merr)
			}
			dsn, err = d.BuildDSN(m)
		}
		if err != nil {
			return raiseGoSQLError(mrb, d, err, false)
		}
		return mrb.StrNew(dsn)
	}, mrb.ArgsReq(2))

	mrb.DefineModuleFunction(mod, "connect", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		driver := args.Item(0)
		cfg := mrb.NilValue()
		if args.Len() >= 2 {
			cfg = args.Item(1)
		}
		cls := rb.ClassPath(mrb, "GoSQL::Connection")
		conn, err := rt.Funcall(mrb, cls.Value(), "new", driver, cfg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return conn
	}, mrb.ArgsArg(1, 1))
}

// ---------------------------------------------------------------------------
// GoSQL::Result
// ---------------------------------------------------------------------------

func getResult(mrb *oruby.MrbState, self oruby.Value) *Result {
	r, _ := rb.Get[*Result](mrb, self)
	return r
}

func rowValue(mrb *oruby.MrbState, row []any) oruby.Value {
	ary := mrb.AryNewCapa(len(row))
	for _, v := range row {
		mrb.AryPush(ary, goToRubyValue(mrb, v))
	}
	return ary.Value()
}

func resultRowsValue(mrb *oruby.MrbState, r *Result) oruby.Value {
	ary := mrb.AryNewCapa(len(r.Rows))
	for _, row := range r.Rows {
		ai := mrb.GCArenaSave()
		mrb.AryPush(ary, rowValue(mrb, row))
		mrb.GCArenaRestore(ai)
	}
	return ary.Value()
}

func defineResult(mrb *oruby.MrbState, mod oruby.RClass) {
	cls := mrb.DefineClassUnder(mod, "Result", mrb.ObjectClass())
	rb.DataClass(cls)
	mrb.IncludeModule(cls, mrb.ModuleGet("Enumerable"))

	cls.DefineMethod("columns", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		if r == nil {
			return mrb.AryNew()
		}
		ary := mrb.AryNewCapa(len(r.Columns))
		for _, c := range r.Columns {
			mrb.AryPush(ary, mrb.StrNew(c))
		}
		return ary
	}, mrb.ArgsNone())

	cls.DefineMethod("column_types", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		if r == nil {
			return mrb.AryNew()
		}
		ary := mrb.AryNewCapa(len(r.Types))
		for _, t := range r.Types {
			mrb.AryPush(ary, mrb.StrNew(t))
		}
		return ary
	}, mrb.ArgsNone())

	// PostgreSQL's type OID and modifier of column i, nil elsewhere
	typeFn := func(get func(r *Result, i int) (int64, bool)) oruby.MrbFuncT {
		return func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			i, err := rb.Int(mrb, mrb.GetArgsFirst())
			if err != nil {
				return rb.TypeError(mrb, err)
			}
			if r := getResult(mrb, self); r != nil {
				if n, ok := get(r, int(i)); ok {
					return mrb.Int64Value(n)
				}
			}
			return mrb.NilValue()
		}
	}
	cls.DefineMethod("type_oid", typeFn(func(r *Result, i int) (int64, bool) {
		if i < 0 || i >= len(r.TypeOIDs) {
			return 0, false
		}
		return int64(r.TypeOIDs[i]), true
	}), mrb.ArgsReq(1))
	cls.DefineMethod("type_mod", typeFn(func(r *Result, i int) (int64, bool) {
		if i < 0 || i >= len(r.TypeMods) {
			return 0, false
		}
		return int64(r.TypeMods[i]), true
	}), mrb.ArgsReq(1))

	rowsFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		if r == nil {
			return mrb.AryNew()
		}
		return resultRowsValue(mrb, r)
	}
	cls.DefineMethod("rows", rowsFn, mrb.ArgsNone())
	cls.DefineMethod("to_a", rowsFn, mrb.ArgsNone())

	lenFn := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		if r == nil {
			return oruby.Int(0)
		}
		return oruby.Int(len(r.Rows))
	}
	cls.DefineMethod("length", lenFn, mrb.ArgsNone())
	cls.DefineMethod("size", lenFn, mrb.ArgsNone())

	cls.DefineMethod("empty?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		return mrb.BoolValue(r == nil || len(r.Rows) == 0)
	}, mrb.ArgsNone())

	cls.DefineMethod("affected_rows", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		if r == nil {
			return mrb.Int64Value(0)
		}
		return mrb.Int64Value(r.AffectedRows)
	}, mrb.ArgsNone())

	cls.DefineMethod("last_insert_id", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		if r == nil {
			return mrb.Int64Value(0)
		}
		return mrb.Int64Value(r.LastInsertID)
	}, mrb.ArgsNone())

	cls.DefineMethod("each", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		r := getResult(mrb, self)
		blk := mrb.GetArgsBlock()
		if r == nil {
			return mrb.NilValue()
		}
		if blk.IsNil() {
			return resultRowsValue(mrb, r)
		}
		for _, row := range r.Rows {
			ai := mrb.GCArenaSave()
			_, err := rt.YieldE(mrb, blk.Value(), rowValue(mrb, row))
			mrb.GCArenaRestore(ai)
			if err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, mrb.ArgsBlock())
}

// ---------------------------------------------------------------------------
// GoSQL::Connection
// ---------------------------------------------------------------------------

// goSQLConn is one session. mu is held while it talks to the database, only
// ever with the VM released (mrb.Blocking); the atomics are for the Ruby
// methods that must not wait for that.
type goSQLConn struct {
	driver  string
	dialect Dialect

	mu   sync.Mutex
	db   *sql.DB    // its own, or
	pool *goSQLPool // the one it is from
	conn *sql.Conn

	prepared     bool // under mu: it has named statements
	closed       atomic.Bool
	rawBytea     atomic.Bool
	lastInsertID atomic.Int64
	affectedRows atomic.Int64
}

// GCLeaf tells pure's collector there is no Ruby Value inside.
func (*goSQLConn) GCLeaf() {}

var errClosed = fmt.Errorf("closed database connection%w", quietConnLost{})

// quietConnLost is ErrConnLost without words of its own
type quietConnLost struct{}

func (quietConnLost) Error() string        { return "" }
func (quietConnLost) Is(target error) bool { return target == ErrConnLost }

func getConn(mrb *oruby.MrbState, self oruby.Value) (*goSQLConn, error) {
	c, ok := rb.Get[*goSQLConn](mrb, self)
	if !ok || c == nil {
		return nil, errors.New("GoSQL::Connection is not initialized")
	}
	return c, nil
}

// use calls fn with the session, one caller at a time.
func (c *goSQLConn) use(fn func(conn *sql.Conn) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return errClosed
	}
	return fn(c.conn)
}

// StateClosed closes a connection Ruby left open when its interpreter ends.
func (c *goSQLConn) StateClosed() { c.close() }

func (c *goSQLConn) close() {
	c.closed.Store(true)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return
	}
	if c.pool != nil {
		giveBack(c.dialect, c.conn, c.prepared)
	} else {
		_ = c.conn.Close()
		_ = c.db.Close()
	}
	c.conn, c.db, c.pool = nil, nil, nil
	runtime.SetFinalizer(c, nil)
}

func (c *goSQLConn) options() RunOptions { return RunOptions{RawBytea: c.rawBytea.Load()} }

// connectArgs reads a driver name and its config: a DSN String or a Hash.
func connectArgs(mrb *oruby.MrbState, name, cfg oruby.Value) (driverName string, dialect Dialect, dsn string, cfgMap map[string]any, raised oruby.MrbValue) {
	driverName = mrb.String(name)
	dialect = resolveDialect(driverName)
	cfgMap = map[string]any{}
	var err error
	switch {
	case cfg.IsString():
		dsn = cfg.String()
	case cfg.IsHash() || cfg.IsNil():
		if cfgMap, err = rubyHashToGoMap(mrb, cfg); err != nil {
			return "", nil, "", nil, mrb.RaiseError(err)
		}
		dsn, err = dialect.BuildDSN(cfgMap)
	default:
		err = fmt.Errorf("gosql: expected DSN String or config Hash, got %s", mrb.ClassName(mrb.ClassOf(cfg)))
	}
	if err != nil {
		return "", nil, "", nil, raiseGoSQLError(mrb, dialect, err, true)
	}
	return driverName, dialect, dsn, cfgMap, nil
}

func defineConnection(mrb *oruby.MrbState, mod oruby.RClass) {
	cls := mrb.DefineClassUnder(mod, "Connection", mrb.ObjectClass())
	rb.DataClass(cls)

	cls.DefineMethod("initialize", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		args := mrb.GetArgs()
		cfg := mrb.NilValue()
		if args.Len() >= 2 {
			cfg = args.Item(1)
		}
		driverName, dialect, dsn, cfgMap, raised := connectArgs(mrb, args.Item(0), cfg)
		if raised != nil {
			return raised
		}

		ctx := mrb.GoContext()
		c := &goSQLConn{driver: driverName, dialect: dialect}
		var err error
		mrb.Blocking(func() {
			if c.db, err = openDB(dialect, dsn, cfgMap); err != nil {
				return
			}
			c.db.SetMaxOpenConns(1)
			if c.conn, err = c.db.Conn(ctx); err != nil {
				_ = c.db.Close()
			}
		})
		if err != nil {
			return raiseRunError(mrb, ctx, dialect, err, true)
		}
		// a connection Ruby drops without close must not stay open
		runtime.SetFinalizer(c, func(c *goSQLConn) { go c.close() })
		rb.Set(mrb, self, c)
		return self
	}, mrb.ArgsArg(1, 1))

	// statement defines a method that runs run with the connection and gives
	// its Result; bindsAt is the index of the binds argument
	statement := func(name string, bindsAt int, run func(ctx context.Context, c *goSQLConn, conn *sql.Conn, text []string, binds []any) (*Result, error), aspec oruby.MrbAspec) {
		cls.DefineMethod(name, func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			c, err := getConn(mrb, self)
			if err != nil {
				return raiseGoSQLError(mrb, nil, err, true)
			}
			args := mrb.GetArgs()
			text := make([]string, bindsAt)
			for i := range text {
				if text[i], err = rubyToS(mrb, args.Item(i), "to_s"); err != nil {
					return mrb.RaiseError(err)
				}
			}
			var binds []any
			if args.Len() > bindsAt {
				if binds, err = rubyBindsToGo(mrb, args.Item(bindsAt)); err != nil {
					return mrb.RaiseError(err)
				}
			}
			ctx := mrb.GoContext()
			var res *Result
			mrb.Blocking(func() {
				err = c.use(func(conn *sql.Conn) (err error) {
					res, err = run(ctx, c, conn, text, binds)
					return err
				})
			})
			if err != nil {
				return raiseRunError(mrb, ctx, c.dialect, err, false)
			}
			c.affectedRows.Store(res.AffectedRows)
			if res.LastInsertID != 0 {
				c.lastInsertID.Store(res.LastInsertID)
			}
			return mrb.DataWrapInterface(rb.ClassPath(mrb, "GoSQL::Result"), res).Value()
		}, aspec)
	}

	run := func(ctx context.Context, c *goSQLConn, conn *sql.Conn, text []string, binds []any) (*Result, error) {
		return runStatement(ctx, c.dialect, conn, text[0], binds, c.options())
	}
	statement("query", 1, run, mrb.ArgsArg(1, 1))
	statement("execute", 1, run, mrb.ArgsArg(1, 1))
	statement("exec", 1, func(ctx context.Context, c *goSQLConn, conn *sql.Conn, text []string, binds []any) (*Result, error) {
		opts := c.options()
		opts.NoRows = true
		return runStatement(ctx, c.dialect, conn, text[0], binds, opts)
	}, mrb.ArgsArg(1, 1))
	statement("prepare", 2, func(ctx context.Context, c *goSQLConn, conn *sql.Conn, text []string, _ []any) (*Result, error) {
		p, ok := c.dialect.(Preparer)
		if !ok {
			return nil, fmt.Errorf("gosql: %s has no named prepared statements", c.driver)
		}
		c.prepared = true
		return &Result{}, p.Prepare(ctx, conn, text[0], text[1])
	}, mrb.ArgsReq(2))
	statement("exec_prepared", 1, func(ctx context.Context, c *goSQLConn, conn *sql.Conn, text []string, binds []any) (*Result, error) {
		p, ok := c.dialect.(Preparer)
		if !ok {
			return nil, fmt.Errorf("gosql: %s has no named prepared statements", c.driver)
		}
		return p.RunPrepared(ctx, conn, text[0], binds, c.options())
	}, mrb.ArgsArg(1, 1))

	// session defines a method that needs the session but gives no Result
	session := func(name string, connErr bool, fn func(ctx context.Context, c *goSQLConn, conn *sql.Conn) error) {
		cls.DefineMethod(name, func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			c, err := getConn(mrb, self)
			if err != nil {
				return raiseGoSQLError(mrb, nil, err, true)
			}
			ctx := mrb.GoContext()
			mrb.Blocking(func() { err = c.use(func(conn *sql.Conn) error { return fn(ctx, c, conn) }) })
			if err != nil {
				return raiseRunError(mrb, ctx, c.dialect, err, connErr)
			}
			return mrb.TrueValue()
		}, mrb.ArgsNone())
	}
	for name, text := range map[string]string{"begin_transaction": "BEGIN", "commit": "COMMIT", "rollback": "ROLLBACK"} {
		session(name, false, func(ctx context.Context, c *goSQLConn, conn *sql.Conn) error {
			_, err := conn.ExecContext(ctx, text)
			return err
		})
	}
	session("ping", true, func(ctx context.Context, c *goSQLConn, conn *sql.Conn) error { return conn.PingContext(ctx) })

	cls.DefineMethod("active?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return mrb.FalseValue()
		}
		ctx := mrb.GoContext()
		mrb.Blocking(func() { err = c.use(func(conn *sql.Conn) error { return conn.PingContext(ctx) }) })
		return mrb.BoolValue(err == nil)
	}, mrb.ArgsNone())

	// transaction_status is :idle, :active, :failed, or nil if unknown
	cls.DefineMethod("transaction_status", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return mrb.NilValue()
		}
		var status byte
		if d, ok := c.dialect.(TxStater); ok {
			mrb.Blocking(func() {
				_ = c.use(func(conn *sql.Conn) error { status = d.TxStatus(conn); return nil })
			})
		}
		switch status {
		case 'I':
			return mrb.SymbolValue(mrb.Intern("idle"))
		case 'T':
			return mrb.SymbolValue(mrb.Intern("active"))
		case 'E':
			return mrb.SymbolValue(mrb.Intern("failed"))
		}
		return mrb.NilValue()
	}, mrb.ArgsNone())

	cls.DefineMethod("raw_bytea=", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		v := mrb.GetArgsFirst()
		if c, err := getConn(mrb, self); err == nil {
			c.rawBytea.Store(v.Type() != oruby.MrbTTFalse)
		}
		return v
	}, mrb.ArgsReq(1))

	cls.DefineMethod("close", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		if c, err := getConn(mrb, self); err == nil {
			mrb.Blocking(c.close)
		}
		return mrb.NilValue()
	}, mrb.ArgsNone())

	cls.DefineMethod("closed?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		return mrb.BoolValue(err != nil || c.closed.Load())
	}, mrb.ArgsNone())

	cls.DefineMethod("driver", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return mrb.NilValue()
		}
		return mrb.StrNew(c.driver)
	}, mrb.ArgsNone())

	cls.DefineMethod("escape", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return raiseGoSQLError(mrb, nil, err, true)
		}
		return mrb.StrNew(c.dialect.EscapeString(mrb.String(mrb.GetArgsFirst())))
	}, mrb.ArgsReq(1))

	cls.DefineMethod("quote_column_name", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return raiseGoSQLError(mrb, nil, err, true)
		}
		return mrb.StrNew(c.dialect.QuoteColumnName(mrb.String(mrb.GetArgsFirst())))
	}, mrb.ArgsReq(1))

	cls.DefineMethod("last_insert_id", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return mrb.Int64Value(0)
		}
		return mrb.Int64Value(c.lastInsertID.Load())
	}, mrb.ArgsNone())

	cls.DefineMethod("affected_rows", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		c, err := getConn(mrb, self)
		if err != nil {
			return mrb.Int64Value(0)
		}
		return mrb.Int64Value(c.affectedRows.Load())
	}, mrb.ArgsNone())
}
