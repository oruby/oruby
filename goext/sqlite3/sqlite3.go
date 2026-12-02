// Package sqlite3 implements Ruby's standard sqlite3 gem API backed by
// github.com/mattn/go-sqlite3.
package sqlite3

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	gosqlite3 "github.com/mattn/go-sqlite3"
	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

func init() {
	rt.LazyGem("sqlite3", initSQLite3)
	rt.GemAlias("sqlite3/sqlite3_native", "sqlite3")
}

type sqliteDB struct {
	sqlDB         *sql.DB
	projections   map[string]*sql.Stmt
	conn          *sql.Conn
	rawConn       *gosqlite3.SQLiteConn
	filename      string
	poolKey       string
	readonly      bool
	resultsAsHash bool
	busyTimeout   int
	closed        bool
	lastErrCode   int
	lastErrMsg    string
	// writer is the shared database's write-transaction semaphore (nil
	// for a private one); writerHeld while this connection holds it
	// (writer.go)
	writer     chan struct{}
	writerHeld bool
}

type sqliteStmt struct {
	db         *sqliteDB
	query      string
	stmt       *sql.Stmt
	closed     bool
	boundPos   map[int]any    // 1-based positional binds
	boundNamed map[string]any // named binds (without prefix)
	activeRows *sql.Rows
	// colsKey/typesKey: the names of the Arrays Statement#columns and
	// #types last returned (kept in @__columns/@__types)
	colsKey, typesKey []string
	activeCols        []string
	activeTypes       []string
	done              bool
}

type sqliteResultSet struct {
	db     *sqliteDB
	stmt   *sqliteStmt
	rows   *sql.Rows
	cols   []string
	types  []string
	closed bool
	eof    bool
	ownRS  bool
	nexted bool
	curRow []any
}

var errCodeToClass = map[gosqlite3.ErrNo]string{
	gosqlite3.ErrError:      "SQLException",
	gosqlite3.ErrInternal:   "InternalException",
	gosqlite3.ErrPerm:       "PermissionException",
	gosqlite3.ErrAbort:      "AbortException",
	gosqlite3.ErrBusy:       "BusyException",
	gosqlite3.ErrLocked:     "LockedException",
	gosqlite3.ErrNomem:      "MemoryException",
	gosqlite3.ErrReadonly:   "ReadOnlyException",
	gosqlite3.ErrInterrupt:  "InterruptException",
	gosqlite3.ErrIoErr:      "IOException",
	gosqlite3.ErrCorrupt:    "CorruptException",
	gosqlite3.ErrNotFound:   "NotFoundException",
	gosqlite3.ErrFull:       "FullException",
	gosqlite3.ErrCantOpen:   "CantOpenException",
	gosqlite3.ErrProtocol:   "ProtocolException",
	gosqlite3.ErrEmpty:      "EmptyException",
	gosqlite3.ErrSchema:     "SchemaChangedException",
	gosqlite3.ErrTooBig:     "TooBigException",
	gosqlite3.ErrConstraint: "ConstraintException",
	gosqlite3.ErrMismatch:   "MismatchException",
	gosqlite3.ErrMisuse:     "MisuseException",
	gosqlite3.ErrNoLFS:      "UnsupportedException",
	gosqlite3.ErrAuth:       "AuthorizationException",
	gosqlite3.ErrFormat:     "FormatException",
	gosqlite3.ErrRange:      "RangeException",
	gosqlite3.ErrNotADB:     "NotADatabaseException",
}

