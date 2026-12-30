#!/usr/bin/env ruby
# Writes gem/stdlib/ruby/csv.rb: the csv gem of the Ruby that runs this, in
# one file and without its documentation. Run it with the release oruby
# follows (mise's ruby 4.1): ruby scripts/gen_csv.rb
require "prism"

lib = Gem::Specification.find_by_name("csv").lib_dirs_glob
version = File.read("#{lib}/csv/version.rb")[/VERSION = "(.*?)"/, 1]
out = +<<~RUBY
  # frozen_string_literal: true

  # Ruby #{RUBY_VERSION[/\d+\.\d+/]}'s csv gem (#{version}), its files in one and without their
  # documentation: scripts/gen_csv.rb writes this file.
  # Created by James Edward Gray II on 2005-10-31. Copyright 2005 James Edward
  # Gray II, 2017-2026 the csv authors. You can redistribute it and/or modify
  # it under the terms of Ruby's license or the BSD-2-Clause license:
  # lib/oruby/licenses/csv-LICENSE.txt.

  require "forwardable"
  require "date"
  require "time"
  require "stringio"
  require "English"
  require "strscan"
RUBY
%w[csv/input_record_separator csv/fields_converter csv/row csv/table csv/parser csv/writer csv csv/version
   csv/core_ext/array csv/core_ext/string].each do |name|
  source = File.binread("#{lib}/#{name}.rb").force_encoding("UTF-8")
  result = Prism.parse(source)
  text = source.b
  result.comments.reverse_each do |c|
    text[c.location.start_offset...c.location.end_offset] = ""
  end
  text = text.force_encoding("UTF-8").lines.map { |l| l.rstrip + "\n" }.join
  text.gsub!(/^require(_relative)? .*\n/, "")
  out << "\n" << text.gsub(/\n{3,}/, "\n\n").strip << "\n"
end
raise "the result does not parse" unless Prism.parse(out).success?
File.write(File.expand_path("../gem/stdlib/ruby/csv.rb", __dir__), out)
