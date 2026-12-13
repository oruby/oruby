#!/bin/sh
# Runs Ducien tests on one engine and records a JSON line per test.
#
#   bench/ducien/tests/run.sh pure     test test/models         # the pure binary
#   bench/ducien/tests/run.sh mri      test test/models         # MRI 4.0.10, YJIT off
#   bench/ducien/tests/run.sh mri-yjit test test/models         # MRI 4.0.10, YJIT on
#   bench/ducien/tests/run.sh pure db:test:prepare          # any other command
#
# Results go to $WORK/results/<engine>.jsonl (TEST_JSON), wall time and output
# to <engine>.log. Each engine has its own test database
# (ducien_test_pure, ducien_test_mri); prepare it first with db:test:prepare.
# RAILS_MASTER_KEY is passed through when set (the copy has no master.key).
set -eu
ORUBY_SRC=$(cd "$(dirname "$0")/../../.." && pwd)
WORK=${WORK:-$ORUBY_SRC/tmp/ducien-test}
engine=$1; shift
db=ducien_test_${engine%-yjit}
mkdir -p "$WORK/results"
out="$WORK/results/$engine"
# VITE_RUBY_AUTO_BUILD: build.sh built the assets (pure cannot run Vite in
# its embedded Rails.root)
# HEADLESS: system tests drive Chrome without a window (Ducien's
# capybara_setup.rb opens one, with DevTools, unless HEADLESS or CI is set)
export HEADLESS=${HEADLESS-true}
export RAILS_ENV=test VITE_RUBY_AUTO_BUILD=false DATABASE_URL="postgres:///$db?host=${PGHOST:-/tmp}" TEST_JSON="$out.jsonl"
# Ducien's workflow sandbox (script/build_mruby_sandbox.sh): a file of the
# copy, which pure's embedded Rails.root does not hold
[ -x "$WORK/app/script/mruby/src/build/sandbox/bin/mruby" ] &&
  export MRUBY_BIN="$WORK/app/script/mruby/src/build/sandbox/bin/mruby"
cd "$WORK/app"
case $engine in
  pure)
    # not the app copy: its Rakefile and config/ would load from disk
    mkdir -p "$WORK/run/tmp" "$WORK/run/log" "$WORK/run/storage"
    ln -sfn "$WORK/app/public" "$WORK/run/public"
    cd "$WORK/run"
    set -- "$WORK/ducien-test" "$@"
    export ORUBY_EVAL_COMPILER="$WORK/oruby-evalc" ;;
  mri)      export RUBY_YJIT_ENABLE=0 RUBYOPT="-I$ORUBY_SRC/bench/ducien/tests/rblib"; set -- mise exec ruby@4.0.10 -- ruby bin/rails "$@" ;;
  mri-yjit) export RUBY_YJIT_ENABLE=1 RUBYOPT="-I$ORUBY_SRC/bench/ducien/tests/rblib"; set -- mise exec ruby@4.0.10 -- ruby bin/rails "$@" ;;
  *) echo "engine: pure, mri or mri-yjit" >&2; exit 2 ;;
esac
start=$(perl -MTime::HiRes=time -e 'printf "%.3f", time')
set +e
"$@" > "$out.log" 2>&1
rc=$?
set -e
end=$(perl -MTime::HiRes=time -e 'printf "%.3f", time')
wall=$(echo "$end - $start" | bc)
echo "wall=${wall}s exit=$rc" | tee -a "$out.log"
