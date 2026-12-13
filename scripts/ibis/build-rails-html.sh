#!/bin/sh
# Run in the Rails project. The training command receives the executable and
# a path for its deterministic response. Additional arguments go to orubyc.
set -eu
out=${1:?absolute output directory required}
train=${2:?training command required}
shift 2
case "$out" in /*) ;; *) exit 2 ;; esac
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export CGO_ENABLED=0 GOWORK=off
orubyc=${ORUBYC:-$ORUBY_SRC/bin/orubyc}
export ORUBY_EVAL_COMPILER=${ORUBY_EVAL_COMPILER:-$orubyc}
compile() {
    "$orubyc" build --target=ibis -o "$work/project" "$@"
}
link_app() {
    (cd "$work/project" && go build -mod=mod -tags oruby_pure "$@" ./main)
}
compile "$@"
link_app -o "$out/ibis-control"
(cd "$work/project" && go build -mod=mod -tags 'oruby_pure ibis_record_erb' -o "$work/train" ./main)
IBIS_RECORD_ERB_EVALS="$work/views.jsonl" "$train" "$work/train" "$work/expected"
test -s "$work/views.jsonl"
test -s "$work/expected"
rm -rf "$work/project"
compile "$@" --ibis-evals="$work/views.jsonl"
link_app -o "$out/ibis"
IBIS_TRACE_COMPILED_ERB=1 "$train" "$out/ibis" "$work/actual" 2>"$work/trace" || { cat "$work/trace" >&2; exit 1; }
cmp "$work/expected" "$work/actual"
python3 - "$work/views.jsonl" "$work/trace" <<'PY'
import json, sys
from pathlib import Path
captured = {json.loads(line)["file"] for line in Path(sys.argv[1]).read_text().splitlines()}
prefix = "Ibis compiled ERB: "
used = {line[len(prefix):] for line in Path(sys.argv[2]).read_text().splitlines() if line.startswith(prefix)}
if captured != used:
    sys.exit(f"Captured {sorted(captured)}, selected {sorted(used)}")
for template in sorted(used):
    print(prefix + template)
PY
