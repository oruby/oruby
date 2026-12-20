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
  get "catalog/tenants/help/projects/info/items", to: "catalog#dynamic_helper"
  get "catalog/tenants/:shortcode/projects/:nickname/items", to: "catalog#tenant_items"
  get "catalog/lookup/:shortcode/:nickname/shared-items", to: "catalog#slug_items"
  get "catalog/organizations/:organization_id/projects/:project_id/overview", to: "catalog#workspace_overview"
  get "catalog/organizations/:organization_id/projects/:project_id/items", to: "catalog#workspace_items"
  get "catalog/projects/:project_id/shared-items", to: "catalog#shared_items"
  get "catalog/projects/:project_id/joined-items", to: "catalog#joined_items"
  get "catalog/projects/:project_id/shared-overview", to: "catalog#shared_overview"
  get "catalog/projects/:project_id/items", to: "catalog#project_items"
  get "catalog/signed-items/:id", to: "catalog#signed_show"
  get "catalog/signed-profile", to: "catalog#signed_profile"
  get "catalog/conditional-items", to: "catalog#conditional_items"
  get "catalog/linked-projects", to: "catalog#linked_projects"
  get "catalog/subquery-projects", to: "catalog#subquery_projects"
  get "catalog/association-subquery-projects", to: "catalog#association_subquery_projects"
  get "catalog/joined-projects", to: "catalog#joined_projects"
  get "catalog/owned-projects", to: "catalog#owned_projects"
  get "catalog/organization-items", to: "catalog#organization_items"
  get "catalog/unreviewed", to: "catalog#unreviewed"
  get "catalog/filtered-reviews", to: "catalog#filtered_reviews"
  get "catalog/signed-details", to: "catalog#signed_details"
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
  belongs_to :project
  has_many :reviews
  has_many :offers

  scope :books, -> { where(category: "book") }
  scope :available, -> { where(active: true) }
  scope :by_category, ->(category) { where(category: category) }
  scope :by_price, ->(price) { where(price_cents: price) }
  scope :for_member, ->(member_id) { where(member_id: member_id) }
  scope :for_project, ->(project_id) { where(project_id: project_id) }
  scope :ordered, -> { order(price_cents: :asc, id: :desc) }
  scope :in_organization, ->(organization_id) { joins(:project).where(projects: { organization_id: organization_id }) }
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
  has_many :owned_organizations, class_name: "Organization", foreign_key: :account_id
  has_many :owned_projects, through: :owned_organizations, source: :projects
  has_many :memberships
  has_many :projects, through: :memberships
end
RUBY
cat > app/models/organization.rb <<'RUBY'
class Organization < ApplicationRecord
  belongs_to :account
  has_many :projects
end
RUBY
cat > app/models/project.rb <<'RUBY'
class Project < ApplicationRecord
  belongs_to :organization
  has_many :products
  has_many :memberships
  has_many :members, through: :memberships, source: :account
end
RUBY
cat > app/models/membership.rb <<'RUBY'
class Membership < ApplicationRecord
  belongs_to :account
  belongs_to :project
  scope :for_project, ->(project_id) { where(project_id: project_id) }
  scope :for_account, ->(account_id) { where(account_id: account_id) }
  scope :active, -> { where(active: true) }
end
RUBY
cat > app/models/login_record.rb <<'RUBY'
class LoginRecord < ApplicationRecord
  belongs_to :account
end
RUBY
cat > app/models/request_identity.rb <<'RUBY'
class RequestIdentity < ActiveSupport::CurrentAttributes
  attribute :login, :region, :organization, :project, :api_user
  delegate :account, to: :login, allow_nil: true
