#!/usr/bin/env ruby
# Writes gem/stdlib/ruby/mri/*.rb: libraries of the Ruby that runs this which
# oruby has as they are, without their documentation. Run it with the release
# oruby follows (mise's ruby 4.1): ruby scripts/gen_release_libs.rb [NAME ...]
require "prism"

LIBS = %w[abbrev benchmark expect find getoptlong observer ostruct prime shellwords tmpdir tsort weakref]
dir = File.expand_path("../gem/stdlib/ruby/mri", __dir__)
(ARGV.empty? ? LIBS : ARGV).each do |name|
  std = File.join(RbConfig::CONFIG["rubylibdir"], "#{name}.rb")
  from = File.exist?(std) ? "" : " (#{name} #{Gem::Specification.find_by_name(name).version})"
  path = from.empty? ? std : Gem::Specification.find_by_name(name).full_gem_path + "/lib/#{name}.rb"
  source = File.binread(path)
  result = Prism.parse(source)
  raise "#{path} does not parse" unless result.success?
  text = source.dup
  result.comments.reverse_each { |c| text[c.location.start_offset...c.location.end_offset] = "" }
  text = text.force_encoding("UTF-8").lines.map { |l| l.rstrip + "\n" }.join.gsub(/\n{3,}/, "\n\n").strip
  text = "# frozen_string_literal: true\n\n# Ruby #{RUBY_VERSION}'s #{name}.rb#{from} without its documentation:\n" \
         "# scripts/gen_release_libs.rb writes this file.\n#{text}\n"
  text.sub!("# frozen_string_literal: true\n\n", "") unless source.lines.first(5).any? { |l| l =~ /\A#.*frozen.string.literal: *true/ }
  raise "#{name}: the result does not parse" unless Prism.parse(text).success?
  File.write(File.join(dir, "#{name}.rb"), text)
end
