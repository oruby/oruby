#!/bin/sh
# Build a disposable copy of the shared Rails blog with Ibis.
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
source_app=${1:-"$root/tmp/rails/blog"}
source_app=$(cd "$source_app" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/ibis-blog.XXXXXX")
compiler=${ORUBYC:-"$root/bin/orubyc"}

cp -R "$source_app" "$work/app"
cd "$work/app"

cat > ibis_entry.rb <<'RUBY'
require "rack"
require "oruby/rack"
app = Rack::Builder.parse_file(File.expand_path("config.ru", __dir__))
app = app.first if app.is_a?(Array)
Rack::Handler::ORuby.run(app, Host: "127.0.0.1", Port: Integer(ENV.fetch("PORT", "3000")))
RUBY

cat > oruby.yml <<'YAML'
entrypoint: ibis_entry.rb
include: [app, config, db, lib, Gemfile, Gemfile.lock, config.ru, Rakefile, ibis_entry.rb]
embed_public: false
gems:
  groups: [default, production]
extensions:
  mode: go
compiler:
  ibis_rails: true
YAML

export ORUBY_SRC="$root"
export RAILS_ENV=production
export SECRET_KEY_BASE_DUMMY=1
GEM_HOME=$(ruby -e 'print Gem.dir')
export GEM_HOME

export DATABASE_URL="${IBIS_PRIMARY_DATABASE_URL:-sqlite3:$work/app/storage/production.sqlite3}"
export CACHE_DATABASE_URL="sqlite3:$work/app/storage/production_cache.sqlite3"
export QUEUE_DATABASE_URL="sqlite3:$work/app/storage/production_queue.sqlite3"
export CABLE_DATABASE_URL="sqlite3:$work/app/storage/production_cable.sqlite3"
bin/rails db:prepare assets:precompile
extensions=sqlite3,nokogiri
case "$DATABASE_URL" in
    postgres://*|postgresql://*) extensions="$extensions,pg" ;;
esac
"$compiler" build --target=ibis --go-ext="$extensions" -o "$work/generated"
cd "$work/generated"
CGO_ENABLED=0 GOWORK=off go build -tags oruby_pure -o "$work/blog-ibis" ./main

printf '\nApplication: %s/app\nIbis executable: %s/blog-ibis\nSnapshot: %s/generated/rails-snapshot.json\n' "$work" "$work" "$work"
