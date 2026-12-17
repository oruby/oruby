#!/bin/sh
# From the repository root, after building both Docker targets.
set -eu
control=${1:-rails-bench:ibis-html-counts}
paths=${2:-rails-bench:ibis-html-paths}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# Allow the images' unprivileged user to save the reference and candidate bodies.
mkdir -m 777 "$work/bodies"
for variant in normal param helper options; do
  for image in "$control" "$paths"; do
    set -- --rm --cpus=2 -e GOMAXPROCS=2 -e 'BENCH_ONLY=posts (html)' -e BENCH_N=1 \
      -v "$work/bodies:/bodies" -e BENCH_BODY="/bodies/current" -e "ROW_PATH_CASE=$variant"
    if [ "$variant" != normal ]; then
      set -- "$@" -v "$PWD/examples/rails-bench/probe/row_paths.rb:/app/config/initializers/zz_row_path_probe.rb:ro"
    fi
    if [ "$image" = "$paths" ]; then set -- "$@" -e IBIS_TRACE_ROW_PATHS=1; fi
    docker run "$@" "$image" >"$work/log" 2>&1 || { cat "$work/log"; exit 1; }
    test -s "$work/bodies/current"
    if [ "$image" = "$control" ]; then
      mv "$work/bodies/current" "$work/bodies/expected"
    else
      cmp "$work/bodies/current" "$work/bodies/expected"
      case "$variant" in
        normal) expected=/posts/1; hits=1040 ;;
        param) expected=/posts/1-second; hits=0 ;;
        helper) expected=/custom/1; hits=0 ;;
        options) expected=/posts/1/; hits=1040 ;;
      esac
      grep -Fq "href=\"$expected\">Delete</a>" "$work/bodies/current"
      actual=$(grep -c '^Ibis row path hit$' "$work/log" || true)
      test "$actual" -eq "$hits" || { echo "$variant: expected $hits hits, got $actual"; exit 1; }
      echo "$variant: response matched, $actual path hits in 52 renders"
      rm "$work/bodies/current"
    fi
  done
done
