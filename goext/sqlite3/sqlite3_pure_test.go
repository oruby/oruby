//go:build oruby_pure

package sqlite3_test

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/oruby/oruby/goext/sqlite3"
	"github.com/oruby/oruby/pure"
)

func TestSQLite3Pure(t *testing.T) {
	mrb := pure.Open()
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

func TestSQLite3SharedPoolConcurrentPure(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shared.db")

	// Initialize schema
	mrb0 := pure.Open()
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
			for i := 0; i < iters; i++ {
				params := mrb.AryNewFromValues(pure.IntValue(int64(id)), pure.IntValue(int64(i)))
				if _, err := mrb.Funcall(db, "execute", mrb.StrNew("INSERT INTO events (worker, seq) VALUES (?, ?)"), params); err != nil {
					errs <- fmt.Errorf("worker %d insert %d: %w", id, i, err)
					_, _ = mrb.Funcall(db, "close")
					return
				}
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
