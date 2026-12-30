# frozen_string_literal: true

# Ruby 4.1 lib/shellwords.rb without its documentation; see
# lib/oruby/4.1.0/shellwords.rb.
# You can redistribute it and/or modify it under the same terms as Ruby.

module Shellwords
  VERSION = "0.3.0"
  def shellsplit(line)
    words = []
    field = nil
    line.scan(/\G\s*(?>([^\0\s\\\'\"]+)|'([^\0\']*)'|"((?:[^\0\"\\]|\\[^\0])*)"|(\\[^\0]?)|(\S))(\s|\z)?/m) do
      |word, sq, dq, esc, garbage, sep|
      if garbage
        b = $~.begin(0)
        line = $~[0]
        line = "..." + line if b > 0
        raise ArgumentError, "#{garbage == "\0" ? 'Nul character' : 'Unmatched quote'} at #{b}: #{line}"
      end
      unless esc == "\\\n"
        field ||= String.new
        field << (word || sq || (dq && dq.gsub(/\\(?:([$`"\\])|\n)/, '\\1')) || esc.gsub(/\\(.)/, '\\1'))
      end
      if sep && field
        words << field
        field = nil
      end
    end
    words
  end
  alias shellwords shellsplit
  module_function :shellsplit, :shellwords
  class << self
    alias split shellsplit
  end
  def shellescape(str)
    str = str.to_s
    return "''".dup if str.empty?
    raise ArgumentError, "NUL character" if str.index("\0")
    str = str.dup
    str.gsub!(/[^A-Za-z0-9_\-.,:+\/@\n]/, "\\\\\\&")
    str.gsub!(/\n/, "'\n'")
    return str
  end
  module_function :shellescape
  class << self
    alias escape shellescape
  end
  def shelljoin(array)
    array.map { |arg| shellescape(arg) }.join(' ')
  end
  module_function :shelljoin
  class << self
    alias join shelljoin
  end
end
class String
  def shellsplit
    Shellwords.split(self)
  end
  def shellescape
    Shellwords.escape(self)
  end
end
class Array
  def shelljoin
    Shellwords.join(self)
  end
end
