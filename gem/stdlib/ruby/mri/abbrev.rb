# frozen_string_literal: true

# Ruby 4.1.0's abbrev.rb (abbrev 0.1.2) without its documentation:
# scripts/gen_release_libs.rb writes this file.
module Abbrev
  VERSION = "0.1.2"

  def abbrev(words, pattern = nil)
    table = {}
    seen = Hash.new(0)

    if pattern.is_a?(String)
      pattern = /\A#{Regexp.quote(pattern)}/
    end

    words.each do |word|
      next if word.empty?
      word.size.downto(1) { |len|
        abbrev = word[0...len]

        next if pattern && pattern !~ abbrev

        case seen[abbrev] += 1
        when 1
          table[abbrev] = word
        when 2
          table.delete(abbrev)
        else
          break
        end
      }
    end

    words.each do |word|
      next if pattern && pattern !~ word

      table[word] = word
    end

    table
  end

  module_function :abbrev
end

class Array

  def abbrev(pattern = nil)
    Abbrev::abbrev(self, pattern)
  end
end
