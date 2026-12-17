//go:build oruby_pure

package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPostControl(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, query := range []string{
		"CREATE TABLE posts(id INTEGER PRIMARY KEY, title TEXT, body TEXT)",
		`INSERT INTO posts VALUES(1, 'café <&>', NULL)`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	h, err := preparePostControl(db, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer h.stmt.Close()

	req := httptest.NewRequest(http.MethodGet, "/posts/1", nil)
	got := httptest.NewRecorder()
	h.ServeHTTP(got, req)
	if got.Code != 200 || got.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		got.Body.String() != `{"id":1,"title":"café \u003c\u0026\u003e","body":null}` {
		t.Fatalf("unexpected response: %d %v %q", got.Code, got.Header(), got.Body.String())
	}

	for _, tc := range []struct{ method, path, header string }{
		{"HEAD", "/posts/1", ""},
		{"GET", "/posts/%31", ""},
		{"GET", "/posts/1?format=html", ""},
		{"GET", "/posts/1", "Authorization"},
		{"GET", "/posts/1", "Cookie"},
		{"GET", "/posts/999999", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.header != "" {
			req.Header.Set(tc.header, "example")
		}
		got := httptest.NewRecorder()
		h.ServeHTTP(got, req)
		if got.Code != http.StatusTeapot {
			t.Fatalf("%s %s %s: expected Rails fallback, got %d", tc.method, tc.path, tc.header, got.Code)
		}
	}
	if _, err := db.Exec("DELETE FROM posts WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	got = httptest.NewRecorder()
	h.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/posts/1", nil))
	if got.Code != http.StatusTeapot {
		t.Fatalf("missing row: expected Rails fallback, got %d", got.Code)
	}
}
