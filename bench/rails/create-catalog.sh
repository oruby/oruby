#!/bin/sh
# A second disposable Rails fixture with independent routes, models and views.
# Reuses the shared blog's Rails version, gems and standard asset configuration.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
source_app="$root/tmp/rails/blog"
app="$root/tmp/rails/ibis_catalog"
if [ -e "$app" ]; then
    echo "Fixture already exists: $app" >&2
    exit 1
fi
mkdir -p "$app/app/controllers" "$app/app/models" "$app/app/views/catalog" "$app/app/views/layouts" "$app/db/migrate"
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
  get "catalog/:id", to: "catalog#show", as: :product
end
RUBY
cat > app/models/product.rb <<'RUBY'
class Product < ApplicationRecord
  has_many :reviews
  has_many :offers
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
cat > db/migrate/20260101000000_create_catalog.rb <<'RUBY'
class CreateCatalog < ActiveRecord::Migration[8.1]
  def change
    create_table :products do |t|
      t.string :name, null: false
      t.string :category, null: false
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
[
  ["Pencil", "office", 100],
  ["Atlas", "book", 500],
  ["Birds", "book", 900],
  ["Cookbook", "book", 1200],
  ["Dictionary", "book", 1500]
].each do |name, category, price|
  product = Product.create!(name: name, category: category, price_cents: price, description: "#{name} & more")
  product.reviews.create!(author: "Reader", body: "A useful <#{name}>.")
  product.offers.create!(seller: "Books & Co")
end
RUBY
cat > app/controllers/catalog_controller.rb <<'RUBY'
class CatalogController < ApplicationController
  def index
    @products = Product.where(category: "book").includes(:reviews, :offers).order(price_cents: :asc).limit(2).offset(1)
  end

  def show
    @product = Product.find(params.expect(:id))
  end

  def about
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
cat > app/views/catalog/_card.html.erb <<'ERB'
<section>
  <%= link_to(product.name, product_path(product)) %>
  <p><%= product.price_cents %></p>
  <p><%= pluralize(product.reviews.size, "review") %></p>
  <p><%= pluralize(product.offers.size, "offer") %></p>
</section>
ERB
cat > app/views/catalog/show.html.erb <<'ERB'
<h1><%= @product.name %></h1>
<p><%= @product.description %></p>
<% if @product.reviews.any? %>
  <% @product.reviews.each do |review| %>
    <p><%= review.author %>: <%= review.body %></p>
  <% end %>
<% end %>
<% @product.offers.each do |offer| %>
  <p><%= offer.seller %></p>
<% end %>
ERB
cat > app/views/catalog/about.html.erb <<'ERB'
<h1><%= t("catalog.about") %></h1>
<p><%= link_to "Books", root_path %></p>
ERB
echo "Catalog fixture: $app"
