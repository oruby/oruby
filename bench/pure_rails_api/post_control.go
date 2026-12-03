//go:build oruby_pure

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"

	"github.com/oruby/oruby/pure"
)

// postControl measures the cost of a native HTTP response for the fixture's
// canonical GET /posts/1. Rails handles every other request and lookup miss.
type postControl struct {
	stmt     *sql.Stmt
	fallback http.Handler
	query    func(context.Context, *sql.Stmt) ([]byte, error)
}

var prepareGeneratedPost func(*sql.DB, http.Handler) (*postControl, error)

func openPostControlDB(path string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro"}
	return sql.Open("sqlite3", dsn.String())
}

func checkDirectPostApp(mrb *pure.MrbState, app pure.Value) error {
	declared, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("IBIS_DIRECT_POST_APP"))
	if err != nil || !declared.Identical(app) {
		return fmt.Errorf("the Rack entry must explicitly opt into the direct posts endpoint")
	}
	return nil
}

func preparePostControl(db *sql.DB, fallback http.Handler) (*postControl, error) {
	return preparePostEndpoint(db, fallback, `SELECT id, title, body FROM posts WHERE id = ? LIMIT 1`, queryControlPost)
}

func preparePostEndpoint(db *sql.DB, fallback http.Handler, query string, encode func(context.Context, *sql.Stmt) ([]byte, error)) (*postControl, error) {
	stmt, err := db.Prepare(query)
	if err != nil {
		return nil, err
	}
	return &postControl{stmt: stmt, fallback: fallback, query: encode}, nil
}

func queryControlPost(ctx context.Context, stmt *sql.Stmt) ([]byte, error) {
	var post struct {
		ID    int64   `json:"id"`
		Title string  `json:"title"`
		Body  *string `json:"body"`
	}
	if err := stmt.QueryRowContext(ctx, 1).Scan(&post.ID, &post.Title, &post.Body); err != nil {
		return nil, err
	}
	return json.Marshal(post)
}

func (h *postControl) writePost(w http.ResponseWriter, ctx context.Context) bool {
	body, err := h.query(ctx, h.stmt)
	if err != nil || body == nil {
		return false
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
	return true
}

func (h *postControl) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.EscapedPath() == "/posts/1" &&
		r.URL.RawQuery == "" && !r.URL.ForceQuery && r.ContentLength == 0 && len(r.TransferEncoding) == 0 &&
		len(r.Header.Values("Authorization")) == 0 && len(r.Header.Values("Cookie")) == 0 &&
		h.writePost(w, r.Context()) {
		return
	}
	h.fallback.ServeHTTP(w, r)
}
