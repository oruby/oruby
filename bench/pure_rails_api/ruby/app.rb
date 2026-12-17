require "json"
require "rack"
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"
require "action_controller"
require "action_controller/api"

ActiveRecord::Base.logger = nil
ActionController::API.logger = nil
ActionController::Base.logger = nil

db_path = ENV.fetch("RAILS_BENCH_DB")
ActiveRecord::Base.establish_connection(
  adapter: "sqlite3",
  database: db_path,
  pool: 32,
  timeout: 5000
)

class Post < ActiveRecord::Base
end

class HealthController < ActionController::API
  def show
    render json: { status: "ok" }
  end
end

class PostsController < ActionController::API
  def index
    rows = Post.order(id: :desc).limit(20).map { |p| { id: p.id, title: p.title, body: p.body } }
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

class PostsHtmlController < ActionController::Base
  VIEWS_DIR = File.expand_path("views", __dir__).freeze
  append_view_path VIEWS_DIR
  layout false

  def index
    @posts = Post.order(id: :desc).limit(20).to_a
    render template: "posts/index"
  end
end

class ActionView::Template
  RAILS_BENCH_NAMES = {
    File.join(PostsHtmlController::VIEWS_DIR, "posts/index.html.erb") => "_rails_bench_posts_index",
    File.join(PostsHtmlController::VIEWS_DIR, "posts/_post.html.erb") => "_rails_bench_posts_post"
  }.freeze

  alias_method :rails_bench_original_method_name, :method_name

  def method_name
    # Replay needs the same generated source in a fresh worker.
    @method_name ||= RAILS_BENCH_NAMES[identifier] || rails_bench_original_method_name
  end

  if ENV["BENCH_RECORD_TEMPLATES"]
    module TemplateCapture
      def compiled_source
        source = super
        if RAILS_BENCH_NAMES.key?(identifier)
          File.open(ENV.fetch("BENCH_RECORD_TEMPLATES"), "a") do |file|
            file.puts(JSON.generate({src: source, file: identifier, line: [offset, 1].max}))
          end
        end
        source
      end
    end
    prepend TemplateCapture
  end
end

RAILS_BENCH_APP = ActionDispatch::Routing::RouteSet.new
RAILS_BENCH_APP.draw do
  get "/health", to: "health#show"
  get "/posts_html", to: "posts_html#index"
  resources :posts, only: [:index, :show, :create]
end

# Optional controls for the read-only benchmark routes.
case ENV["RAILS_BENCH_MODE"]
when "projection", "projection-body", "projection-endpoint"
  module PostsProjection
    LIST_SQL = "SELECT id, title, body FROM posts ORDER BY id DESC LIMIT 20".freeze
    ID_SQL = "SELECT id, title, body FROM posts WHERE id = ? LIMIT 1".freeze

    def self.first_json(id)
      return nil unless id && /\A[0-9]+\z/.match?(id)
      id = id.to_i
      return nil if id > 9_223_372_036_854_775_807
      query_json(ID_SQL, id)
    end

    def self.list_json
      query_json(LIST_SQL)
    end

    if RUBY_ENGINE == "ruby"
      # Each leased connection has its own two prepared SELECTs.
      def self.query_json(sql, id = nil)
        Post.with_connection do |connection|
          db = connection.raw_connection
          statements = db.instance_variable_get(:@rails_bench_projections)
          unless statements
            statements = {}
            db.instance_variable_set(:@rails_bench_projections, statements)
          end
          stmt = statements[sql] ||= db.prepare(sql)
          rows = id ? stmt.execute!(id) : stmt.execute!
          columns = stmt.columns
          if id
            JSON.generate(columns.zip(rows.first).to_h) unless rows.empty?
          else
            JSON.generate(rows.map { |row| columns.zip(row).to_h })
          end
        end
      end
    elsif ENV["BENCH_ROUTE_STAGES"] == "1"
      def self.query_json(_sql, id = nil)
        before_lease = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
        acquired = finished = nil
        result = Post.with_connection do |connection|
          db = connection.raw_connection
          acquired = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
          body = id ? db.oruby_query_typed_json("posts_by_id", id) : db.oruby_query_typed_json("posts_list")
          finished = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
          body
        end
        released = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
        BenchRouteStages.record(acquired - before_lease, finished - acquired, released - finished)
        result
      end
    elsif ENV["IBIS_JSON"] == "1"
      def self.query_json(_sql, id = nil)
        Post.with_connection do |connection|
          db = connection.raw_connection
          id ? db.oruby_query_typed_json("posts_by_id", id) : db.oruby_query_typed_json("posts_list")
        end
      end
    else
      def self.query_json(sql, id = nil)
        Post.with_connection do |connection|
          db = connection.raw_connection
          id ? db.oruby_query_first_json(sql, id) : db.oruby_query_json(sql)
        end
      end
    end

    def index
      posts_projection_response(PostsProjection.list_json)
    end

    def show
      body = PostsProjection.first_json(params[:id])
      return super if body.nil?
      posts_projection_response(body)
    end
  end
  case ENV["RAILS_BENCH_MODE"]
  when "projection-endpoint"
    # Keep Rails' matcher and decoded route parameters. These two GETs are
    # explicitly mounted as Rack endpoints, without ActionController hooks.
    index_action = PostsController.action(:index)
    show_action = PostsController.action(:show)
    index = ->(env) {
      if env["REQUEST_METHOD"] == "GET"
        [200, {"content-type" => "application/json; charset=utf-8"}, [PostsProjection.list_json]]
      else
        index_action.call(env)
      end
    }
    show = ->(env) {
      route_params = env["action_dispatch.request.path_parameters"]
      body = PostsProjection.first_json(route_params[:id]) if env["REQUEST_METHOD"] == "GET" && route_params
      if body.nil?
        show_action.call(env)
      else
        [200, {"content-type" => "application/json; charset=utf-8"}, [body]]
      end
    }
    if ENV["BENCH_FIXED_POST"] == "1"
      fixed_body = PostsProjection.first_json("1")
      original_show = show
      show = ->(env) {
        if env["REQUEST_METHOD"] == "GET" && env["action_dispatch.request.path_parameters"][:id] == "1"
          [200, {"content-type" => "application/json; charset=utf-8"}, [fixed_body]]
        else
          original_show.call(env)
        end
      }
    end
    RAILS_BENCH_APP.draw do
      get "/health", to: "health#show"
      get "/posts_html", to: "posts_html#index"
      get "/posts", to: index, defaults: {controller: "posts", action: "index"}
      get "/posts/:id", to: show, as: :post, defaults: {controller: "posts", action: "show"}
      resources :posts, only: [:create]
    end
    # This standalone RouteSet has no outer middleware or authorization on
    # the prepared read. Only this exact app opts into the native experiment.
    IBIS_DIRECT_POST_APP = RAILS_BENCH_APP unless ENV["BENCH_FIXED_POST"] == "1"
  when "projection-body"
    module PostsProjection
      private

      def posts_projection_response(body)
        self.content_type = "application/json"
        self.response_body = body
      end
    end
    PostsController.prepend(PostsProjection)
  else
    module PostsProjection
      private

      def posts_projection_response(body)
        render body: body, content_type: "application/json"
      end
    end
    PostsController.prepend(PostsProjection)
  end
  RAILS_BENCH_APP
