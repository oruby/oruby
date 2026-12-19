#!/bin/sh
# A second disposable Rails fixture with independent routes, models and views.
# Reuses the shared blog's Rails version, gems and standard asset configuration.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
source_app="$root/tmp/rails/blog"
name=${1:-ibis_catalog}
case "$name" in
    ''|*[!a-z0-9_]*) echo "Usage: $0 [fixture_name]" >&2; exit 2 ;;
esac
app="$root/tmp/rails/$name"
if [ -e "$app" ]; then
    echo "Fixture already exists: $app" >&2
    exit 1
fi
mkdir -p "$app/app/controllers" "$app/app/helpers" "$app/app/models" "$app/app/views/catalog" "$app/app/views/layouts" "$app/db/migrate"
cp -R "$source_app/config" "$source_app/bin" "$source_app/public" "$source_app/lib" "$app/"
cp "$source_app/Gemfile" "$source_app/Gemfile.lock" "$source_app/Rakefile" "$source_app/config.ru" "$app/"
cp -R "$source_app/app/assets" "$source_app/app/javascript" "$app/app/"
cp "$source_app/app/controllers/application_controller.rb" "$app/app/controllers/"
cp "$source_app/app/models/application_record.rb" "$app/app/models/"
cp "$source_app/db/cache_schema.rb" "$source_app/db/queue_schema.rb" "$source_app/db/cable_schema.rb" "$app/db/"
cd "$app"
# The new fixture uses its own module and runtime secret.
rm -f config/master.key config/credentials.yml.enc
ruby -pi -e 'gsub("module Blog", "module IbisCatalog")' config/application.rb
cat >> Gemfile <<'RUBY'

gem "pg", "~> 1.7"
RUBY
# Resolve the local platform; the shared lock also contains foreign platforms.
ruby -e 'path = "Gemfile.lock"; lock = File.read(path); File.write(path, lock.sub(/^PLATFORMS\n(?:  [^\n]+\n)+/, "PLATFORMS\n  #{Gem::Platform.local}\n"))'
bundle lock --local
cat > config/routes.rb <<'RUBY'
Rails.application.routes.draw do
  root "catalog#index"
  get "about", to: "catalog#about"
  get "catalog/search", to: "catalog#search"
  get "catalog/filter", to: "catalog#filter"
  get "catalog/dynamic-helper", to: "catalog#dynamic_helper"
  get "catalog/dynamic-scope", to: "catalog#dynamic_scope"
  get "catalog/available", to: "catalog#available"
  get "catalog/details", to: "catalog#details"
  get "catalog/signed-items/:id", to: "catalog#signed_show"
  get "catalog/signed-profile", to: "catalog#signed_profile"
  get "catalog/signed-members", to: "catalog#signed_members"
  get "catalog/members", to: "catalog#members"
  post "catalog/login", to: "catalog#login"
  post "catalog/logout", to: "catalog#logout"
  post "catalog/flash", to: "catalog#flash_message"
  get "catalog/:id", to: "catalog#show", as: :product
end
RUBY
cat > app/models/product.rb <<'RUBY'
class Product < ApplicationRecord
  belongs_to :supplier
  has_many :reviews
  has_many :offers

  scope :books, -> { where(category: "book") }
  scope :available, -> { where(active: true) }
  scope :by_category, ->(category) { where(category: category) }
  scope :by_price, ->(price) { where(price_cents: price) }
  scope :for_member, ->(member_id) { where(member_id: member_id) }
  scope :ordered, -> { order(price_cents: :asc, id: :desc) }
  scope :runtime_category, -> { where(category: ENV.fetch("CATALOG_CATEGORY", "book")) }
end
RUBY
cat > app/models/supplier.rb <<'RUBY'
class Supplier < ApplicationRecord
  has_many :products
end
RUBY
cat > app/models/review.rb <<'RUBY'
class Review < ApplicationRecord
  belongs_to :product
end
RUBY
cat > app/models/offer.rb <<'RUBY'
class Offer < ApplicationRecord
  belongs_to :product
end
RUBY
cat > app/models/account.rb <<'RUBY'
class Account < ApplicationRecord
end
RUBY
cat > app/models/login_record.rb <<'RUBY'
class LoginRecord < ApplicationRecord
  belongs_to :account
end
RUBY
cat > app/models/request_identity.rb <<'RUBY'
class RequestIdentity < ActiveSupport::CurrentAttributes
  attribute :login, :region
  delegate :account, to: :login, allow_nil: true
