//go:build oruby_pure

package sqlite3_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/oruby/oruby/goext/sqlite3"
	"github.com/oruby/oruby/pure"
)

func TestSQLite3PreparedJSONProjection(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("sqlite3"); err != nil {
		t.Fatal(err)
	}
	cls, err := mrb.ConstGet(mrb.ModuleGet("SQLite3"), mrb.Intern("Database"))
	if err != nil {
		t.Fatal(err)
	}
	call := func(recv pure.Value, name string, args ...pure.Value) pure.Value {
		t.Helper()
		v, err := mrb.Funcall(recv, name, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return v
	}
	db := call(cls, "new", mrb.StrNew(":memory:"))
	defer call(db, "close")
	execSQL := func(query string) { call(db, "execute", mrb.StrNew(query)) }
	execSQL("CREATE TABLE posts (id INTEGER PRIMARY KEY, title TEXT, body TEXT)")
	title := "café <tag> \"quote\""
	call(db, "execute", mrb.StrNew("INSERT INTO posts VALUES (?, ?, NULL)"), pure.IntValue(1), mrb.StrNew(title))

	decode := func(v pure.Value, want any) {
		t.Helper()
		var got any
		if err := json.Unmarshal([]byte(v.String()), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
	row := map[string]any{"id": float64(1), "title": title, "body": nil}
	list := mrb.StrNew("SELECT id, title, body FROM posts ORDER BY id")
	single := mrb.StrNew("SELECT id, title, body FROM posts WHERE id = ?")
	filtered := mrb.StrNew("SELECT id, title, body FROM posts WHERE id = ? AND title = ?")
	decode(call(db, "oruby_query_json", list), []any{row})
	first := call(db, "oruby_query_first_json", single, pure.IntValue(1))
	decode(first, row)
	wantJSON := `{"id":1,"title":"café \u003ctag\u003e \"quote\"","body":null}`
	if first.String() != wantJSON {
		t.Fatalf("projection JSON bytes = %q, want %q", first.String(), wantJSON)
	}
	named := mrb.HashNew()
	mrb.HashSet(named, mrb.SymbolValue(mrb.Intern("id")), pure.IntValue(1))
	decode(call(db, "oruby_query_first_json", mrb.StrNew("WITH p AS (SELECT * FROM posts) SELECT id, title, body FROM p WHERE id = :id"), named), row)
	decode(call(db, "oruby_query_first_json", filtered, pure.IntValue(1), mrb.StrNew(title)), row)
	if got := call(db, "oruby_query_first_json", filtered, pure.IntValue(1), mrb.StrNew("' OR 1=1 --")); !got.IsNil() {
		t.Fatalf("wrong filter returned %v", got)
	}
	decode(call(db, "oruby_query_json", single, pure.IntValue(99)), []any{})

	execSQL("BEGIN IMMEDIATE")
	execSQL("INSERT INTO posts VALUES (2, 'inside', 'body')")
	if call(db, "oruby_query_first_json", single, pure.IntValue(2)).IsNil() {
		t.Fatal("projection missed the write on its connection")
	}
	execSQL("ROLLBACK")
	if !call(db, "oruby_query_first_json", single, pure.IntValue(2)).IsNil() {
		t.Fatal("projection saw a rolled-back row")
	}

	for _, query := range []string{
		"DELETE FROM posts RETURNING id",
		"WITH v AS (SELECT 1) DELETE FROM posts WHERE id IN v RETURNING id",
		"BEGIN",
		"SELECT 1 AS id, 2 AS id",
		"SELECT X'00' AS blob",
	} {
		if _, err := mrb.Funcall(db, "oruby_query_json", mrb.StrNew(query)); err == nil {
			t.Fatalf("accepted %s", query)
		}
	}
	writeProjection := t.TempDir()
	sqlite3.RegisterJSONProjection(writeProjection, "DELETE FROM posts RETURNING id", func(*sql.Rows) ([]byte, error) {
		return nil, fmt.Errorf("called the write projection encoder")
	})
	for _, tc := range []struct{ name, want string }{
		{writeProjection, "requires SELECT or WITH"},
		{"test_missing", "unknown SQLite JSON projection"},
	} {
		if _, err := mrb.Funcall(db, "oruby_query_typed_json", mrb.StrNew(tc.name)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("typed projection %s: got %v, want %q", tc.name, err, tc.want)
		}
	}
	for i := 0; i < 20; i++ {
		query := mrb.StrNew(fmt.Sprintf("SELECT %d AS number", i))
		decode(call(db, "oruby_query_first_json", query), map[string]any{"number": float64(i)})
	}
	decode(call(db, "oruby_query_json", list), []any{row})
}