func initSQLite3(mrb *rt.MrbState) any {
	mod := mrb.DefineModule("SQLite3")
	libVer, libVerNum, _ := gosqlite3.Version()
	mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew("2.6.0"))
	mrb.ConstSet(mod, mrb.Intern("SQLITE_VERSION"), mrb.StrNew(libVer))
	mrb.ConstSet(mod, mrb.Intern("SQLITE_VERSION_NUMBER"), rt.Int(int(libVerNum)))
	mrb.ConstSet(mod, mrb.Intern("SQLITE_LOADED_VERSION"), mrb.StrNew(libVer))

	mod.DefineClassMethod("libversion", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return rt.Int(int(libVerNum))
	}, mrb.ArgsNone())
	mod.DefineClassMethod("sqlcipher?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.FalseValue()
	}, mrb.ArgsNone())
	mod.DefineClassMethod("threadsafe?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.TrueValue()
	}, mrb.ArgsNone())
	mod.DefineClassMethod("threadsafe", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return rt.Int(int(1))
	}, mrb.ArgsNone())

	// Exception hierarchy
	excBase := mrb.DefineClassUnder(mod, "Exception", mrb.ExcGet("StandardError"))
	excBase.DefineMethod("code", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		v := mrb.IVGet(self, mrb.Intern("@code"))
		if v.IsNil() {
			return rt.Int(int(0))
		}
		return v
	}, mrb.ArgsNone())

	for _, name := range []string{
		"SQLException", "InternalException", "PermissionException", "AbortException",
		"BusyException", "LockedException", "MemoryException", "ReadOnlyException",
		"InterruptException", "IOException", "CorruptException", "NotFoundException",
		"FullException", "CantOpenException", "ProtocolException", "EmptyException",
		"SchemaChangedException", "TooBigException", "ConstraintException",
		"MismatchException", "MisuseException", "UnsupportedException",
		"AuthorizationException", "FormatException", "RangeException",
		"NotADatabaseException", "BusyTimeoutException",
	} {
		mrb.DefineClassUnder(mod, name, excBase)
	}

	// SQLite3::Blob < String
	mrb.DefineClassUnder(mod, "Blob", mrb.StringClass())

	// SQLite3::Database
	dbCls := rb.DataClass(mrb.DefineClassUnder(mod, "Database", mrb.ObjectClass()))
	dbCls.DefineClassMethod("open", dbOpen, mrb.ArgsArg(1, 1)|mrb.ArgsBlock())
	dbCls.DefineClassMethod("quote", dbQuote, mrb.ArgsReq(1))
	dbCls.DefineMethod("initialize", dbInitialize, mrb.ArgsArg(1, 1)|mrb.ArgsBlock())
	dbCls.DefineMethod("close", dbClose, mrb.ArgsNone())
	dbCls.DefineMethod("closed?", dbClosedP, mrb.ArgsNone())
	dbCls.DefineMethod("readonly?", dbReadonlyP, mrb.ArgsNone())
	dbCls.DefineMethod("filename", dbFilename, mrb.ArgsOpt(1))
	dbCls.DefineMethod("encoding", dbEncoding, mrb.ArgsNone())
	dbCls.DefineMethod("results_as_hash", dbResultsAsHash, mrb.ArgsNone())
	dbCls.DefineMethod("results_as_hash=", dbSetResultsAsHash, mrb.ArgsReq(1))
	dbCls.DefineMethod("busy_timeout", dbBusyTimeout, mrb.ArgsNone())
	dbCls.DefineMethod("busy_timeout=", dbSetBusyTimeout, mrb.ArgsReq(1))
	dbCls.DefineMethod("busy_handler_timeout=", dbSetBusyTimeout, mrb.ArgsReq(1))
	dbCls.DefineMethod("execute", dbExecute, mrb.ArgsReq(1)|mrb.ArgsRest()|mrb.ArgsBlock())
	dbCls.DefineMethod("execute2", dbExecute2, mrb.ArgsReq(1)|mrb.ArgsRest()|mrb.ArgsBlock())
	dbCls.DefineMethod("execute_batch", dbExecuteBatch, mrb.ArgsReq(1)|mrb.ArgsRest())
	dbCls.DefineMethod("execute_batch2", dbExecuteBatch2, mrb.ArgsReq(1)|mrb.ArgsRest()|mrb.ArgsBlock())
	dbCls.DefineMethod("query", dbQuery, mrb.ArgsReq(1)|mrb.ArgsRest()|mrb.ArgsBlock())
	dbCls.DefineMethod("get_first_row", dbGetFirstRow, mrb.ArgsReq(1)|mrb.ArgsRest())
	dbCls.DefineMethod("get_first_value", dbGetFirstValue, mrb.ArgsReq(1)|mrb.ArgsRest())
	dbCls.DefineMethod("prepare", dbPrepare, mrb.ArgsReq(1)|mrb.ArgsBlock())
	dbCls.DefineMethod("oruby_query_json", dbQueryJSON, mrb.ArgsReq(1)|mrb.ArgsRest())
	dbCls.DefineMethod("oruby_query_first_json", dbQueryFirstJSON, mrb.ArgsReq(1)|mrb.ArgsRest())
	dbCls.DefineMethod("transaction", dbTransaction, mrb.ArgsOpt(1)|mrb.ArgsBlock())
	dbCls.DefineMethod("transaction_active?", dbTransactionActiveP, mrb.ArgsNone())
	dbCls.DefineMethod("last_insert_row_id", dbLastInsertRowID, mrb.ArgsNone())
	dbCls.DefineMethod("changes", dbChanges, mrb.ArgsNone())
	dbCls.DefineMethod("total_changes", dbTotalChanges, mrb.ArgsNone())
	dbCls.DefineMethod("errcode", dbErrcode, mrb.ArgsNone())
	dbCls.DefineMethod("errmsg", dbErrmsg, mrb.ArgsNone())
	dbCls.DefineMethod("create_function", dbCreateFunction, mrb.ArgsArg(2, 1)|mrb.ArgsBlock())

	// SQLite3::ForkSafety (Rails 8.1 ActiveRecord SQLite3 adapter calls suppress_warnings!)
	fsMod := mrb.DefineModuleUnder(mod, "ForkSafety")
	noop := func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue { return mrb.NilValue() }
	fsMod.DefineClassMethod("suppress_warnings!", noop, mrb.ArgsNone())
	fsMod.DefineClassMethod("hook!", noop, mrb.ArgsNone())
	fsMod.DefineClassMethod("discard", noop, mrb.ArgsNone())

	// SQLite3::Constants::Open and SQLite3::Pragmas
	loadSQLite3Ruby(mrb, `
module SQLite3
  module Constants
    module Open
      READONLY      = 0x00000001
      READWRITE     = 0x00000002
      CREATE        = 0x00000004
      URI           = 0x00000040
      MEMORY        = 0x00000080
      NOMUTEX       = 0x00008000
      FULLMUTEX     = 0x00010000
      SHAREDCACHE   = 0x00020000
      PRIVATECACHE  = 0x00040000
      NOFOLLOW      = 0x01000000
    end
  end

  module Pragmas
    def get_boolean_pragma(name)
      val = get_first_value("PRAGMA #{name}")
      val == 1 || val == true || val.to_s.downcase == "on"
    end

    def set_boolean_pragma(name, mode)
      case mode
      when true, 1, "1", "on", "ON", "yes", "YES", "true", "TRUE", :on
        execute("PRAGMA #{name} = ON")
      when false, 0, "0", "off", "OFF", "no", "NO", "false", "FALSE", :off
        execute("PRAGMA #{name} = OFF")
      else
        raise SQLite3::Exception, "unrecognized #{name} #{mode.inspect}"
      end
    end

    def get_int_pragma(name)
      get_first_value("PRAGMA #{name}").to_i
    end

    def set_int_pragma(name, value)
      execute("PRAGMA #{name} = #{value.to_i}")
    end

    def get_enum_pragma(name)
      get_first_value("PRAGMA #{name}")
    end

    def set_enum_pragma(name, value)
      execute("PRAGMA #{name} = #{value}")
    end

    %w[
      automatic_index case_sensitive_like cell_size_check checkpoint_fullfsync
      defer_foreign_keys foreign_keys fullfsync ignore_check_constraints
      legacy_alter_table legacy_file_format query_only read_uncommitted
      recursive_triggers reverse_unordered_selects trusted_schema
    ].each do |p|
      define_method(p) { get_boolean_pragma(p) }
      define_method("#{p}=") { |v| set_boolean_pragma(p, v) }
    end

    %w[
      analysis_limit application_id busy_timeout cache_size cache_spill
      hard_heap_limit incremental_vacuum journal_size_limit max_page_count
      mmap_size page_size schema_version soft_heap_limit threads user_version
      wal_autocheckpoint
    ].each do |p|
      define_method(p) { get_int_pragma(p) }
      define_method("#{p}=") { |v| set_int_pragma(p, v) }
    end

    %w[
      auto_vacuum encoding journal_mode locking_mode secure_delete
      synchronous temp_store
    ].each do |p|
      define_method(p) { get_enum_pragma(p) }
      define_method("#{p}=") { |v| set_enum_pragma(p, v) }
    end
  end

  class Database
    include Pragmas
  end
end
`)

	// SQLite3::Statement
	stmtCls := rb.DataClass(mrb.DefineClassUnder(mod, "Statement", mrb.ObjectClass()))
	mrb.IncludeModule(stmtCls, mrb.ModuleGet("Enumerable"))
	stmtCls.DefineMethod("bind_params", stmtBindParams, mrb.ArgsAny())
	stmtCls.DefineMethod("bind_param", stmtBindParam, mrb.ArgsReq(2))
	stmtCls.DefineMethod("clear_bindings!", stmtClearBindings, mrb.ArgsNone())
	stmtCls.DefineMethod("execute", stmtExecute, mrb.ArgsAny()|mrb.ArgsBlock())
	stmtCls.DefineMethod("execute!", stmtExecuteBang, mrb.ArgsAny()|mrb.ArgsBlock())
	stmtCls.DefineMethod("step", stmtStep, mrb.ArgsNone())
	stmtCls.DefineMethod("each", stmtEach, mrb.ArgsBlock())
	stmtCls.DefineMethod("reset!", stmtReset, mrb.ArgsNone())
	stmtCls.DefineMethod("close", stmtClose, mrb.ArgsNone())
	stmtCls.DefineMethod("closed?", stmtClosedP, mrb.ArgsNone())
	stmtCls.DefineMethod("active?", stmtActiveP, mrb.ArgsNone())
	stmtCls.DefineMethod("done?", stmtDoneP, mrb.ArgsNone())
	stmtCls.DefineMethod("columns", stmtColumns, mrb.ArgsNone())
	stmtCls.DefineMethod("column_count", stmtColumnCount, mrb.ArgsNone())
	stmtCls.DefineMethod("types", stmtTypes, mrb.ArgsNone())

	// SQLite3::ResultSet
	rsCls := rb.DataClass(mrb.DefineClassUnder(mod, "ResultSet", mrb.ObjectClass()))
	mrb.IncludeModule(rsCls, mrb.ModuleGet("Enumerable"))
	rsCls.DefineMethod("each", rsEach, mrb.ArgsBlock())
	rsCls.DefineMethod("each_hash", rsEachHash, mrb.ArgsBlock())
	rsCls.DefineMethod("next", rsNext, mrb.ArgsNone())
	rsCls.DefineMethod("next_hash", rsNextHash, mrb.ArgsNone())
	rsCls.DefineMethod("columns", rsColumns, mrb.ArgsNone())
	rsCls.DefineMethod("types", rsTypes, mrb.ArgsNone())
	rsCls.DefineMethod("eof?", rsEofP, mrb.ArgsNone())
	rsCls.DefineMethod("close", rsClose, mrb.ArgsNone())
	rsCls.DefineMethod("closed?", rsClosedP, mrb.ArgsNone())

	return nil
}