end
RUBY
cat > db/migrate/20260101000000_create_catalog.rb <<'RUBY'
class CreateCatalog < ActiveRecord::Migration[8.1]
  def change
    create_table :accounts do |t|
      t.string :name, null: false
    end
    create_table :login_records do |t|
      t.references :account, null: false, foreign_key: true
    end
    create_table :suppliers do |t|
      t.string :name, null: false
    end
    create_table :products do |t|
      t.references :supplier, null: false, foreign_key: true
      t.string :name, null: false
      t.string :category, null: false
      t.integer :member_id, null: false
      t.boolean :active, null: false, default: true
      t.integer :price_cents, null: false
      t.text :description, null: false
    end
    create_table :reviews do |t|
      t.references :product, null: false, foreign_key: true
      t.string :author, null: false
      t.text :body, null: false
    end
    create_table :offers do |t|
      t.references :product, null: false, foreign_key: true
      t.string :seller, null: false
    end
  end
end
RUBY
cat > db/seeds.rb <<'RUBY'
return if Product.exists?
Account.create!(id: 42, name: "Bird & Book Member")
Account.create!(id: 7, name: "Atlas Member")
books = Supplier.create!(name: "North & Co")
office = Supplier.create!(name: "Office Co")
[
  ["Pencil", "office", 100],
  ["Atlas", "book", 500],
  ["Birds", "book", 900],
  ["Cookbook", "book", 1200],
  ["Dictionary", "book", 1500]
].each do |name, category, price|
  product = Product.create!(name: name, category: category, price_cents: price,
                            member_id: ["Birds", "Cookbook"].include?(name) ? 42 : 7,
                            description: "#{name} & more", supplier: category == "book" ? books : office)
  product.reviews.create!(author: "Reader", body: "A useful <#{name}>.")
  product.offers.create!(seller: "Books & Co")
end
Product.create!(name: "Archived", category: "book", price_cents: 2500, member_id: 42,
                active: false, description: "Archived book", supplier: books)
RUBY
cat > app/controllers/catalog_controller.rb <<'RUBY'
class CatalogController < ApplicationController
  before_action :require_member, only: :members
  before_action :require_identity, only: [:signed_members, :signed_show]
  before_action :require_profile_identity, only: :signed_profile

  def index
    @products = Product.books.includes(:reviews, :offers, :supplier).order(price_cents: :asc).limit(2).offset(1)
  end

  def search
    @products = Product.by_category(params.expect(:category)).includes(:reviews, :offers, :supplier)
                       .ordered.limit(params.expect(:limit).to_i).offset(params[:offset].to_i)
  end

  def filter
    @products = Product.where(category: params[:category]).by_price(params.expect(:price)).ordered
  end

  def show
    @product = Product.find(params.expect(:id))
  end

  def about
  end

  def dynamic_helper
  end

  def members
    @products = Product.books.for_member(session[:member_id]).includes(:reviews, :offers, :supplier).order(price_cents: :asc).limit(2)
  end

  def signed_show
    @product = Product.for_member(RequestIdentity.account.id).find(params.expect(:id))
  end

  def signed_profile
  end

  def signed_members
    @products = Product.books.for_member(RequestIdentity.account.id).includes(:reviews, :offers, :supplier).order(price_cents: :asc).limit(2)
  end

  def dynamic_scope
    @products = Product.runtime_category.includes(:reviews, :offers, :supplier).ordered.limit(2)
  end

  def available
    @products = Product.available.books.includes(:reviews, :offers, :supplier).ordered
  end

  def details
    @products = Product.by_category(params.expect(:category)).includes(:reviews, :offers, :supplier).ordered
  end

  # Disposable benchmark credentials and a Rails-generated browser session.
  def login
    member_id = { "catalog-fixture" => 42, "catalog-fixture-other" => 7 }[params[:password]]
    return head :unauthorized unless member_id
    session[:member_id] = member_id
    cookies.signed[:session_id] = LoginRecord.create!(account_id: member_id).id
    cookies[:preferences] = "compact"
    head :no_content
  end

  def logout
    LoginRecord.find_by(id: cookies.signed[:session_id])&.destroy!
    reset_session
    cookies.delete(:session_id)
    head :no_content
  end

  def flash_message
    flash[:notice] = "Signed in"
    head :no_content
  end

  private

  def require_profile_identity
    return if resume_profile_identity
    request_identity
  end

  def resume_profile_identity
    RequestIdentity.login ||= find_profile_identity
  end

  def find_profile_identity
    LoginRecord.find_by(id: cookies.signed[:session_id])
  end

  def require_identity
    resume_identity || request_identity
  end

  def resume_identity
    RequestIdentity.login ||= find_identity_by_cookie
  end

  def find_identity_by_cookie
    LoginRecord.find_by(id: cookies.signed[:session_id]) if cookies.signed[:session_id]
  end

  def request_identity
    head :unauthorized
  end

  def require_member
    return if session[:member_id]
    head :unauthorized
  end
