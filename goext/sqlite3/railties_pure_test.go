//go:build oruby_pure && cgo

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
	"testing"

	"github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

func railtiesLoadPaths(t *testing.T) (string, []string) {
	t.Helper()
	orubyc, loadPaths := railsAPILoadPaths(t)
	home, _ := os.UserHomeDir()
	gemsBase := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")
	extraGems := []string{
		"railties-8.1.4.1",
		"zeitwerk-2.8.3",
		"thor-1.5.0",
		"rake-13.4.2",
	}
	for _, g := range extraGems {
		lib := filepath.Join(gemsBase, g, "lib")
		if _, err := os.Stat(lib); err == nil {
			loadPaths = append(loadPaths, lib)
		}
	}
	return orubyc, loadPaths
}

func writeSkeletonFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRailsNewAPISkeletonPure(t *testing.T) {
	orubyc, loadPaths := railtiesLoadPaths(t)
	appRoot := t.TempDir()
	dbPath := filepath.Join(appRoot, "db", "production.sqlite3")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RAILS_ENV", "production")
	t.Setenv("RAILS_DB_PATH", dbPath)

	writeSkeletonFile(t, appRoot, "config.ru", `
require_relative "config/environment"
run Rails.application
`)
	writeSkeletonFile(t, appRoot, "config/application.rb", `
require "rails"
require "active_model/railtie"
require "active_record/railtie"
require "action_controller/railtie"

module DemoApi
  class Application < Rails::Application
    config.load_defaults 8.1
    config.api_only = true
    config.enable_reloading = false
    config.eager_load = false
    config.secret_key_base = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    config.hosts.clear
    config.logger = Logger.new(nil)
    config.active_record.logger = nil
  end
end
`)
	writeSkeletonFile(t, appRoot, "config/environment.rb", `
require_relative "application"
Rails.application.initialize!
`)
	writeSkeletonFile(t, appRoot, "config/routes.rb", `
Rails.application.routes.draw do
  get "/health", to: "health#show"
  resources :posts, only: [:index, :show, :create]
end
`)
	writeSkeletonFile(t, appRoot, "config/database.yml", `
default: &default
  adapter: sqlite3
  pool: 5
  timeout: 5000

development:
  <<: *default
  database: <%= ENV.fetch("RAILS_DB_PATH") %>

production:
  <<: *default
  database: <%= ENV.fetch("RAILS_DB_PATH") %>
`)
	writeSkeletonFile(t, appRoot, "app/models/post.rb", `
class Post < ActiveRecord::Base
end
`)
	writeSkeletonFile(t, appRoot, "app/controllers/health_controller.rb", `
class HealthController < ActionController::API
  def show
    render json: { status: "ok", rails: Rails.version }
  end
end
`)
	writeSkeletonFile(t, appRoot, "app/controllers/posts_controller.rb", `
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
end
`)

	comp := pure.NewSubprocessEvalCompiler(orubyc)
	defer comp.Close()

	envFile := filepath.Join(appRoot, "config", "environment.rb")
	bootScript := railsAPIPrelude + fmt.Sprintf(`
require %q
Rails.application
`, envFile)

	// Boot once to initialize schema.
	setupMrb := pure.Open()
	setupMrb.SetEvalCompiler(comp)
	setupARPureLoader(setupMrb, loadPaths)
	if _, err := setupMrb.EvalString(bootScript+`
ActiveRecord::Schema.define do
  create_table :posts, if_not_exists: true do |t|
    t.string :title, null: false
    t.text :body
    t.timestamps
  end
end
`, "rails_skeleton_setup.rb", 1, setupMrb.TopSelf(), setupMrb.ObjectClass()); err != nil {
		setupMrb.Close()
		t.Fatalf("rails skeleton setup failed: %v", err)
	}
	setupMrb.Close()

	pool, err := rack.NewPurePool(2, func(mrb *pure.MrbState) (pure.Value, error) {
		mrb.SetEvalCompiler(comp)
		setupARPureLoader(mrb, loadPaths)
		return mrb.EvalString(bootScript, "rails_skeleton_boot.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	})
	if err != nil {
		t.Fatalf("rack.NewPurePool failed: %v", err)
	}
	defer pool.Close()

	srv := httptest.NewServer(pool)
	defer srv.Close()

	// 1. GET /health -> 200 {"status":"ok","rails":"8.1.4.1"}
	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /health status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}
	var health map[string]string
	if err := json.Unmarshal(bodyBytes, &health); err != nil || health["status"] != "ok" || health["rails"] != "8.1.4.1" {
		t.Fatalf("GET /health unexpected: err=%v body=%s", err, string(bodyBytes))
	}

	// 2. POST /posts -> 201 (exercises Zeitwerk autoloading PostsController + Post)
	resp, err = http.Post(srv.URL+"/posts", "application/json", bytes.NewBufferString(`{"title":"Railties","body":"Zeitwerk works"}`))
	if err != nil {
		t.Fatalf("POST /posts: %v", err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /posts status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}
	var created struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if err := json.Unmarshal(bodyBytes, &created); err != nil || created.ID == 0 || created.Title != "Railties" {
		t.Fatalf("POST /posts decode: err=%v body=%s", err, string(bodyBytes))
	}

	// 3. GET /posts -> 200
	resp, err = http.Get(srv.URL + "/posts")
	if err != nil {
		t.Fatalf("GET /posts: %v", err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /posts status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}
	var list []map[string]any
	if err := json.Unmarshal(bodyBytes, &list); err != nil || len(list) != 1 {
		t.Fatalf("GET /posts decode: err=%v len=%d body=%s", err, len(list), string(bodyBytes))
	}

	// 4. GET /posts/:id -> 200
	resp, err = http.Get(fmt.Sprintf("%s/posts/%d", srv.URL, created.ID))
	if err != nil {
		t.Fatalf("GET /posts/%d: %v", created.ID, err)
	}
	bodyBytes, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /posts/%d status=%d body=%s", created.ID, resp.StatusCode, string(bodyBytes))
	}
}