func raiseSQLiteError(mrb *rt.MrbState, db *sqliteDB, err error) rt.MrbValue {
	clsName := "Exception"
	code := 0
	var se gosqlite3.Error
	if errors.As(err, &se) {
		code = int(se.Code)
		if name, ok := errCodeToClass[se.Code]; ok {
			clsName = name
		}
	}
	if db != nil {
		db.lastErrCode = code
		db.lastErrMsg = err.Error()
	}
	cls := rb.ClassPath(mrb, "SQLite3::"+clsName)
	exc := mrb.ExcNew(cls, err.Error())
	mrb.IVSet(exc, mrb.Intern("@code"), rt.Int(int(code)))
	mrb.ExcRaise(exc)
	return mrb.NilValue()
}

func getDB(mrb *rt.MrbState, self rt.Value) *sqliteDB {
	d, ok := rb.Get[*sqliteDB](mrb, self)
	if !ok || d == nil {
		rb.Raise(mrb, "SQLite3::Exception", "uninitialized SQLite3::Database")
		return nil
	}
	return d
}

func requireOpenDB(mrb *rt.MrbState, self rt.Value) *sqliteDB {
	d := getDB(mrb, self)
	if d == nil {
		return nil
	}
	if d.closed {
		rb.Raise(mrb, "SQLite3::Exception", "cannot use a closed database")
		return nil
	}
	return d
}

func dbQuote(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := mrb.String(mrb.GetArgsFirst())
	return mrb.StrNew(strings.ReplaceAll(s, "'", "''"))
}

func dbOpen(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, blk := mrb.GetArgsWithBlock()
	argv := make([]any, 0, args.Len()+1)
	for i := 0; i < args.Len(); i++ {
		argv = append(argv, args.Item(i))
	}
	if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && kw.IsHash() && mrb.HashKeys(kw).Len() > 0 {
		argv = append(argv, kw)
	}
	dbVal := mrb.Call(self, "new", argv...)
	if mrb.HasExc() {
		return dbVal
	}
	if blk.IsNil() {
		return dbVal
	}
	res, yerr := rt.Yield1(mrb, blk, dbVal)
	if d, ok := rb.Get[*sqliteDB](mrb, dbVal); ok && !d.closed {
		_ = d.close()
	}
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return res
}

func (d *sqliteDB) close() error {
	if d.closed {
		return nil
	}
	d.closed = true
	for _, stmt := range d.projections {
		_ = stmt.Close()
	}
	d.projections = nil
	d.releaseWriter()
	var err1, err2 error
	if d.conn != nil {
		err1 = d.conn.Close()
		d.conn = nil
		d.rawConn = nil
	}
	if d.sqlDB != nil {
		if d.poolKey != "" {
			err2 = releaseSharedDB(d.poolKey)
		} else {
			err2 = d.sqlDB.Close()
		}
		d.sqlDB = nil
	}
	if err1 != nil {
		return err1
	}
	return err2
}

func dbInitialize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, blk := mrb.GetArgsWithBlock()
	if args.Len() < 1 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1..2)")
	}
	fnameVal := args.Item(0)
	if !fnameVal.IsString() {
		if mrb.RespondTo(fnameVal, mrb.Intern("to_path")) {
			fnameVal = mrb.Call(fnameVal, "to_path")
			if mrb.HasExc() {
				return mrb.NilValue()
			}
		} else if mrb.RespondTo(fnameVal, mrb.Intern("to_str")) {
			fnameVal = mrb.Call(fnameVal, "to_str")
			if mrb.HasExc() {
				return mrb.NilValue()
			}
		} else {
			return mrb.ETypeError().Raisef("no implicit conversion of %v into String", mrb.ClassOf(fnameVal).Name())
		}
	}
	filename := mrb.String(fnameVal)

	readonly := false
	resultsAsHash := false
	busyTimeout := -1 // not given: the driver's 5000 ms (0 given: no wait)

	if args.Len() >= 2 && args.Item(1).IsHash() {
		opts := args.Item(1)
		if v := hashOpt(mrb, opts, "readonly"); !v.IsNil() {
			readonly = v.Bool()
		}
		if v := hashOpt(mrb, opts, "results_as_hash"); !v.IsNil() {
			resultsAsHash = v.Bool()
		}
		if v := hashOpt(mrb, opts, "busy_timeout"); !v.IsNil() {
			busyTimeout = int(v.Int())
		}
	}
	if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && kw.IsHash() {
		if v := hashOpt(mrb, kw, "readonly"); !v.IsNil() {
			readonly = v.Bool()
		}
		if v := hashOpt(mrb, kw, "results_as_hash"); !v.IsNil() {
			resultsAsHash = v.Bool()
		}
		if v := hashOpt(mrb, kw, "busy_timeout"); !v.IsNil() {
			busyTimeout = int(v.Int())
		}
	}

	var sdb *sql.DB
	var err error
	var poolKey string
	var writer chan struct{}
	if isPooledFilename(filename) {
		var dsn string
		poolKey, dsn = pooledKeyAndDSN(filename, readonly, busyTimeout)
		sdb, writer, err = acquireSharedDB(poolKey, dsn)
		if err != nil {
			return raiseSQLiteError(mrb, nil, err)
		}
	} else {
		dsn := buildDSN(filename, readonly, busyTimeout)
		sdb, err = sql.Open("sqlite3", dsn)
		if err != nil {
			return raiseSQLiteError(mrb, nil, err)
		}
		sdb.SetMaxOpenConns(1)
		sdb.SetMaxIdleConns(1)
	}

	ctx := context.Background()
	conn, err := sdb.Conn(ctx)
	if err != nil {
		if poolKey != "" {
			_ = releaseSharedDB(poolKey)
		} else {
			_ = sdb.Close()
		}
		return raiseSQLiteError(mrb, nil, err)
	}

	var rawConn *gosqlite3.SQLiteConn
	err = conn.Raw(func(driverConn any) error {
		if sc, ok := driverConn.(*gosqlite3.SQLiteConn); ok {
			rawConn = sc
		}
		return nil
	})
	if err != nil {
		_ = conn.Close()
		if poolKey != "" {
			_ = releaseSharedDB(poolKey)
		} else {
			_ = sdb.Close()
		}
		return raiseSQLiteError(mrb, nil, err)
	}

	d := &sqliteDB{
		sqlDB:         sdb,
		conn:          conn,
		rawConn:       rawConn,
		writer:        writer,
		filename:      filename,
		poolKey:       poolKey,
		readonly:      readonly,
		resultsAsHash: resultsAsHash,
		busyTimeout:   max(busyTimeout, 0),
	}
	if busyTimeout < 0 {
		d.busyTimeout = defaultBusyTimeout // what mattn/go-sqlite3 sets
	}
	rb.Set(mrb, self, d)

	if !blk.IsNil() {
		_, yerr := rt.Yield1(mrb, blk, self)
		_ = d.close()
		if yerr != nil {
			return mrb.RaiseError(yerr)
		}
	}
	return self
}

