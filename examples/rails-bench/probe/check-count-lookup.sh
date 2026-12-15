#!/bin/sh
# Run from the repository root after building the MRI and lookup targets.
set -eu
mri=${1:-rails-bench:mri}
lookup=${2:-rails-bench:ibis-html-count-lookup}
mode=${3:-calculation}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -m 777 "$work/bodies"

for variant in normal write clear loaded unsaved reader scope uncached zero current_scope count_records; do
  for runtime in mri lookup; do
    case "$runtime" in
      mri) set -- "$mri" bundle exec ruby --yjit bench.rb ;;
      lookup) set -- "$lookup" ;;
    esac
    docker run --rm --cpus=2 -e 'BENCH_ONLY=posts (html)' -e BENCH_N=1 \
      -e "COUNT_LOOKUP_CASE=$variant" -e "BENCH_BODY=/bodies/$runtime" \
      -v "$work/bodies:/bodies" \
      -v "$PWD/examples/rails-bench/probe/count_lookup.rb:/app/config/initializers/zz_count_lookup.rb:ro" \
      "$@" >"$work/$runtime.log" 2>&1 || { cat "$work/$runtime.log"; exit 1; }
    test -s "$work/bodies/$runtime" || { cat "$work/$runtime.log"; exit 1; }
  done
  cmp "$work/bodies/mri" "$work/bodies/lookup"
  # One correctness request, 50 warm-ups and one timed request.
  case "$variant" in
    normal|unsaved|zero) expected=988 ;;
    write|clear) expected=0 ;;
    loaded|reader|scope|uncached|current_scope|count_records) expected=936 ;;
  esac
  hits=$(grep -c '^Count lookup hit$' "$work/lookup.log" || true)
  if [ "$mode" = size ]; then
    early=$(grep -c '^Size lookup hit$' "$work/lookup.log" || true)
    case "$variant" in
      normal) expected_early=988 ;;
      write|clear) expected_early=0 ;;
      *) expected_early=936 ;;
    esac
    test "$early" -eq "$expected_early" || { echo "$variant expected $expected_early size hits, saw $early"; exit 1; }
    hits=$((hits + early))
  fi
  test "$hits" -eq "$expected" || { echo "$variant expected $expected hits, saw $hits"; exit 1; }
  echo "$variant matched MRI with $hits cache hits"
  rm "$work/bodies/mri" "$work/bodies/lookup"
done
