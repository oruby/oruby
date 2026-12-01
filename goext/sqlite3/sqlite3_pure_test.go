//go:build oruby_pure

package sqlite3_test

import (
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