func hashOpt(mrb *rt.MrbState, h rt.Value, name string) rt.Value {
	if v, err := rt.Funcall(mrb, h, "[]", mrb.SymbolValue(mrb.Intern(name))); err == nil && !v.IsNil() {
		return v
	}
	if v, err := rt.Funcall(mrb, h, "[]", mrb.StrNew(name)); err == nil {
		return v
	}
	return mrb.NilValue()
}

func buildDSN(filename string, readonly bool, busyTimeout int) string {
	if filename == ":memory:" || filename == "" {
		if busyTimeout >= 0 {
			return fmt.Sprintf(":memory:?_busy_timeout=%d", busyTimeout)
		}
		return ":memory:"
	}
	q := url.Values{}
	if readonly {
		q.Set("mode", "ro")
	}
	if busyTimeout >= 0 {
		q.Set("_busy_timeout", strconv.Itoa(busyTimeout))
	}
	if len(q) == 0 {
		return filename
	}
	if strings.HasPrefix(filename, "file:") {
		if strings.Contains(filename, "?") {
			return filename + "&" + q.Encode()
		}
		return filename + "?" + q.Encode()
	}
	return "file:" + filename + "?" + q.Encode()
}

func dbClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	if err := d.close(); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return mrb.NilValue()
}

func dbClosedP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return mrb.TrueValue()
	}
	return mrb.BoolValue(d.closed)
}

func dbReadonlyP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	return mrb.BoolValue(d.readonly)
}

func dbFilename(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	schema := "main"
	args := mrb.GetArgs()
	if args.Len() > 0 && !args.Item(0).IsNil() {
		schema = mrb.String(args.Item(0))
	}
	if d.rawConn != nil {
		fn := d.rawConn.GetFilename(schema)
		if fn != "" {
			return mrb.StrNew(fn)
		}
	}
	if d.filename == ":memory:" {
		return mrb.StrNew("")
	}
	return mrb.StrNew(d.filename)
}

func dbEncoding(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if encCls := mrb.ClassGet("Encoding"); !encCls.IsNil() {
		return rt.ConstGet(mrb, encCls, mrb.Intern("UTF_8"))
	}
	return mrb.StrNew("UTF-8")
}

func dbResultsAsHash(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	return mrb.BoolValue(d.resultsAsHash)
}

func dbSetResultsAsHash(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	v := mrb.GetArgsFirst()
	d.resultsAsHash = v.Bool()
	return v
}

func dbBusyTimeout(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	return rt.Int(int(d.busyTimeout))
}

func dbSetBusyTimeout(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	ms := int(mrb.GetArgsFirst().Int())
	if _, err := d.conn.ExecContext(context.Background(), fmt.Sprintf("PRAGMA busy_timeout = %d", ms)); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	d.busyTimeout = ms
	return rt.Int(int(ms))
}

func dbTransactionActiveP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	if d.rawConn != nil {
		return mrb.BoolValue(!d.rawConn.AutoCommit())
	}
	return mrb.FalseValue()
}

func dbLastInsertRowID(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	var id int64
	if err := d.conn.QueryRowContext(context.Background(), "SELECT last_insert_rowid()").Scan(&id); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return mrb.Int64Value(id)
}

func dbChanges(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	var n int64
	if err := d.conn.QueryRowContext(context.Background(), "SELECT changes()").Scan(&n); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return mrb.Int64Value(n)
}

func dbTotalChanges(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	var n int64
	if err := d.conn.QueryRowContext(context.Background(), "SELECT total_changes()").Scan(&n); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return mrb.Int64Value(n)
}

func dbErrcode(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return rt.Int(int(0))
	}
	return rt.Int(int(d.lastErrCode))
}

func dbErrmsg(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := getDB(mrb, self)
	if d == nil {
		return mrb.StrNew("")
	}
	return mrb.StrNew(d.lastErrMsg)
}

func rubyToSQL(mrb *rt.MrbState, v rt.Value) (any, error) {
	if v.IsNil() {
		return nil, nil
	}
	switch v.Type() {
	case rt.MrbTTInteger:
		return v.Int64(), nil
	case rt.MrbTTBigInt:
		bi, err := mrb.BigInt(v)
		if err != nil {
			return nil, err
		}
		if bi.IsInt64() {
			return bi.Int64(), nil
		}
		return bi.String(), nil
	case rt.MrbTTFloat:
		return v.Float64(), nil
	case rt.MrbTTTrue:
		return int64(1), nil
	case rt.MrbTTFalse:
		return int64(0), nil
	case rt.MrbTTString:
		blobCls := rb.ClassPath(mrb, "SQLite3::Blob")
		if !blobCls.IsNil() && mrb.ObjIsKindOf(v, blobCls) {
			return append([]byte(nil), v.Bytes()...), nil
		}
		enc := mrb.Call(v, "encoding")
		if !mrb.HasExc() && !enc.IsNil() {
			name := mrb.String(mrb.Call(enc, "name"))
			if name == "ASCII-8BIT" {
				return append([]byte(nil), v.Bytes()...), nil
			}
		}
		return mrb.String(v), nil
	case rt.MrbTTSymbol:
		return mrb.SymString(v.Symbol()), nil
	default:
		return nil, fmt.Errorf("can't prepare %s", mrb.ClassOf(v).Name())
	}
}

func sqlToRuby(mrb *rt.MrbState, v any) rt.Value {
	if v == nil {
		return mrb.NilValue()
	}
	switch x := v.(type) {
	case int64:
		return mrb.Int64Value(x)
	case float64:
		return mrb.FloatValue(x)
	case bool:
		if x {
			return rt.Int(int(1))
		}
		return rt.Int(int(0))
	case string:
		return mrb.StrNew(x)
	case []byte:
		s := mrb.BytesValue(x)
		return mrb.Call(s, "b")
	default:
		return mrb.StrNew(fmt.Sprint(x))
	}
}

