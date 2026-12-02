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

RAILS_BENCH_APP = ActionDispatch::Routing::RouteSet.new
RAILS_BENCH_APP.draw do
  get "/health", to: "health#show"
  resources :posts, only: [:index, :show, :create]
end

# Optional controls for the read-only benchmark routes.
case ENV["RAILS_BENCH_MODE"]
when "projection", "projection-body"
  module PostsProjection
    LIST_SQL = "SELECT id, title, body FROM posts ORDER BY id DESC LIMIT 20".freeze
    ID_SQL = "SELECT id, title, body FROM posts WHERE id = ? LIMIT 1".freeze

    def index
      body = Post.with_connection { |connection| connection.raw_connection.oruby_query_json(LIST_SQL) }
      posts_projection_response(body)
    end

    def show
      id = params[:id]
      return super unless /\A[0-9]+\z/.match?(id)
      body = Post.with_connection { |connection| connection.raw_connection.oruby_query_first_json(ID_SQL, id.to_i) }
      raise ActiveRecord::RecordNotFound if body.nil?
      posts_projection_response(body)
    end
  end
  if ENV["RAILS_BENCH_MODE"] == "projection-body"
    module PostsProjection
      private

      def posts_projection_response(body)
        self.content_type = "application/json"
        self.response_body = body
      end
    end
  else
    module PostsProjection
      private

      def posts_projection_response(body)
        render body: body, content_type: "application/json"
      end
    end
  end
  PostsController.prepend(PostsProjection)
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
