//go:build oruby_pure

package sqlite3_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

func railsAPILoadPaths(t *testing.T) (string, []string) {
	t.Helper()
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	home, _ := os.UserHomeDir()
	gemsBase := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")
	gemLibs := []string{
		"activesupport-8.1.4.1",
		"activemodel-8.1.4.1",
		"activerecord-8.1.4.1",
		"actionpack-8.1.4.1",
		"actionview-8.1.4.1",
		"erubi-1.13.1",
		"rack-3.2.8",
		"rack-session-2.1.2",
		"rack-test-2.3.0",
		"rackup-2.3.1",
		"i18n-1.15.2",
		"tzinfo-2.0.6",
		"concurrent-ruby-1.3.8",
		"rails-html-sanitizer-1.7.2",
		"rails-dom-testing-2.3.0",
		"loofah-2.25.3",
		"crass-1.0.8",
	}
	var loadPaths []string
	for _, g := range gemLibs {
		lib := filepath.Join(gemsBase, g, "lib")
		if _, err := os.Stat(lib); err == nil {
			loadPaths = append(loadPaths, lib)
		}
	}
	if len(loadPaths) < 6 {
		t.Skipf("Rails 8.1 gems not found under %s", gemsBase)
	}
	return orubyc, loadPaths
}

const railsAPIPrelude = `
module Nokogiri
  VERSION = "1.19.7"
  def self.uses_gumbo?; false; end
  module XML
    class Node; end
    class Document < Node; end
    class DocumentFragment < Node; end
    class Element < Node; end
    class Text < Node; end
    class CDATA < Text; end
    class Comment < Node; end
    module SAX
      class Document; end
    end
  end
  module HTML4
    class Document < XML::Document; end
    class DocumentFragment < XML::DocumentFragment; end
  end
  HTML = HTML4
end
$LOADED_FEATURES << "nokogiri.rb" if defined?($LOADED_FEATURES)
def (Kernel).require_with_nokogiri_stub(name); end

module Gem
  class Version
    include Comparable
    def initialize(v)
      @version = v.to_s
      @segments = @version.split(".").map(&:to_i)
    end
    def self.new(v); v.is_a?(self) ? v : super; end
    def to_s; @version; end
    def <=>(other)
      other = Version.new(other) unless other.is_a?(Version)
      @segments <=> other.instance_variable_get(:@segments)
    end
  end
  def self.path; []; end
  def self.dir; ""; end
  def self.default_dir; ""; end
  def self.loaded_specs; {}; end
end
def gem(*); true; end
`

