#!/bin/sh
# Builds ducien-ibis:alpine, Ducien on the pure runtime in a minimal Alpine
# image, and runs it on :3000 against the host's PostgreSQL
# (ducien_production* via host.docker.internal, or the DATABASE_URL,
# CACHE_DATABASE_URL, QUEUE_DATABASE_URL and CABLE_DATABASE_URL given).
# The container runs db:prepare before it serves: it creates the databases
# or runs pending migrations. RAILS_MASTER_KEY, when set, is passed on
# (the image has no master.key), e.g. from 1Password:
#
#   op run --account QSJVSSNBT5FAXNSH4RYZ3QLQGU --env-file=.env.op -- bench/ducien/docker/build.sh
#   # .env.op: RAILS_MASTER_KEY=op://Tal/RAILS_MASTER_KEY/password
#
#   bench/ducien/docker/build.sh            # build + run
#   NO_RUN=1 bench/ducien/docker/build.sh   # build only
#   docker run --rm ... ducien-ibis:alpine db:migrate:status   # a command
#
# DUCIEN (default ../ducien) is only read: the app is copied into WORK
# (default tmp/ducien-docker), where the Docker-only files are added.
# Needs: MRI 4.0.10 via mise with Ducien's bundle installed, Docker.
set -eu

ORUBY_SRC=$(cd "$(dirname "$0")/../../.." && pwd)
HERE="$ORUBY_SRC/bench/ducien/docker"
DUCIEN=$(cd "${DUCIEN:-$ORUBY_SRC/../ducien}" && pwd)
WORK=${WORK:-$ORUBY_SRC/tmp/ducien-docker}
IMAGE=${IMAGE:-ducien-ibis:alpine}
GOEXT=bcrypt,bcrypt_pbkdf,ed25519,erb,msgpack,nio4r,nokogiri,pg,puma,ruby-vips,websocket-driver
mkdir -p "$WORK/ctx-evalc"

echo "== orubyc (host)"
(cd "$ORUBY_SRC" && go build -o "$WORK/orubyc" ./cmd/orubyc)

echo "== app copy"
# Excludes are anchored (/docs): a bare name also drops app/services/docs & co.
rsync -a --delete --exclude /.git --exclude /node_modules --exclude /log --exclude /tmp \
  --exclude /storage --exclude /ios --exclude /docs --exclude /private --exclude /bunny-edge-script \
  --exclude /test --exclude /public/vite-dev --exclude /config/master.key "$DUCIEN/" "$WORK/app/"
mkdir -p "$WORK/app/ibis" "$WORK/app/log" "$WORK/app/tmp"
cp "$HERE/ducien_db.go.in" "$WORK/app/ibis/ducien_db.go"
cp "$HERE/ibis-docker.yml" "$HERE/ibis_docker.rb" "$WORK/app/"
cp "$HERE/zz_docker_extra_hosts.rb" "$WORK/app/config/initializers/"

echo "== Ibis project"
rm -rf "$WORK/project"
(
  cd "$WORK/app"
  PATH="$HOME/.local/share/mise/installs/ruby/4.0.10/bin:$PATH"
  GEM_HOME=$(ruby -e 'print Gem.dir')
  export PATH GEM_HOME ORUBY_SRC
  # Seeds, migrations and tasks run once (`ducien db:prepare`): bytecode in
  # the bundle, not compiled to Go
  vm=$(find db/seeds db/migrate db/*_migrate db/seeds.rb lib/tasks -name '*.rb' 2>/dev/null | sed 's/^/--aot-vm=/')
  # shellcheck disable=SC2086
  "$WORK/orubyc" build --target=ibis --config=ibis-docker.yml --go-ext="$GOEXT" $vm -o "$WORK/project"
) > "$WORK/generate.log" 2>&1 || { tail -20 "$WORK/generate.log"; exit 1; }

echo "== linux/arm64 binary (CGO_ENABLED=0)"
mkdir -p "$WORK/ctx-run"
(cd "$WORK/project" && GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOWORK=off \
  go build -p 2 -tags oruby_pure -ldflags '-s -w' -o "$WORK/ctx-run/ducien" ./main)

echo "== static musl oruby-evalc"
rsync -a --delete --exclude /.git --exclude /tmp --exclude /mruby/build --exclude /bin \
  --exclude '/lib/*.a' --exclude '*.o' --exclude '*.test' --exclude /.idea --exclude /.junie \
  --exclude '/.oruby-spec-run.*' --exclude /bench "$ORUBY_SRC/" "$WORK/ctx-evalc/src/"
docker build -f "$HERE/Dockerfile.evalc" -t ducien-ibis:evalc-builder "$WORK/ctx-evalc"
cid=$(docker create ducien-ibis:evalc-builder)
docker cp "$cid:/out/oruby-evalc" "$WORK/ctx-run/oruby-evalc"
rm -f "$WORK/ctx-run/orubyc"
docker rm "$cid" >/dev/null

echo "== image $IMAGE"
# The app's code is in the binary; only public/ is read from disk. Ducien's
# public/vite collects every local build (~280 MB, git-ignored): keep the
# files its manifest names, without source maps.
rm -rf "$WORK/ctx-run/app"
mkdir -p "$WORK/ctx-run/app/public/vite"
rsync -a --exclude /vite --exclude /vite-test --exclude '*.map' "$WORK/app/public/" "$WORK/ctx-run/app/public/"
cp -R "$WORK/app/public/vite/.vite" "$WORK/ctx-run/app/public/vite/"
(cd "$WORK/app/public/vite" && ruby -rjson -e '
  JSON.parse(File.read(".vite/manifest.json")).each_value do |v|
    puts v["file"], *v["css"], *v["assets"]
  end' | sort -u | rsync -a --files-from=- . "$WORK/ctx-run/app/public/vite/")
cp "$HERE/Dockerfile" "$HERE/docker-entrypoint.sh" "$WORK/ctx-run/"
docker build -t "$IMAGE" "$WORK/ctx-run"

[ -n "${NO_RUN:-}" ] && exit 0
[ -s "$WORK/secret_key_base" ] || openssl rand -hex 64 > "$WORK/secret_key_base"
docker rm -f ducien-ibis >/dev/null 2>&1 || true
# SECRET_KEY_BASE_DUMMY does not work here (Rails writes tmp/local_secret.txt
# under the bundle's virtual root). The -e NAME forms pass a variable only when it is set.
docker run -d --name ducien-ibis -p 3000:3000 \
  -e SECRET_KEY_BASE="$(cat "$WORK/secret_key_base")" -e DB_USER="${DB_USER:-$USER}" \
  -e RAILS_MASTER_KEY -e DATABASE_URL -e CACHE_DATABASE_URL -e QUEUE_DATABASE_URL -e CABLE_DATABASE_URL "$IMAGE"
echo "http://localhost:3000"