func extractBindArgs(mrb *rt.MrbState, args rt.RArgs, startIdx int) ([]any, error) {
	n := args.Len() - startIdx
	kw := mrb.KeywordArgs().Value()
	hasKw := !kw.IsNil() && kw.IsHash() && mrb.HashKeys(kw).Len() > 0
	if n <= 0 && !hasKw {
		return nil, nil
	}
	var out []any
	if n == 1 {
		v := args.Item(startIdx)
		if v.IsArray() {
			alen := rt.RArrayLen(v)
			out = make([]any, alen)
			for i := 0; i < alen; i++ {
				sv, err := rubyToSQL(mrb, mrb.AryRef(v, i))
				if err != nil {
					return nil, err
				}
				out[i] = sv
			}
		} else if v.IsHash() {
			named, err := extractNamedHash(mrb, v)
			if err != nil {
				return nil, err
			}
			out = append(out, named...)
		} else {
			sv, err := rubyToSQL(mrb, v)
			if err != nil {
				return nil, err
			}
			out = append(out, sv)
		}
	} else if n > 1 {
		out = make([]any, 0, n)
		for i := startIdx; i < args.Len(); i++ {
			v := args.Item(i)
			if i == args.Len()-1 && v.IsHash() {
				named, err := extractNamedHash(mrb, v)
				if err != nil {
					return nil, err
				}
				out = append(out, named...)
				continue
			}
			sv, err := rubyToSQL(mrb, v)
			if err != nil {
				return nil, err
			}
			out = append(out, sv)
		}
	}
	if hasKw {
		named, err := extractNamedHash(mrb, kw)
		if err != nil {
			return nil, err
		}
		out = append(out, named...)
	}
	return out, nil
}

func extractNamedHash(mrb *rt.MrbState, h rt.Value) ([]any, error) {
	keys := mrb.HashKeys(h)
	out := make([]any, 0, keys.Len())
	for i := 0; i < keys.Len(); i++ {
		k := rt.RArraySlice(keys.Value())[i]
		var name string
		if k.IsSymbol() {
			name = mrb.SymString(k.Symbol())
		} else {
			name = mrb.String(k)
		}
		name = strings.TrimLeft(name, ":@$")
		sv, err := rubyToSQL(mrb, mrb.HashGet(h, k))
		if err != nil {
			return nil, err
		}
		out = append(out, sql.Named(name, sv))
	}
	return out, nil
}

func rowToRuby(mrb *rt.MrbState, cols []string, vals []any, asHash bool) rt.Value {
	if asHash {
		h := mrb.HashNewCapa(len(cols))
		for i, c := range cols {
			mrb.HashSet(h, mrb.StrNew(c), sqlToRuby(mrb, vals[i]))
		}
		return h.Value()
	}
	ary := mrb.AryNewCapa(len(cols))
	for _, v := range vals {
		rt.AryPush(mrb, ary.Value(), sqlToRuby(mrb, v))
	}
	return ary.Value()
}

func scanRowValues(rows *sql.Rows, n int) ([]any, error) {
	vals := make([]any, n)
	ptrs := make([]any, n)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	return vals, nil
}

func dbExecute(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return dbExecuteCommon(mrb, self, false)
}

func dbExecute2(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return dbExecuteCommon(mrb, self, true)
}

func dbExecuteCommon(mrb *rt.MrbState, self rt.Value, includeHeader bool) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	query := mrb.String(args.Item(0))
	bindArgs, err := extractBindArgs(mrb, args, 1)
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}

	if err := d.beforeSQL(mrb, query); err != nil {
		return raiseBefore(mrb, d, err)
	}
	defer d.afterSQL()
	rows, err := d.conn.QueryContext(context.Background(), query, bindArgs...)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}

	var result rt.Value
	if blk.IsNil() {
		result = mrb.AryNew().Value()
	}

	if includeHeader && len(cols) > 0 {
		hdr := mrb.AryNewCapa(len(cols))
		for _, c := range cols {
			rt.AryPush(mrb, hdr.Value(), mrb.StrNew(c))
		}
		if blk.IsNil() {
			rt.AryPush(mrb, result.Value(), hdr.Value())
		} else {
			mrb.Yield(blk, hdr)
			if mrb.HasExc() {
				return mrb.NilValue()
			}
		}
	}

	for rows.Next() {
		ai := mrb.GCArenaSave()
		vals, err := scanRowValues(rows, len(cols))
		if err != nil {
			mrb.GCArenaRestore(ai)
			return raiseSQLiteError(mrb, d, err)
		}
		row := rowToRuby(mrb, cols, vals, d.resultsAsHash)
		if blk.IsNil() {
			rt.AryPush(mrb, result.Value(), row)
		} else {
			_, _ = rt.Yield1(mrb, blk, row.Value())
			if mrb.HasExc() {
				mrb.GCArenaRestore(ai)
				return mrb.NilValue()
			}
		}
		mrb.GCArenaRestore(ai)
	}
	if err := rows.Err(); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	if blk.IsNil() {
		return result
	}
	return mrb.NilValue()
}

func dbExecuteBatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args := mrb.GetArgs()
	query := mrb.String(args.Item(0))
	bindArgs, err := extractBindArgs(mrb, args, 1)
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}
	if err := d.beforeSQL(mrb, query); err != nil {
		return raiseBefore(mrb, d, err)
	}
	_, err = d.conn.ExecContext(context.Background(), query, bindArgs...)
	d.afterSQL()
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return mrb.NilValue()
}

func dbExecuteBatch2(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	query := mrb.String(args.Item(0))
	if err := d.beforeSQL(mrb, query); err != nil {
		return raiseBefore(mrb, d, err)
	}
	_, err := d.conn.ExecContext(context.Background(), query)
	d.afterSQL()
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	if blk.IsNil() {
		return mrb.AryNew()
	}
	return mrb.NilValue()
}

func dbQuery(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	query := mrb.String(args.Item(0))
	bindArgs, err := extractBindArgs(mrb, args, 1)
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}
	if err := d.beforeSQL(mrb, query); err != nil {
		return raiseBefore(mrb, d, err)
	}
	defer d.afterSQL()
	rows, err := d.conn.QueryContext(context.Background(), query, bindArgs...)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	rsVal, err := newResultSetValue(mrb, d, nil, rows, false)
	if err != nil {
		_ = rows.Close()
		return raiseSQLiteError(mrb, d, err)
	}
	if blk.IsNil() {
		return rsVal
	}
	res, yerr := rt.Yield1(mrb, blk, rsVal)
	if rs, ok := rb.Get[*sqliteResultSet](mrb, rsVal); ok && !rs.closed {
		rs.close()
	}
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return res
}

func dbGetFirstRow(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args := mrb.GetArgs()
	query := mrb.String(args.Item(0))
	bindArgs, err := extractBindArgs(mrb, args, 1)
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}
	if err := d.beforeSQL(mrb, query); err != nil {
		return raiseBefore(mrb, d, err)
	}
	defer d.afterSQL()
	rows, err := d.conn.QueryContext(context.Background(), query, bindArgs...)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return raiseSQLiteError(mrb, d, err)
		}
		return mrb.NilValue()
	}
	vals, err := scanRowValues(rows, len(cols))
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return rowToRuby(mrb, cols, vals, d.resultsAsHash)
}

func dbGetFirstValue(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args := mrb.GetArgs()
	query := mrb.String(args.Item(0))
	bindArgs, err := extractBindArgs(mrb, args, 1)
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}
	if err := d.beforeSQL(mrb, query); err != nil {
		return raiseBefore(mrb, d, err)
	}
	defer d.afterSQL()
	rows, err := d.conn.QueryContext(context.Background(), query, bindArgs...)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	if !rows.Next() || len(cols) == 0 {
		if err := rows.Err(); err != nil {
			return raiseSQLiteError(mrb, d, err)
		}
		return mrb.NilValue()
	}
	vals, err := scanRowValues(rows, len(cols))
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return sqlToRuby(mrb, vals[0])
}

