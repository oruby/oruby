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

RAILS_BENCH_APP
