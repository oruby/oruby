#!/bin/sh
# Fetches the specs shipped in the source of the reference Ruby into
# tmp/spec-4.1 (ruby/, mspec/, default.mspec) for scripts/spec_run.rb.
# ruby/spec's master follows them only later: right after a release Ruby
# itself fails some of master's specs, and none of these.
#
#   sh scripts/spec_fetch.sh [TAG]     (default: the installed 4.1's)
set -eu
cd "$(dirname "$0")/.."
tag=${1:-v$("$HOME/.local/share/mise/installs/ruby/4.1/bin/ruby" -e 'print RUBY_VERSION')}
out=tmp/spec-4.1 src=tmp/spec-4.1.src
rm -rf "$src"
git -c advice.detachedHead=false clone -q --depth 1 --filter=blob:none --sparse --branch "$tag" https://github.com/ruby/ruby "$src"
git -C "$src" sparse-checkout set spec/ruby spec/mspec
rm -rf "$out"
mkdir -p "$out"
mv "$src/spec/ruby" "$src/spec/mspec" "$out/"
rm -rf "$src"
# as for MRI, whose Integer limits oruby has
perl -pi -e 's/^(if PlatformGuard\.standard\?)/$1 or PlatformGuard.implementation? :oruby/' "$out/mspec/lib/mspec/helpers/numeric.rb"
cat > "$out/default.mspec" <<'M'
$VERBOSE = false
load File.join(__dir__, "ruby/default.mspec")

class MSpecScript
  set :prefix, File.join(__dir__, "ruby")
  set :flags, []
end
M
echo "$tag" > "$out/TAG"
echo "$out: specs of $tag"