func dbPrepare(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	query := mrb.String(args.Item(0))
	st, err := d.conn.PrepareContext(context.Background(), query)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	s := &sqliteStmt{
		db:         d,
		query:      query,
		stmt:       st,
		boundPos:   make(map[int]any),
		boundNamed: make(map[string]any),
	}
	stmtCls := rb.ClassPath(mrb, "SQLite3::Statement")
	obj := mrb.DataWrapInterface(stmtCls, s).Value()
	if blk.IsNil() {
		return obj
	}
	res, yerr := rt.Yield1(mrb, blk, obj)
	s.close()
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return res
}

func dbTransaction(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	mode := "deferred"
	if args.Len() > 0 && !args.Item(0).IsNil() {
		v := args.Item(0)
		if v.IsSymbol() {
			mode = mrb.SymString(v.Symbol())
		} else {
			mode = mrb.String(v)
		}
	}
	beginSQL := "BEGIN " + strings.ToUpper(mode) + " TRANSACTION"
	if err := d.beforeSQL(mrb, beginSQL); err != nil {
		return raiseBefore(mrb, d, err)
	}
	if _, err := d.conn.ExecContext(context.Background(), beginSQL); err != nil {
		d.afterSQL()
		return raiseSQLiteError(mrb, d, err)
	}
	if blk.IsNil() {
		return mrb.TrueValue()
	}
	res, yerr := rt.Yield1(mrb, blk, self)
	if yerr != nil {
		_, _ = d.conn.ExecContext(context.Background(), "ROLLBACK TRANSACTION")
		d.afterSQL()
		return mrb.RaiseError(yerr)
	}
	_, err := d.conn.ExecContext(context.Background(), "COMMIT TRANSACTION")
	d.afterSQL()
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return res
}

func dbCreateFunction(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	if blk.IsNil() {
		return mrb.Raise(mrb.EArgumentError(), "create_function requires a block")
	}
	name := mrb.String(args.Item(0))
	arity := args.Item(1).Int()
	if d.rawConn == nil {
		return raiseSQLiteError(mrb, d, errors.New("raw SQLite connection unavailable"))
	}

	// Keep the Ruby block reachable on the database object.
	funcs := mrb.IVGet(self, mrb.Intern("@__functions"))
	if funcs.IsNil() {
		funcs = mrb.AryNew().Value()
		mrb.IVSet(self, mrb.Intern("@__functions"), funcs)
	}
	mrb.AryPush(funcs, blk)

	callRuby := func(goArgs ...any) (any, error) {
		rbArgs := make([]any, len(goArgs))
		for i, a := range goArgs {
			rbArgs[i] = sqlToRuby(mrb, a)
		}
		proxyCls := mrb.ClassGetUnder(mrb.ModuleGet("SQLite3"), "FunctionProxy")
		proxyObj, err := rt.Funcall(mrb, proxyCls.Value(), "new")
		if err != nil {
			return nil, err
		}
		allArgs := make([]rt.Value, 0, len(rbArgs)+1)
		allArgs = append(allArgs, proxyObj)
		for _, a := range rbArgs {
			allArgs = append(allArgs, mrb.Value(a))
		}
		ret, yerr := rt.YieldArgv(mrb, blk.Value(), allArgs)
		if yerr != nil {
			return nil, yerr
		}
		if mrb.HasExc() {
			exc := mrb.Exc()
			mrb.ExcClear()
			return nil, errors.New(mrb.String(mrb.Call(exc.Value(), "message")))
		}
		if mrb.Call(proxyObj, "__set?").Bool() {
			ret = mrb.Call(proxyObj, "result")
		}
		return rubyToSQL(mrb, ret)
	}

	var fn any
	switch arity {
	case 0:
		fn = func() (any, error) { return callRuby() }
	case 1:
		fn = func(a any) (any, error) { return callRuby(a) }
	case 2:
		fn = func(a, b any) (any, error) { return callRuby(a, b) }
	case 3:
		fn = func(a, b, c any) (any, error) { return callRuby(a, b, c) }
	case 4:
		fn = func(a, b, c, e any) (any, error) { return callRuby(a, b, c, e) }
	default:
		fn = func(a ...any) (any, error) { return callRuby(a...) }
	}
	if err := d.rawConn.RegisterFunc(name, fn, false); err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	return self
}

// ---- Statement ----

func getStmt(mrb *rt.MrbState, self rt.Value) *sqliteStmt {
	s, ok := rb.Get[*sqliteStmt](mrb, self)
	if !ok || s == nil {
		rb.Raise(mrb, "SQLite3::Exception", "uninitialized SQLite3::Statement")
		return nil
	}
	return s
}

func requireOpenStmt(mrb *rt.MrbState, self rt.Value) *sqliteStmt {
	s := getStmt(mrb, self)
	if s == nil {
		return nil
	}
	if s.closed {
		rb.Raise(mrb, "SQLite3::Exception", "cannot use a closed statement")
		return nil
	}
	return s
}

func (s *sqliteStmt) close() {
	if s.closed {
		return
	}
	s.closed = true
	if s.activeRows != nil {
		_ = s.activeRows.Close()
		s.activeRows = nil
	}
	if s.stmt != nil {
		_ = s.stmt.Close()
		s.stmt = nil
	}
}

func (s *sqliteStmt) collectBoundArgs() []any {
	maxPos := 0
	for k := range s.boundPos {
		if k > maxPos {
			maxPos = k
		}
	}
	out := make([]any, 0, maxPos+len(s.boundNamed))
	for i := 1; i <= maxPos; i++ {
		out = append(out, s.boundPos[i])
	}
	for k, v := range s.boundNamed {
		out = append(out, sql.Named(k, v))
	}
	return out
}

func stmtBindParams(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	args := mrb.GetArgs()
	idx := 1
	for i := 0; i < args.Len(); i++ {
		v := args.Item(i)
		if v.IsHash() {
			keys := mrb.HashKeys(v)
			for j := 0; j < keys.Len(); j++ {
				k := rt.RArraySlice(keys.Value())[j]
				var name string
				if k.IsSymbol() {
					name = mrb.SymString(k.Symbol())
				} else {
					name = mrb.String(k)
				}
				sv, err := rubyToSQL(mrb, mrb.HashGet(v, k))
				if err != nil {
					return mrb.Raise(mrb.ETypeError(), err.Error())
				}
				s.boundNamed[strings.TrimLeft(name, ":@$")] = sv
			}
			continue
		}
		if v.IsArray() && args.Len() == 1 {
			alen := rt.RArrayLen(v)
			for j := 0; j < alen; j++ {
				sv, err := rubyToSQL(mrb, mrb.AryRef(v, j))
				if err != nil {
					return mrb.Raise(mrb.ETypeError(), err.Error())
				}
				s.boundPos[idx] = sv
				idx++
			}
			continue
		}
		sv, err := rubyToSQL(mrb, v)
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
		s.boundPos[idx] = sv
		idx++
	}
	if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && kw.IsHash() {
		keys := mrb.HashKeys(kw)
		for j := 0; j < keys.Len(); j++ {
			k := rt.RArraySlice(keys.Value())[j]
			var name string
			if k.IsSymbol() {
				name = mrb.SymString(k.Symbol())
			} else {
				name = mrb.String(k)
			}
			sv, err := rubyToSQL(mrb, mrb.HashGet(kw, k))
			if err != nil {
				return mrb.Raise(mrb.ETypeError(), err.Error())
			}
			s.boundNamed[strings.TrimLeft(name, ":@$")] = sv
		}
	}
	return self
}

