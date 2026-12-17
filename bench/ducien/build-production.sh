#!/bin/sh
set -eu
work=/tmp/ducien-ibis.9jObaq
suffix="$1"
go build -o "$work/orubyc-production" ./cmd/orubyc
export PATH="$HOME/.local/share/mise/installs/ruby/4.0.10/bin:$PATH" ORUBY_SRC="$PWD"
export GEM_HOME="$(ruby -e 'print Gem.dir')"
/usr/bin/time -p "$work/orubyc-production" build --target=ibis --config="$work/app/ibis-production.yml" --go-ext=bcrypt,bcrypt_pbkdf,ed25519,erb,msgpack,nio4r,nokogiri,pg,puma,ruby-vips,websocket-driver -o "$work/production$suffix" >"$work/production-generate$suffix.log" 2>&1
cd "$work/production$suffix"
CGO_ENABLED=0 GOWORK=off /usr/bin/time -p go build -p 2 -tags oruby_pure -o "$work/ducien-production" ./main >"$work/production-go-build$suffix.log" 2>&1
cd "$work/app"
. "$work/runtime.env"
export B2_BUCKET=bench-only PORT=45482 ORUBY_EVAL_COMPILER="$work/orubyc-production"
unset DUCIEN_BOOT_ONLY
exec "$work/ducien-production" >"$work/production-ibis-server$suffix.log" 2>&1