when "rails-static", "rails-lease", "rack-static", "rails-route", "rails-body"
  rows = Post.order(id: :desc).limit(20).pluck(:id, :title, :body)
  posts = rows.map { |id, title, body| { id: id, title: title, body: body } }
  POSTS_LIST_JSON = JSON.generate(posts).freeze
  POSTS_FIRST_JSON = JSON.generate(posts.find { |post| post[:id] == 1 }).freeze
  case ENV["RAILS_BENCH_MODE"]
  when "rack-static"
    ->(env) {
      case env["PATH_INFO"]
      when "/posts" then [200, {"content-type" => "application/json"}, [POSTS_LIST_JSON]]
      when "/posts/1" then [200, {"content-type" => "application/json"}, [POSTS_FIRST_JSON]]
      when "/health" then [200, {"content-type" => "application/json"}, ['{"status":"ok"}']]
      else [404, {"content-type" => "text/plain"}, ["not found"]]
      end
    }
  when "rails-route"
    index = ->(*) { [200, {"content-type" => "application/json"}, [POSTS_LIST_JSON]] }
    show = ->(*) { [200, {"content-type" => "application/json"}, [POSTS_FIRST_JSON]] }
    RAILS_BENCH_APP.draw do
      get "/health", to: "health#show"
      get "/posts_html", to: "posts_html#index"
      get "/posts", to: index
      get "/posts/:id", to: show
    end
    RAILS_BENCH_APP
  when "rails-body"
    class PostsController
      def index
        self.content_type = "application/json"
        self.response_body = POSTS_LIST_JSON
      end

      def show
        self.content_type = "application/json"
        self.response_body = POSTS_FIRST_JSON
      end
    end
    RAILS_BENCH_APP
  when "rails-lease"
    class PostsController
      def index
        Post.with_connection { |connection| connection.raw_connection }
        render body: POSTS_LIST_JSON, content_type: "application/json"
      end

      def show
        Post.with_connection { |connection| connection.raw_connection }
        render body: POSTS_FIRST_JSON, content_type: "application/json"
      end
    end
    RAILS_BENCH_APP
  else
    class PostsController
      def index
        render body: POSTS_LIST_JSON, content_type: "application/json"
      end

      def show
        render body: POSTS_FIRST_JSON, content_type: "application/json"
      end
    end
    RAILS_BENCH_APP
  end
else
  RAILS_BENCH_APP
end
