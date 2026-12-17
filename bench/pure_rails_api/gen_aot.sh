#!/bin/sh
# Generates railsaot/, the AOT-compiled ruby/app.rb with the Rails files it
# requires, for `-tags railsaot` builds of this bench (-aot). The gems are
# the mise MRI 4.0.10 ones main.go loads; railsaot/ is generated (ignored).
# aot_add.txt lists the files (gem-relative) the static resolver does not
# reach (autoloads): those a -aot run still loads from source, from
#   BENCH_TRACE_LOAD=1 ./pure_rails_api -aot -workers 1 -inproc -route ROUTE
# aot_evals.jsonl (generated, ignored) holds the strings Rails evaluates at
# boot (module_eval & co.), compiled in too, recorded from an -aot build:
#   BENCH_RECORD_EVALS=aot_evals.jsonl ./pure_rails_api -aot -workers 1 -inproc
set -e
cd "$(dirname "$0")"
G=${GEMS_DIR:-$HOME/.local/share/mise/installs/ruby/4.0.10/lib/ruby/gems/4.0.0/gems}
if [ ! -f "$G/erubi-1.13.1/lib/erubi.rb" ]; then
	echo "Rails ERB needs erubi-1.13.1 under $G" >&2
	exit 1
fi
I=""
while read -r g; do
	I="$I$G/$g/lib:"
done < gems.txt
ADD=""
while read -r f; do
	[ -n "$f" ] && ADD="$ADD$G/$f,"
done < aot_add.txt
set --
EVALS_FILE=${EVALS_FILE:-aot_evals.jsonl}
if [ -f "$EVALS_FILE" ]; then
	set -- -evals "$EVALS_FILE"
fi
rm -rf railsaot
go run ../../cmd/oruby-compiler -runtime pure -pkg railsaot -outdir railsaot \
	-module github.com/oruby/oruby/bench/pure_rails_api/railsaot -I "$I" -add "$ADD" "$@" -progress off ruby/app.rb

projection_file=$(mktemp .ibis-projections.XXXXXX)
trap 'rm "$projection_file"' EXIT
go run ../../cmd/ibis-projections projections.json > "$projection_file"
mv "$projection_file" ibis_projections.go
trap - EXIT
