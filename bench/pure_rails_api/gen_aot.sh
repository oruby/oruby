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
for g in activesupport-8.1.4.1 activemodel-8.1.4.1 activerecord-8.1.4.1 actionpack-8.1.4.1 \
	actionview-8.1.4.1 erubi-1.13.1 rack-3.2.8 rack-session-2.1.2 rack-test-2.3.0 rackup-2.3.1 i18n-1.15.2 \
	tzinfo-2.0.6 concurrent-ruby-1.3.8 rails-html-sanitizer-1.7.2 rails-dom-testing-2.3.0 \
	loofah-2.25.3 crass-1.0.8; do
	I="$I$G/$g/lib:"
done
ADD=""
while read -r f; do
	[ -n "$f" ] && ADD="$ADD$G/$f,"
done < aot_add.txt
EVALS=""
[ -f aot_evals.jsonl ] && EVALS="-evals aot_evals.jsonl"
rm -rf railsaot
go run ../../cmd/oruby-compiler -runtime pure -pkg railsaot -outdir railsaot \
	-module github.com/oruby/oruby/bench/pure_rails_api/railsaot -I "$I" -add "$ADD" $EVALS -progress off ruby/app.rb
