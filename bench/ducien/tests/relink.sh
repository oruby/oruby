#!/bin/sh
# Rebuilds only the binary after a runtime/gem Go change (no new bundle).
set -eu
ORUBY_SRC=$(cd "$(dirname "$0")/../../.." && pwd)
WORK=${WORK:-$ORUBY_SRC/tmp/ducien-test}
cd "$WORK/project" && CGO_ENABLED=0 GOWORK=off go build -p 2 -tags oruby_pure -o "$WORK/ducien-test" ./main
echo "built $WORK/ducien-test"