end
RUBY
cat > app/helpers/catalog_helper.rb <<'RUBY'
module CatalogHelper
  def catalog_badge(label, tooltip)
    content_tag(:span, label, class: "catalog-badge", title: tooltip)
  end

  def catalog_label(name, supplier)
    "Item: #{name} — #{supplier}"
  end

  def request_badge(label)
    content_tag(:span, label, title: request.path)
  end
end
RUBY
cat > config/locales/catalog.en.yml <<'YAML'
en:
  catalog:
    title: "Book catalog"
    about: "About the catalog"
YAML
cat > app/views/layouts/application.html.erb <<'ERB'
<!DOCTYPE html>
<html>
  <head>
    <title>Catalog</title>
    <%= csrf_meta_tags %>
    <%= csp_meta_tag %>
    <%= stylesheet_link_tag :app, "data-turbo-track": "reload" %>
    <%= javascript_importmap_tags %>
  </head>
  <body>
    <p><%= link_to "About", about_path %></p>
    <%= yield %>
  </body>
</html>
ERB
cat > app/views/catalog/index.html.erb <<'ERB'
<h1><%= t("catalog.title") %></h1>
<% unless @products.empty? %>
  <% @products.each do |product| %>
    <%= render partial: "card", locals: { product: product } %>
  <% end %>
<% else %>
  <p>No products</p>
<% end %>
ERB
cp app/views/catalog/index.html.erb app/views/catalog/search.html.erb
cp app/views/catalog/index.html.erb app/views/catalog/filter.html.erb
cp app/views/catalog/index.html.erb app/views/catalog/members.html.erb
{
    printf '%s\n' '<p><%= RequestIdentity.account.name %></p>'
    cat app/views/catalog/index.html.erb
} > app/views/catalog/signed_members.html.erb
cat > app/views/catalog/signed_profile.html.erb <<'ERB'
<h1><%= RequestIdentity.account.name %></h1>
ERB
cp app/views/catalog/index.html.erb app/views/catalog/dynamic_scope.html.erb
cp app/views/catalog/index.html.erb app/views/catalog/available.html.erb
cat > app/views/catalog/details.html.erb <<'ERB'
<h1><%= t("catalog.title") %></h1>
<% if @products.any? %>
  <% @products.each do |product| %>
    <section>
      <h2><%= product.name %></h2>
      <p><%= product.supplier.name %></p>
      <% product.reviews.each do |review| %>
        <p><%= review.author %>: <%= review.body %></p>
      <% end %>
      <% product.offers.each do |offer| %>
        <p><%= offer.seller %></p>
      <% end %>
    </section>
  <% end %>
<% else %>
  <p>No products</p>
<% end %>
ERB
cat > app/views/catalog/_card.html.erb <<'ERB'
<section>
  <%= link_to(product.name, product_path(product)) %>
  <p><%= product.price_cents %></p>
  <%= content_tag(:p, product.supplier.name, class: "supplier") %>
  <%= catalog_badge(product.name, product.supplier.name) %>
  <p><%= catalog_label(product.name, product.supplier.name) %></p>
  <p><%= pluralize(product.reviews.size, "review") %></p>
  <p><%= pluralize(product.offers.size, "offer") %></p>
</section>
ERB
cat > app/views/catalog/show.html.erb <<'ERB'
<h1><%= @product.name %></h1>
<p><%= @product.description %></p>
<%= content_tag(:p, @product.supplier.name, class: "supplier") %>
<%= catalog_badge(@product.name, @product.supplier.name) %>
<p><%= catalog_label(@product.name, @product.supplier.name) %></p>
<% if @product.reviews.any? %>
  <% @product.reviews.each do |review| %>
    <p><%= review.author %>: <%= review.body %></p>
  <% end %>
<% end %>
<% @product.offers.each do |offer| %>
  <p><%= offer.seller %></p>
<% end %>
ERB
cp app/views/catalog/show.html.erb app/views/catalog/signed_show.html.erb
cat > app/views/catalog/about.html.erb <<'ERB'
<h1><%= t("catalog.about") %></h1>
<p><%= link_to "Books", root_path %></p>
ERB
cat > app/views/catalog/dynamic_helper.html.erb <<'ERB'
<%= request_badge("Request-dependent") %>
ERB
echo "Catalog fixture: $app"
