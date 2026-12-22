//go:build oruby_pure

package sqlite3_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/oruby/oruby/goext/sqlite3"
	"github.com/oruby/oruby/pure"
)

func TestSQLite3Pure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("sqlite3"); err != nil {
		t.Fatalf("require sqlite3: %v", err)
	}

	mod := mrb.ModuleGet("SQLite3")
	dbCls, _ := mrb.ConstGet(mod, mrb.Intern("Database"))
	db, err := mrb.Funcall(dbCls, "new", mrb.StrNew(":memory:"))
	if err != nil {
		t.Fatalf("SQLite3::Database.new: %v", err)
	}

	_, err = mrb.Funcall(db, "execute_batch", mrb.StrNew(`
		CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT NOT NULL, score REAL);
		INSERT INTO items (name, score) VALUES ('alice', 9.5);
	`))
	if err != nil {
		t.Fatalf("execute_batch: %v", err)
	}

	params := mrb.AryNewFromValues(mrb.StrNew("bob"), mrb.FloatValue(8.25))
	if _, err := mrb.Funcall(db, "execute", mrb.StrNew("INSERT INTO items (name, score) VALUES (?, ?)"), params); err != nil {
		t.Fatalf("execute insert: %v", err)
	}
	for method, want := range map[string]int64{"last_insert_row_id": 2, "changes": 1, "total_changes": 2} {
		got, err := mrb.Funcall(db, method)
		if err != nil || got.Int64() != want {
			t.Fatalf("%s = %v, %v, want %d", method, got, err, want)
		}
	}

	rows, err := mrb.Funcall(db, "execute", mrb.StrNew("SELECT id, name, score FROM items ORDER BY id"))
	if err != nil {
		t.Fatalf("execute select: %v", err)
	}
	slice := pure.RArraySlice(rows)
	if len(slice) != 2 {
		t.Fatalf("got %d rows, want 2", len(slice))
	}
	r0 := pure.RArraySlice(slice[0])
	if r0[0].Int() != 1 || r0[1].String() != "alice" || r0[2].Float() != 9.5 {
		t.Fatalf("unexpected row 0: %v", r0)
	}
	r1 := pure.RArraySlice(slice[1])
	if r1[0].Int() != 2 || r1[1].String() != "bob" || r1[2].Float() != 8.25 {
		t.Fatalf("unexpected row 1: %v", r1)
	}

	if _, err := mrb.Funcall(db, "close"); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestSQLite3CloseRollsBackPooledTransaction(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("sqlite3"); err != nil {
		t.Fatal(err)
	}
	call := func(receiver pure.Value, method string, args ...pure.Value) pure.Value {
		t.Helper()
		got, err := mrb.Funcall(receiver, method, args...)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return got
	}
	dbClass, err := mrb.ConstGet(mrb.ModuleGet("SQLite3"), mrb.Intern("Database"))
	if err != nil {
		t.Fatal(err)
	}
	path := mrb.StrNew(filepath.Join(t.TempDir(), "rollback.db"))
	first := call(dbClass, "new", path)
	// Keep the pool alive while the first connection is returned.
	second := call(dbClass, "new", path)
	defer call(second, "close")
	call(first, "execute", mrb.StrNew("CREATE TABLE items (id integer)"))
	call(first, "execute", mrb.StrNew("BEGIN IMMEDIATE"))
	call(first, "execute", mrb.StrNew("INSERT INTO items VALUES (1)"))
	call(first, "close")
	third := call(dbClass, "new", path)
	defer call(third, "close")
	if call(third, "transaction_active?").Bool() {
		t.Fatal("pooled connection inherited a transaction")
	}
	call(third, "execute", mrb.StrNew("BEGIN IMMEDIATE"))
	call(third, "execute", mrb.StrNew("INSERT INTO items VALUES (2)"))
	call(third, "execute", mrb.StrNew("COMMIT"))
	got := call(second, "get_first_value", mrb.StrNew("SELECT SUM(id) FROM items"))
	if got.Int64() != 2 {
		t.Fatalf("sum after rollback = %v, want 2", got)
	}
}