end
RUBY
cat > db/migrate/20260101000000_create_catalog.rb <<'RUBY'
class CreateCatalog < ActiveRecord::Migration[8.1]
  def change
    create_table :accounts do |t|
      t.string :name, null: false
    end
    create_table :organizations do |t|
      t.references :account, null: false, foreign_key: true
      t.string :name, null: false
      t.string :shortcode, null: false
      t.index [:account_id, :shortcode]
    end
    create_table :projects do |t|
      t.references :organization, null: false, foreign_key: true
      t.string :name, null: false
      t.string :nickname, null: false
      t.string :slug, null: false
      t.index [:organization_id, :nickname]
      t.index :slug
    end
    create_table :memberships do |t|
      t.references :account, null: false, foreign_key: true
      t.references :project, null: false, foreign_key: true
      t.boolean :active, null: false, default: true
      t.index [:project_id, :account_id], unique: true
    end
    create_table :login_records do |t|
      t.references :account, null: false, foreign_key: true
    end
    create_table :suppliers do |t|
      t.string :name, null: false
    end
    create_table :products do |t|
      t.references :supplier, null: false, foreign_key: true
      t.references :project, null: false, foreign_key: true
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
      t.text :body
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
Account.create!(id: 99, name: "Empty Account")
organization = Organization.create!(account_id: 42, name: "Bird Organization", shortcode: "bird")
other_organization = Organization.create!(account_id: 7, name: "Atlas Organization", shortcode: "atlas")
empty_organization = Organization.create!(account_id: 99, name: "Empty Organization", shortcode: "empty")
project = organization.projects.create!(name: "Bird Project", nickname: "roadmap", slug: "bird/roadmap")
other_project = other_organization.projects.create!(name: "Atlas Project", nickname: "roadmap", slug: "atlas/roadmap")
empty_project = empty_organization.projects.create!(name: "Empty Project", nickname: "roadmap", slug: "empty/roadmap")
Membership.create!(project: project, account_id: 42)
Membership.create!(project: project, account_id: 7)
Membership.create!(project: project, account_id: 99, active: false)
Membership.create!(project: other_project, account_id: 7)
Membership.create!(project: empty_project, account_id: 99)
# Ambiguous lookups deliberately have no uniqueness guarantee. Rails chooses
# one row, so the generated native path must defer that selection to Rails.
2.times do
  duplicate = organization.projects.create!(name: "Duplicate Project", nickname: "duplicate", slug: "bird/duplicate")
  Membership.create!(project: duplicate, account_id: 42)
end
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
                            project: ["Birds", "Cookbook"].include?(name) ? project : other_project,
                            description: "#{name} & more", supplier: category == "book" ? books : office)
  product.reviews.create!(author: "Reader", body: "A useful <#{name}>.")
  product.offers.create!(seller: "Books & Co")
  if name == "Birds"
    product.reviews.create!(author: "Second Reader", body: nil)
    product.offers.create!(seller: "Another Seller")
  end
end
Product.create!(name: "Archived", category: "book", price_cents: 2500, member_id: 42,
                active: false, description: "Archived book", supplier: books, project: project)