func stmtBindParam(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	args := mrb.GetArgs()
	param := args.Item(0)
	sv, err := rubyToSQL(mrb, args.Item(1))
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}
	if param.Type() == rt.MrbTTInteger {
		s.boundPos[int(param.Int())] = sv
	} else {
		var name string
		if param.IsSymbol() {
			name = mrb.SymString(param.Symbol())
		} else {
			name = mrb.String(param)
		}
		s.boundNamed[strings.TrimLeft(name, ":@$")] = sv
	}
	return self
}

func stmtClearBindings(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	s.boundPos = make(map[int]any)
	s.boundNamed = make(map[string]any)
	return self
}

func stmtExecute(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	var bindArgs []any
	if args.Len() > 0 {
		var err error
		bindArgs, err = extractBindArgs(mrb, args, 0)
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
	} else {
		bindArgs = s.collectBoundArgs()
	}
	if s.activeRows != nil {
		_ = s.activeRows.Close()
		s.activeRows = nil
	}
	s.done = false
	if err := s.db.beforeSQL(mrb, s.query); err != nil {
		return raiseBefore(mrb, s.db, err)
	}
	defer s.db.afterSQL() // the result set took the first step
	rows, err := s.stmt.QueryContext(context.Background(), bindArgs...)
	if err != nil {
		return raiseSQLiteError(mrb, s.db, err)
	}
	rsVal, err := newResultSetValue(mrb, s.db, s, rows, false)
	if err != nil {
		_ = rows.Close()
		return raiseSQLiteError(mrb, s.db, err)
	}
	if blk.IsNil() {
		return rsVal
	}
	res, yerr := rt.Yield1(mrb, blk, rsVal)
	if rs, ok := rb.Get[*sqliteResultSet](mrb, rsVal); ok && !rs.closed {
		rs.close()
	}
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return res
}

func stmtExecuteBang(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	args, blk := mrb.GetArgsWithBlock()
	var bindArgs []any
	if args.Len() > 0 {
		var err error
		bindArgs, err = extractBindArgs(mrb, args, 0)
		if err != nil {
			return mrb.Raise(mrb.ETypeError(), err.Error())
		}
	} else {
		bindArgs = s.collectBoundArgs()
	}
	if err := s.db.beforeSQL(mrb, s.query); err != nil {
		return raiseBefore(mrb, s.db, err)
	}
	defer s.db.afterSQL()
	rows, err := s.stmt.QueryContext(context.Background(), bindArgs...)
	if err != nil {
		return raiseSQLiteError(mrb, s.db, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return raiseSQLiteError(mrb, s.db, err)
	}
	var out rt.Value
	if blk.IsNil() {
		out = mrb.AryNew().Value()
	}
	for rows.Next() {
		vals, err := scanRowValues(rows, len(cols))
		if err != nil {
			return raiseSQLiteError(mrb, s.db, err)
		}
		row := rowToRuby(mrb, cols, vals, s.db.resultsAsHash)
		if blk.IsNil() {
			rt.AryPush(mrb, out.Value(), row)
		} else {
			_, _ = rt.Yield1(mrb, blk, row.Value())
			if mrb.HasExc() {
				return mrb.NilValue()
			}
		}
	}
	if err := rows.Err(); err != nil {
		return raiseSQLiteError(mrb, s.db, err)
	}
	if blk.IsNil() {
		return out
	}
	return mrb.NilValue()
}

func stmtStep(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	if s.done {
		return mrb.NilValue()
	}
	// the statement runs in Next below: the transaction state is known
	// when this returns
	defer s.db.afterSQL()
	if s.activeRows == nil {
		if err := s.db.beforeSQL(mrb, s.query); err != nil {
			return raiseBefore(mrb, s.db, err)
		}
		rows, err := s.stmt.QueryContext(context.Background(), s.collectBoundArgs()...)
		if err != nil {
			return raiseSQLiteError(mrb, s.db, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			_ = rows.Close()
			return raiseSQLiteError(mrb, s.db, err)
		}
		s.activeRows = rows
		s.activeCols = cols
		s.activeTypes = columnTypeNames(rows)
	}
	if !s.activeRows.Next() {
		err := s.activeRows.Err()
		_ = s.activeRows.Close()
		s.activeRows = nil
		s.done = true
		if err != nil {
			return raiseSQLiteError(mrb, s.db, err)
		}
		return mrb.NilValue()
	}
	vals, err := scanRowValues(s.activeRows, len(s.activeCols))
	if err != nil {
		return raiseSQLiteError(mrb, s.db, err)
	}
	return rowToRuby(mrb, s.activeCols, vals, false)
}

func stmtEach(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		return mrb.Call(self, "to_enum", mrb.SymbolValue(mrb.Intern("each")))
	}
	for {
		row := stmtStep(mrb, self)
		if mrb.HasExc() {
			return mrb.NilValue()
		}
		if row.Value().IsNil() {
			break
		}
		_, _ = rt.Yield1(mrb, blk, row.Value())
		if mrb.HasExc() {
			return mrb.NilValue()
		}
	}
	return self
}

func stmtReset(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	if s.activeRows != nil {
		_ = s.activeRows.Close()
		s.activeRows = nil
	}
	s.activeCols = nil
	s.activeTypes = nil
	s.done = false
	return self
}

func stmtClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	s.close()
	return mrb.NilValue()
}

func stmtClosedP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getStmt(mrb, self)
	if s == nil {
		return mrb.TrueValue()
	}
	return mrb.BoolValue(s.closed)
}

func stmtActiveP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getStmt(mrb, self)
	if s == nil {
		return mrb.FalseValue()
	}
	return mrb.BoolValue(!s.closed && s.activeRows != nil && !s.done)
}

func stmtDoneP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := getStmt(mrb, self)
	if s == nil {
		return mrb.TrueValue()
	}
	return mrb.BoolValue(s.done)
}

