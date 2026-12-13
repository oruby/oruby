#!/bin/sh
# Builds tmp/ducien-test/ducien-test: Ducien with its test gems and tests
# (test/system aside) on the pure runtime, a native binary for this machine.
# run.sh runs it and MRI on the same tests; compare.rb compares the results.
#
# DUCIEN (default ../ducien) is only read: the app is copied into WORK
# (default tmp/ducien-test). Needs MRI 4.0.10 via mise with Ducien's bundle,
# and Docker for the test assets.
set -eu

ORUBY_SRC=$(cd "$(dirname "$0")/../../.." && pwd)
HERE="$ORUBY_SRC/bench/ducien/tests"
DUCIEN=$(cd "${DUCIEN:-$ORUBY_SRC/../ducien}" && pwd)
WORK=${WORK:-$ORUBY_SRC/tmp/ducien-test}
GOEXT=bcrypt,bcrypt_pbkdf,ed25519,erb,msgpack,nio4r,nokogiri,pg,puma,ruby-vips,websocket-driver
mkdir -p "$WORK"

echo "== orubyc"
(cd "$ORUBY_SRC" && go build -o "$WORK/orubyc" ./cmd/orubyc)
echo "== oruby-evalc"
(cd "$ORUBY_SRC" && go build -o "$WORK/oruby-evalc" ./cmd/oruby-evalc)

echo "== app copy"
# Excludes are anchored (/docs): a bare name also drops app/services/docs & co.
rsync -a --delete --exclude /.git --exclude /node_modules --exclude /log --exclude /tmp \
  --exclude /storage --exclude /ios --exclude /docs --exclude /private --exclude /bunny-edge-script \
  --exclude /public/vite-dev --exclude /config/master.key "$DUCIEN/" "$WORK/app/"
mkdir -p "$WORK/app/log" "$WORK/app/tmp"
cp "$HERE/ibis-test.yml" "$HERE/ibis_test.rb" "$HERE/json_reporter.rb" "$WORK/app/"

echo "== test assets"
# built once for both engines (run.sh turns Vite's autoBuild off, as pure's
# Rails.root is in the binary), in Docker with node_modules in a volume:
# Ducien's own node_modules stay untouched
NODE=$(cat "$WORK/app/.node-version")
docker volume create ducien-test-node-modules > /dev/null
docker run --rm -v "$WORK/app:/app" -v ducien-test-node-modules:/app/node_modules -w /app \
  -e RAILS_ENV=test "node:$NODE" sh -c 'yarn install --immutable && npx vite build --mode test' \
  > "$WORK/vite.log" 2>&1 || { tail -20 "$WORK/vite.log"; exit 1; }

echo "== Ibis project"
rm -rf "$WORK/project"
(
  cd "$WORK/app"
  PATH="$HOME/.local/share/mise/installs/ruby/4.0.10/bin:$PATH"
  GEM_HOME=$(ruby -e 'print Gem.dir')
  export PATH GEM_HOME ORUBY_SRC
  # tests, seeds, migrations and tasks: bytecode in the bundle, as MRI runs
  # them; the app and gems are compiled to Go as in the production image
  vm=$(find db/seeds db/migrate db/*_migrate db/seeds.rb lib/tasks test -name '*.rb' -not -path 'test/system/*' \
    -not -name application_system_test_case.rb 2>/dev/null | sed 's/^/--aot-vm=/')
  # shellcheck disable=SC2086
  "$WORK/orubyc" build --target=ibis --config=ibis-test.yml --go-ext="$GOEXT" $vm -o "$WORK/project"
) > "$WORK/generate.log" 2>&1 || { tail -20 "$WORK/generate.log"; exit 1; }

echo "== binary"
(cd "$WORK/project" && CGO_ENABLED=0 GOWORK=off go build -p 2 -tags oruby_pure -o "$WORK/ducien-test" ./main)
echo "built $WORK/ducien-test"
