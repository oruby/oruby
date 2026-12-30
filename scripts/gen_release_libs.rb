#!/usr/bin/env ruby
# Writes gem/stdlib/ruby/mri/*.rb: libraries of the Ruby that runs this which
# oruby has as they are, without their documentation. Run it with the release
# oruby follows (mise's ruby 4.1): ruby scripts/gen_release_libs.rb [NAME ...]
require "prism"

LIBS = %w[abbrev benchmark expect find getoptlong ipaddr observer ostruct prime shellwords tmpdir tsort weakref]
ROOT = File.expand_path("..", __dir__)
STD = RbConfig::CONFIG["rubylibdir"]

def write(to, source, note, from: note)
  result = Prism.parse(source)
  raise "#{from} does not parse" unless result.success?
  text = source.b
  result.comments.reverse_each { |c| text[c.location.start_offset...c.location.end_offset] = "" }
  text = text.force_encoding("UTF-8").lines.map { |l| l.rstrip + "\n" }.join.gsub(/\n{3,}/, "\n\n").strip
  text = "# frozen_string_literal: true\n\n# Ruby #{RUBY_VERSION}'s #{note} without its documentation:\n" \
         "# scripts/gen_release_libs.rb writes this file.\n#{text}\n"
  text.sub!("# frozen_string_literal: true\n\n", "") unless source.lines.first(5).any? { |l| l =~ /\A#.*frozen.string.literal: *true/ }
  raise "#{to}: the result does not parse" unless Prism.parse(text).success?
  File.write(File.join(ROOT, to), text)
end

(ARGV.empty? ? LIBS : ARGV & LIBS).each do |name|
  std = File.join(STD, "#{name}.rb")
  from = File.exist?(std) ? "" : " (#{name} #{Gem::Specification.find_by_name(name).version})"
  path = from.empty? ? std : Gem::Specification.find_by_name(name).full_gem_path + "/lib/#{name}.rb"
  write("gem/stdlib/ruby/mri/#{name}.rb", File.read(path), "#{name}.rb#{from}")
end

# net/http and openssl's Ruby part, for gem/nethttp. An embedded file has no
# directory: net/http's own parts are put where it requires them.
if ARGV.empty? || ARGV.include?("net")
  http = File.read("#{STD}/net/http.rb").gsub(/^require_relative '(http\/\w+)'$/) do
    part = File.read("#{STD}/net/#{$1}.rb").sub(/\A# frozen_string_literal: true\n/, "")
    part.gsub(/^require_relative .*\n/, "")
  end
  write("gem/nethttp/mri/http.rb", http, "net/http.rb and net/http/*.rb")
  write("gem/nethttp/mri/status.rb", File.read("#{STD}/net/http/status.rb").sub(/^require_relative .*\n/, "require 'net/http'\n"), "net/http/status.rb")
  write("gem/nethttp/mri/protocol.rb", File.read("#{STD}/net/protocol.rb"), "net/protocol.rb")
  write("gem/nethttp/mri/buffering.rb", File.read("#{STD}/openssl/buffering.rb"), "openssl/buffering.rb")
  write("gem/nethttp/mri/ssl.rb", File.read("#{STD}/openssl/ssl.rb").sub(/^require "openssl\/buffering"\n/, ""), "openssl/ssl.rb")
end