// sqlReturnsRows reports whether a SQLite statement may produce result columns.
// DML/DDL without RETURNING produce 0 columns, so column_count can return 0
// without prematurely executing the statement before step/bind_params.
func sqlReturnsRows(query string) bool {
	i := 0
	n := len(query)
	for i < n {
		for i < n && (query[i] == ' ' || query[i] == '\t' || query[i] == '\n' || query[i] == '\r' || query[i] == ';') {
			i++
		}
		if i+1 < n && query[i] == '-' && query[i+1] == '-' {
			i += 2
			for i < n && query[i] != '\n' {
				i++
			}
			continue
		}
		if i+1 < n && query[i] == '/' && query[i+1] == '*' {
			i += 2
			for i+1 < n && !(query[i] == '*' && query[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		break
	}
	start := i
	for i < n && ((query[i] >= 'A' && query[i] <= 'Z') || (query[i] >= 'a' && query[i] <= 'z')) {
		i++
	}
	kw := strings.ToUpper(query[start:i])
	switch kw {
	case "SELECT", "WITH", "EXPLAIN", "VALUES", "PRAGMA":
		return true
	}
	upper := strings.ToUpper(query[i:])
	for idx := strings.Index(upper, "RETURNING"); idx >= 0; {
		beforeOK := idx == 0 || !isSQLIdentChar(upper[idx-1])
		end := idx + len("RETURNING")
		afterOK := end == len(upper) || !isSQLIdentChar(upper[end])
		if beforeOK && afterOK {
			return true
		}
		next := strings.Index(upper[end:], "RETURNING")
		if next < 0 {
			break
		}
		idx = end + next
	}
	return false
}

func isSQLIdentChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}

func (s *sqliteStmt) ensureColumns() error {
	if s.activeCols != nil {
		return nil
	}
	if !sqlReturnsRows(s.query) {
		s.activeCols = []string{}
		return nil
	}
	rows, err := s.stmt.QueryContext(context.Background(), s.collectBoundArgs()...)
	if err != nil {
		return err
	}
	cols, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return err
	}
	if len(cols) == 0 {
		_ = rows.Next()
		err := rows.Err()
		_ = rows.Close()
		s.activeCols = []string{}
		s.activeTypes = []string{}
		s.done = true
		return err
	}
	s.activeRows = rows
	s.activeCols = cols
	s.activeTypes = columnTypeNames(rows)
	return nil
}

func stmtColumnCount(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	if err := s.ensureColumns(); err != nil {
		return raiseSQLiteError(mrb, s.db, err)
	}
	return rt.Int(int(len(s.activeCols)))
}

func stmtColumns(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	if s.activeCols == nil && sqlReturnsRows(s.query) {
		if err := s.ensureColumns(); err != nil {
			return raiseSQLiteError(mrb, s.db, err)
		}
	}
	if s.activeCols != nil {
		return cachedNames(mrb, self, "@__columns", s.activeCols, &s.colsKey)
	}
	return mrb.AryNew()
}

func stmtTypes(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	s := requireOpenStmt(mrb, self)
	if s == nil {
		return mrb.NilValue()
	}
	if s.activeTypes == nil && sqlReturnsRows(s.query) {
		if err := s.ensureColumns(); err != nil {
			return raiseSQLiteError(mrb, s.db, err)
		}
	}
	if s.activeTypes != nil {
		return cachedNames(mrb, self, "@__types", s.activeTypes, &s.typesKey)
	}
	return mrb.AryNew()
}

// ---- ResultSet ----

func columnTypeNames(rows *sql.Rows) []string {
	cts, err := rows.ColumnTypes()
	if err != nil {
		return nil
	}
	out := make([]string, len(cts))
	for i, ct := range cts {
		out[i] = ct.DatabaseTypeName()
	}
	return out
}

// cachedNames returns the statement's Array of names, the same one while
// the names stay the same: the sqlite3 gem memoizes Statement#columns and
// #types, and ActiveRecord asks once per execution of a cached statement.
// The Array is kept in an ivar of the statement (visible to both runtimes'
// GC); key holds the names it was built from.
func cachedNames(mrb *rt.MrbState, self rt.Value, iv string, names []string, key *[]string) rt.Value {
	sym := mrb.Intern(iv)
	if slices.Equal(*key, names) {
		if v := mrb.IVGet(self, sym); v.IsArray() {
			return v
		}
	}
	v := stringsToAry(mrb, names)
	_ = mrb.IVSet(self, sym, v)
	*key = append((*key)[:0], names...)
	return v
}

func stringsToAry(mrb *rt.MrbState, ss []string) rt.Value {
	ary := mrb.AryNewCapa(len(ss))
	for _, s := range ss {
		rt.AryPush(mrb, ary.Value(), mrb.StrNew(s))
	}
	return ary.Value()
}

func newResultSetValue(mrb *rt.MrbState, db *sqliteDB, stmt *sqliteStmt, rows *sql.Rows, ownStmt bool) (rt.Value, error) {
	cols, err := rows.Columns()
	if err != nil {
		return mrb.NilValue(), err
	}
	types := columnTypeNames(rows)
	if stmt != nil {
		stmt.activeCols = cols
		stmt.activeTypes = types
	}
	rs := &sqliteResultSet{
		db:    db,
		stmt:  stmt,
		rows:  rows,
		cols:  cols,
		types: types,
		ownRS: ownStmt,
	}
	rs.advance()
	rsCls := rb.ClassPath(mrb, "SQLite3::ResultSet")
	return mrb.DataWrapInterface(rsCls, rs).Value(), nil
}

func (rs *sqliteResultSet) advance() {
	if rs.closed || rs.eof || rs.rows == nil {
		rs.eof = true
		return
	}
	if rs.rows.Next() {
		vals, err := scanRowValues(rs.rows, len(rs.cols))
		if err != nil {
			rs.eof = true
			return
		}
		rs.curRow = vals
		rs.nexted = true
	} else {
		rs.eof = true
		rs.curRow = nil
		rs.nexted = false
	}
}

func (rs *sqliteResultSet) close() {
	if rs.closed {
		return
	}
	rs.closed = true
	rs.eof = true
	if rs.rows != nil {
		_ = rs.rows.Close()
		rs.rows = nil
	}
	if rs.ownRS && rs.stmt != nil {
		rs.stmt.close()
	}
}

func getRS(mrb *rt.MrbState, self rt.Value) *sqliteResultSet {
	rs, ok := rb.Get[*sqliteResultSet](mrb, self)
	if !ok || rs == nil {
		rb.Raise(mrb, "SQLite3::Exception", "uninitialized SQLite3::ResultSet")
		return nil
	}
	return rs
}

func rsNextRow(mrb *rt.MrbState, self rt.Value, asHash bool) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil || rs.closed || rs.eof || !rs.nexted {
		return mrb.NilValue()
	}
	row := rowToRuby(mrb, rs.cols, rs.curRow, asHash)
	rs.advance()
	return row
}

func rsNext(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.NilValue()
	}
	return rsNextRow(mrb, self, rs.db.resultsAsHash)
}

func rsNextHash(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rsNextRow(mrb, self, true)
}

func rsEach(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.NilValue()
	}
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		return mrb.Call(self, "to_enum", mrb.SymbolValue(mrb.Intern("each")))
	}
	for !rs.eof && !rs.closed {
		row := rsNextRow(mrb, self, rs.db.resultsAsHash)
		_, _ = rt.Yield1(mrb, blk, row.Value())
		if mrb.HasExc() {
			return mrb.NilValue()
		}
	}
	return self
}

func rsEachHash(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.NilValue()
	}
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		return mrb.Call(self, "to_enum", mrb.SymbolValue(mrb.Intern("each_hash")))
	}
	for !rs.eof && !rs.closed {
		row := rsNextRow(mrb, self, true)
		_, _ = rt.Yield1(mrb, blk, row.Value())
		if mrb.HasExc() {
			return mrb.NilValue()
		}
	}
	return self
}

func rsColumns(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.NilValue()
	}
	return stringsToAry(mrb, rs.cols)
}

func rsTypes(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.NilValue()
	}
	return stringsToAry(mrb, rs.types)
}

func rsEofP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.TrueValue()
	}
	return mrb.BoolValue(rs.eof || rs.closed)
}

func rsClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.NilValue()
	}
	rs.close()
	return mrb.NilValue()
}

func rsClosedP(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	rs := getRS(mrb, self)
	if rs == nil {
		return mrb.TrueValue()
	}
	return mrb.BoolValue(rs.closed)
}