RUBY
cat > app/controllers/catalog_controller.rb <<'RUBY'
class CatalogController < ApplicationController
  before_action :require_member, only: :members
  before_action :require_identity, only: [:signed_members, :signed_show, :signed_details, :workspace_items, :project_items, :workspace_overview, :shared_items, :shared_overview, :tenant_items, :slug_items, :linked_projects, :subquery_projects, :association_subquery_projects, :joined_projects, :owned_projects, :joined_items]
  before_action :require_profile_identity, only: :signed_profile
  prepend_before_action :resume_conditional_identity, only: :conditional_items
  before_action :require_conditional_identity, only: :conditional_items
  before_action :catalog_api_header, if: :api_request?, only: :conditional_items
  before_action :dynamic_scope_header, if: -> { ENV.fetch("CATALOG_SCOPE_HEADER", "yes") == "yes" }, only: :dynamic_helper
  before_action :load_organization, only: [:workspace_items, :workspace_overview]
  before_action :load_project, only: [:workspace_items, :project_items, :workspace_overview, :shared_items, :shared_overview, :joined_items]
  before_action :authorize_project, only: [:workspace_items, :workspace_overview]
  before_action :load_organization_slug, only: :tenant_items
  before_action :load_project_nickname, only: :tenant_items
  before_action :load_composite_slug, only: :slug_items
  before_action :load_project_organization, only: [:project_items, :shared_items, :shared_overview, :slug_items, :joined_items]
  before_action :authorize_organization, only: :project_items
  before_action :require_membership, only: :shared_items
  before_action :authorize_joined_membership, only: :joined_items
  before_action :authorize_slug, only: :slug_items
  before_action :require_membership_scope, only: :shared_overview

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

  def tenant_items
    @products = Product.for_project(RequestIdentity.project.id).includes(:reviews, :offers, :supplier).ordered.limit(3)
  end

  def slug_items
    @products = Product.for_project(RequestIdentity.project.id).includes(:reviews, :offers, :supplier).ordered.limit(3)
  end

  def workspace_overview
  end

  def workspace_items
    @products = Product.for_project(RequestIdentity.project.id).includes(:reviews, :offers, :supplier).ordered.limit(3)
  end

  def shared_items
    @products = Product.for_project(RequestIdentity.project.id).includes(:reviews, :offers, :supplier).ordered.limit(3)
  end

  def joined_items
    @products = Product.for_project(RequestIdentity.project.id).includes(:reviews, :offers, :supplier).ordered.limit(3)
  end

  def shared_overview
  end

  def project_items
    @products = Product.for_project(RequestIdentity.project.id).includes(:reviews, :offers, :supplier).ordered.limit(3)
  end

  def signed_show
    @product = Product.for_member(RequestIdentity.account.id).find(params.expect(:id))
  end

  def signed_profile
  end

  def conditional_items
    @products = Product.books.for_member(RequestIdentity.account.id).includes(:reviews, :offers, :supplier).ordered.limit(2)
  end

  def linked_projects
    @projects = RequestIdentity.account.projects.where(memberships: { active: true }).includes(:organization).distinct.order(:id).limit(8)
  end

  def subquery_projects
    @projects = Project.where(id: Membership.for_account(RequestIdentity.account.id).active.select(:project_id)).includes(:organization).order(:id).limit(8)
  end

  def association_subquery_projects
    @projects = Project.where(id: RequestIdentity.account.projects.where(memberships: { active: true })).includes(:organization).order(:id).limit(8)
  end

  def joined_projects
    @projects = Project.joins(:members).where(memberships: { active: true }).where(id: Membership.for_account(RequestIdentity.account.id).active.select(:project_id)).includes(:organization).distinct.order(:id).limit(8)
  end

  def owned_projects
    @projects = RequestIdentity.account.owned_projects.where.not(nickname: "duplicate").includes(:organization).order(:id).limit(8)
  end

  def organization_items
    @products = Product.in_organization(params.expect(:organization_id)).where.not(category: "office").includes(:supplier, :reviews).order(:id).limit(4)
  end

  def unreviewed
    @products = Product.left_joins(:reviews).where(reviews: { id: nil }).includes(:supplier).order(:id).limit(4)
  end

  def filtered_reviews
    @products = Product.joins(:reviews).where(reviews: { author: "Reader" }).includes(:supplier, :reviews).order(:id).limit(4)
  end

  def signed_details
    @products = Product.books.for_member(RequestIdentity.account.id).includes(:reviews, :offers, :supplier).ordered.limit(2)
  end

  def signed_members
    @products = Product.books.for_member(RequestIdentity.account.id).includes(:reviews, :offers, :supplier).ordered.limit(2)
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
    member_id = { "catalog-fixture" => 42, "catalog-fixture-other" => 7, "catalog-fixture-empty" => 99 }[params[:password]]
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

  def load_organization_slug
    RequestIdentity.organization = RequestIdentity.account.owned_organizations.find_by!(shortcode: request.path_parameters[:shortcode]&.downcase)
  end

  def load_project_nickname
    RequestIdentity.project = RequestIdentity.organization.projects.find_by!(nickname: params.expect(:nickname).downcase)
  end

  def load_composite_slug
    RequestIdentity.project = Project.eager_load(:organization).find_by!(slug: "#{request.path_parameters[:shortcode]}/#{request.path_parameters[:nickname]}".downcase)
  end

  def load_organization
    RequestIdentity.organization = Organization.where(account_id: RequestIdentity.account.id).find(params.expect(:organization_id))
  end

  def load_project
    RequestIdentity.project = Project.find(params.expect(:project_id))
  end

  def authorize_project
    return if RequestIdentity.project.organization_id == RequestIdentity.organization.id
    head :forbidden
  end

  def load_project_organization
    RequestIdentity.organization = RequestIdentity.project&.organization
  end

  def require_membership
    return if Membership.exists?(project_id: RequestIdentity.project.id, account_id: RequestIdentity.account.id, active: true)
    head :forbidden
  end

  def authorize_slug
    return if RequestIdentity.organization.account_id == RequestIdentity.account.id ||
      Membership.exists?(project_id: RequestIdentity.project.id, account_id: RequestIdentity.account.id, active: true)
    head :forbidden
  end

  def authorize_joined_membership
    return if Project.joins(:members).where(id: RequestIdentity.project.id).where(memberships: { account_id: RequestIdentity.account.id, active: true }).exists?
    head :forbidden
  end

  def require_membership_scope
    return if Membership.for_project(RequestIdentity.project.id).for_account(RequestIdentity.account.id).active.exists?
    head :forbidden
  end

  def authorize_organization
    return if RequestIdentity.organization.account_id == RequestIdentity.account.id
    head :forbidden
  end

  def require_conditional_identity
    return if resume_conditional_identity
    request_identity
  end

  def resume_conditional_identity
    RequestIdentity.login = if api_request? && request.headers["Authorization"].present?
      find_conditional_token
    else
      find_profile_identity || find_conditional_token
    end
    conditional_authenticated?
  end

  def conditional_authenticated?
    RequestIdentity.login.present? || RequestIdentity.api_user.present?
  end

  def api_request?
    return @api_request unless @api_request.nil?
    @api_request = request.format.jsonapi? ||
                   request.format.json? ||
                   request.content_type == "application/vnd.api+json" ||
                   request.content_type == "application/json" ||
                   request.authorization.present?
  end

  def find_conditional_token
    return unless api_request?
    return unless request.headers["Authorization"] == "Bearer catalog-fixture-token"
    LoginRecord.find_by(account_id: 7)
  end

  def dynamic_scope_header
    response.headers["X-Catalog-Dynamic"] = "1"
  end

  def catalog_api_header
    response.headers["X-Catalog-API"] = "1"
  end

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
{
    printf '%s\n' '<p><%= RequestIdentity.account.name %></p>'
    cat app/views/catalog/details.html.erb
} > app/views/catalog/signed_details.html.erb
cp app/views/catalog/signed_details.html.erb app/views/catalog/conditional_items.html.erb
cat > app/views/catalog/linked_projects.html.erb <<'ERB'
<h1><%= RequestIdentity.account.name %></h1>
<% if @projects.any? %>
  <% @projects.each do |project| %>
    <section>
      <h2><%= project.name %></h2>
      <p><%= project.organization.name %></p>
    </section>
  <% end %>