func TestRailsAPIPureConcurrent(t *testing.T) {
	orubyc, loadPaths := railsAPILoadPaths(t)
	dbPath := filepath.Join(t.TempDir(), "rails_api.sqlite3")

	comp := pure.NewSubprocessEvalCompiler(orubyc)
	defer comp.Close()

	// Initialize SQLite3 schema once before booting the worker pool.
	setupMrb := pure.Open()
	setupMrb.SetEvalCompiler(comp)
	setupARPureLoader(setupMrb, loadPaths)
	schemaScript := railsAPIPrelude + fmt.Sprintf(`
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"

ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: %q)
ActiveRecord::Schema.define do
  create_table :posts do |t|
    t.string :title, null: false
    t.text :body
    t.timestamps
  end
end
`, dbPath)
	if _, err := setupMrb.EvalString(schemaScript, "rails_schema.rb", 1, setupMrb.TopSelf(), setupMrb.ObjectClass()); err != nil {
		if re, ok := err.(*pure.RubyError); ok {
			bt := setupMrb.Call(re.Exception(), "backtrace")
			t.Fatalf("schema setup failed: %v\nbacktrace: %s", err, setupMrb.Call(bt, "inspect").String())
		}
		setupMrb.Close()
		t.Fatalf("schema setup failed: %v", err)
	}
	setupMrb.Close()

	workerBoot := railsAPIPrelude + fmt.Sprintf(`
require "json"
require "rack"
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"
require "action_controller"
require "action_controller/api"

ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: %q)

class Post < ActiveRecord::Base
end

class PostsController < ActionController::API
  def index
    rows = Post.order(:id).map { |p| { id: p.id, title: p.title, body: p.body } }
    render json: rows
  end

  def show
    p = Post.find(params[:id])
    render json: { id: p.id, title: p.title, body: p.body }
  end

  def create
    data = JSON.parse(request.body.read)
    p = Post.create!(title: data["title"], body: data["body"])
    render json: { id: p.id, title: p.title, body: p.body }, status: :created
  end

  def update
    p = Post.find(params[:id])
    data = JSON.parse(request.body.read)
    p.update!(
      title: data.key?("title") ? data["title"] : p.title,
      body: data.key?("body") ? data["body"] : p.body
    )
    render json: { id: p.id, title: p.title, body: p.body }
  end

  def destroy
    Post.find(params[:id]).destroy!
    head :no_content
  end
end

routes = ActionDispatch::Routing::RouteSet.new
routes.draw do
  resources :posts, only: [:index, :show, :create, :update, :destroy]
end
routes
`, dbPath)

	pool, err := rack.NewPurePool(4, func(mrb *pure.MrbState) (pure.Value, error) {
		mrb.SetEvalCompiler(comp)
		setupARPureLoader(mrb, loadPaths)
		return mrb.EvalString(workerBoot, "rails_app.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	})
	if err != nil {
		t.Fatalf("rack.NewPurePool failed: %v", err)
	}
	defer pool.Close()

	srv := httptest.NewServer(pool)
	defer srv.Close()

	type postJSON struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}

	// 1. POST /posts -> 201
	resp, err := http.Post(srv.URL+"/posts", "application/json", bytes.NewBufferString(`{"title":"First","body":"Hello"}`))
	if err != nil {
		t.Fatalf("POST /posts: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /posts status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}
	var created postJSON
	if err := json.Unmarshal(bodyBytes, &created); err != nil || created.ID == 0 || created.Title != "First" || created.Body != "Hello" {
		t.Fatalf("POST /posts decode: %v (%s)", err, string(bodyBytes))
	}

	// 2. GET /posts -> 200
	resp, err = http.Get(srv.URL + "/posts")
	if err != nil {
		t.Fatalf("GET /posts: %v", err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /posts status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}
	var list []postJSON
	if err := json.Unmarshal(bodyBytes, &list); err != nil || len(list) != 1 {
		t.Fatalf("GET /posts decode: err=%v len=%d body=%s", err, len(list), string(bodyBytes))
	}

	// 3. GET /posts/:id -> 200
	resp, err = http.Get(fmt.Sprintf("%s/posts/%d", srv.URL, created.ID))
	if err != nil {
		t.Fatalf("GET /posts/%d: %v", created.ID, err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /posts/%d status=%d body=%s", created.ID, resp.StatusCode, string(bodyBytes))
	}

	// 4. PATCH /posts/:id -> 200
	req, _ := http.NewRequest(http.MethodPatch, fmt.Sprintf("%s/posts/%d", srv.URL, created.ID), bytes.NewBufferString(`{"body":"Updated"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PATCH /posts/%d: %v", created.ID, err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /posts/%d status=%d body=%s", created.ID, resp.StatusCode, string(bodyBytes))
	}
	var updated postJSON
	if err := json.Unmarshal(bodyBytes, &updated); err != nil || updated.Body != "Updated" {
		t.Fatalf("PATCH decode: err=%v body=%s", err, string(bodyBytes))
	}

	// 5. DELETE /posts/:id -> 204
	req, _ = http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/posts/%d", srv.URL, created.ID), nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DELETE /posts/%d: %v", created.ID, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /posts/%d status=%d", created.ID, resp.StatusCode)
	}

	// 6. Concurrent fan-out: 8 goroutines x 5 creates + 5 reads = 80 requests across 4 workers
	const goroutines = 8
	const perWorker = 5
	var wg sync.WaitGroup
	var errs atomic.Int64
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(gid int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				payload := fmt.Sprintf(`{"title":"g%d-%d","body":"concurrent"}`, gid, i)
				r, err := http.Post(srv.URL+"/posts", "application/json", bytes.NewBufferString(payload))
				if err != nil {
					errs.Add(1)
					continue
				}
				_, _ = io.ReadAll(r.Body)
				r.Body.Close()
				if r.StatusCode != http.StatusCreated {
					errs.Add(1)
				}

				rg, err := http.Get(srv.URL + "/posts")
				if err != nil {
					errs.Add(1)
					continue
				}
				_, _ = io.ReadAll(rg.Body)
				rg.Body.Close()
				if rg.StatusCode != http.StatusOK {
					errs.Add(1)
				}
			}
		}(g)
	}
	wg.Wait()
	if errs.Load() != 0 {
		t.Fatalf("concurrent requests had %d errors", errs.Load())
	}

	resp, err = http.Get(srv.URL + "/posts")
	if err != nil {
		t.Fatalf("final GET /posts: %v", err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	list = nil
	if err := json.Unmarshal(bodyBytes, &list); err != nil || len(list) != goroutines*perWorker {
		t.Fatalf("final GET /posts: err=%v len=%d want=%d", err, len(list), goroutines*perWorker)
	}
}

func TestRailsHTMLViewERBPure(t *testing.T) {
	orubyc, loadPaths := railsAPILoadPaths(t)
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "rails_html.sqlite3")
	viewsDir := filepath.Join(tmpDir, "views")
	postsDir := filepath.Join(viewsDir, "posts")
	if err := os.MkdirAll(postsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(postsDir, "index.html.erb"), []byte(`<!DOCTYPE html>
<html>
<head><title>Posts</title></head>
<body>
  <h1>Posts</h1>
  <p><%= link_to "Health", "/health" %></p>
  <ul class="posts">
    <%= render partial: "posts/post", collection: @posts, as: :post %>
  </ul>
</body>
</html>
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(postsDir, "_post.html.erb"), []byte(`<li><%= link_to post.title, "/posts/#{post.id}" %>: <%= post.body %></li>
`), 0o644); err != nil {
		t.Fatal(err)
	}

	comp := pure.NewSubprocessEvalCompiler(orubyc)
	defer comp.Close()

	setupMrb := pure.Open()
	setupMrb.SetEvalCompiler(comp)
	setupARPureLoader(setupMrb, loadPaths)
	schemaScript := railsAPIPrelude + fmt.Sprintf(`
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"

ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: %q)
ActiveRecord::Schema.define do
  create_table :posts do |t|
    t.string :title, null: false
    t.text :body
    t.timestamps
  end
end

class Post < ActiveRecord::Base; end
Post.create!(title: "First", body: "Alpha")
Post.create!(title: "Second", body: "Beta <b>tag</b> & more")
`, dbPath)
	_, err := setupMrb.EvalString(schemaScript, "html_schema.rb", 1, setupMrb.TopSelf(), setupMrb.ObjectClass())
	setupMrb.Close()
	if err != nil {
		t.Fatalf("schema setup failed: %v", err)
	}

	appScript := railsAPIPrelude + fmt.Sprintf(`
require "json"
require "rack"
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"
require "action_controller"

ActiveRecord::Base.logger = nil
ActionController::Base.logger = nil
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: %q)

class Post < ActiveRecord::Base; end

class PostsHtmlController < ActionController::Base
  append_view_path %q
  layout false

  def index
    @posts = Post.order(:id).to_a
    render template: "posts/index"
  end
end

routes = ActionDispatch::Routing::RouteSet.new
routes.draw do
  get "/posts_html", to: "posts_html#index"
end
routes
`, dbPath, viewsDir)

	pool, err := rack.NewPurePool(2, func(mrb *pure.MrbState) (pure.Value, error) {
		mrb.SetEvalCompiler(comp)
		setupARPureLoader(mrb, loadPaths)
		return mrb.EvalString(appScript, "rails_html_app.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	})
	if err != nil {
		t.Fatalf("NewPurePool: %v", err)
	}
	defer pool.Close()

	srv := httptest.NewServer(pool)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/posts_html")
	if err != nil {
		t.Fatalf("GET /posts_html: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(bodyBytes)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /posts_html status=%d body=%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type=%q, want text/html", ct)
	}
	for _, want := range []string{
		`<a href="/health">Health</a>`,
		`<li><a href="/posts/1">First</a>: Alpha</li>`,
		`<li><a href="/posts/2">Second</a>: Beta &lt;b&gt;tag&lt;/b&gt; &amp; more</li>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("HTML body missing %q\nbody:\n%s", want, body)
		}
	}
}