func TestSQLite3SharedPoolConcurrentPure(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shared.db")

	// Initialize schema
	mrb0 := pure.Open()
	defer mrb0.Close()
	if _, err := mrb0.Require("sqlite3"); err != nil {
		t.Fatalf("require sqlite3: %v", err)
	}
	dbCls0, _ := mrb0.ConstGet(mrb0.ModuleGet("SQLite3"), mrb0.Intern("Database"))
	db0, err := mrb0.Funcall(dbCls0, "new", mrb0.StrNew(dbPath))
	if err != nil {
		t.Fatalf("open init db: %v", err)
	}
	if _, err := mrb0.Funcall(db0, "execute", mrb0.StrNew(`CREATE TABLE events (id INTEGER PRIMARY KEY, worker INTEGER, seq INTEGER)`)); err != nil {
		t.Fatalf("create table: %v", err)
	}
	_, _ = mrb0.Funcall(db0, "close")

	const workers = 8
	const iters = 15
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			mrb := pure.Open()
			defer mrb.Close()
			if _, err := mrb.Require("sqlite3"); err != nil {
				errs <- err
				return
			}
			dbCls, _ := mrb.ConstGet(mrb.ModuleGet("SQLite3"), mrb.Intern("Database"))
			db, err := mrb.Funcall(dbCls, "new", mrb.StrNew(dbPath))
			if err != nil {
				errs <- fmt.Errorf("worker %d open: %w", id, err)
				return
			}
			mrb.GCRegister(db)
			defer mrb.GCUnregister(db)
			for i := 0; i < iters; i++ {
				params := mrb.AryNewFromValues(pure.IntValue(int64(id)), pure.IntValue(int64(i)))
				if _, err := mrb.Funcall(db, "execute", mrb.StrNew("INSERT INTO events (worker, seq) VALUES (?, ?)"), params); err != nil {
					errs <- fmt.Errorf("worker %d insert %d: %w", id, i, err)
					_, _ = mrb.Funcall(db, "close")
					return
				}
				// The shared SQL pool is active in other workers. Ruby GC
				// must not reflect through its internal maps.
				mrb.FullGC()
			}
			rows, err := mrb.Funcall(db, "execute", mrb.StrNew("SELECT COUNT(*) FROM events"))
			if err != nil || len(pure.RArraySlice(rows)) != 1 {
				errs <- fmt.Errorf("worker %d count: %v", id, err)
			}
			_, _ = mrb.Funcall(db, "close")
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	// Verify final total rows and ensure pool refcount drained to 0
	mrbCheck := pure.Open()
	defer mrbCheck.Close()
	_, _ = mrbCheck.Require("sqlite3")
	dbClsC, _ := mrbCheck.ConstGet(mrbCheck.ModuleGet("SQLite3"), mrbCheck.Intern("Database"))
	dbC, err := mrbCheck.Funcall(dbClsC, "new", mrbCheck.StrNew(dbPath))
	if err != nil {
		t.Fatalf("check open: %v", err)
	}
	rows, err := mrbCheck.Funcall(dbC, "execute", mrbCheck.StrNew("SELECT COUNT(*) FROM events"))
	if err != nil {
		t.Fatalf("check count: %v", err)
	}
	cnt := pure.RArraySlice(pure.RArraySlice(rows)[0])[0].Int()
	if cnt != workers*iters {
		t.Fatalf("got %d rows, want %d", cnt, workers*iters)
	}
	_, _ = mrbCheck.Funcall(dbC, "close")
}

// sqlite3-ruby 2.x's define_function(_with_flags) and TextRep (Campfire
// registers unicode_casefold with them).
func TestSQLite3DefineFunctionPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("sqlite3"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(`
db = SQLite3::Database.new(":memory:")
flags = SQLite3::Constants::TextRep::UTF8 | SQLite3::Constants::TextRep::DETERMINISTIC
db.define_function_with_flags("fold_it", flags) { |t| t&.downcase(:fold) }
db.define_function("add_all") { |*a| a.sum }
db.create_function("double_it", 1) { |func, x| func.result = x * 2 }
[db.get_first_value("SELECT fold_it('ÄB')"), db.get_first_value("SELECT fold_it(NULL)"),
 db.get_first_value("SELECT add_all(1, 2, 3)"), db.get_first_value("SELECT double_it(21)")].inspect
`, "define_function.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != `["äb", nil, 6, 42]` {
		t.Fatalf("got %s", got)
	}
}

// FTS5 is there, as in the sqlite3 gem's bundled SQLite (Campfire's search)
func TestSQLite3FTS5Pure(t *testing.T) {
	if fts5Missing != "" {
		t.Skip(fts5Missing)
	}
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.Require("sqlite3"); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.EvalString(`
db = SQLite3::Database.new(":memory:")
db.execute("CREATE VIRTUAL TABLE docs USING fts5(body, tokenize='porter')")
db.execute("INSERT INTO docs(rowid, body) VALUES (1, 'benchmarks are running'), (2, 'nothing here')")
db.execute("SELECT rowid FROM docs WHERE docs MATCH 'benchmark'").inspect
`, "fts5.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != `[[1]]` {
		t.Fatalf("got %s", got)
	}
}