<% else %>
  <p>No projects</p>
<% end %>
ERB
cp app/views/catalog/linked_projects.html.erb app/views/catalog/subquery_projects.html.erb
cp app/views/catalog/linked_projects.html.erb app/views/catalog/association_subquery_projects.html.erb
cp app/views/catalog/linked_projects.html.erb app/views/catalog/joined_projects.html.erb
cp app/views/catalog/linked_projects.html.erb app/views/catalog/owned_projects.html.erb
cp app/views/catalog/index.html.erb app/views/catalog/organization_items.html.erb
cp app/views/catalog/index.html.erb app/views/catalog/unreviewed.html.erb
cp app/views/catalog/index.html.erb app/views/catalog/filtered_reviews.html.erb
{
    printf '%s\n' '<h2><%= RequestIdentity.organization.name %> / <%= RequestIdentity.project.name %></h2>'
    cat app/views/catalog/signed_details.html.erb
} > app/views/catalog/workspace_items.html.erb
cp app/views/catalog/workspace_items.html.erb app/views/catalog/project_items.html.erb
cp app/views/catalog/workspace_items.html.erb app/views/catalog/shared_items.html.erb
cp app/views/catalog/workspace_items.html.erb app/views/catalog/joined_items.html.erb
cp app/views/catalog/workspace_items.html.erb app/views/catalog/tenant_items.html.erb
cp app/views/catalog/workspace_items.html.erb app/views/catalog/slug_items.html.erb
cat > app/views/catalog/workspace_overview.html.erb <<'ERB'
<h1><%= RequestIdentity.organization.name %> / <%= RequestIdentity.project.name %></h1>
<p><%= RequestIdentity.account.name %></p>
ERB
cp app/views/catalog/workspace_overview.html.erb app/views/catalog/shared_overview.html.erb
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
