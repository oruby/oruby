# frozen_string_literal: true

# Ruby 4.1's csv gem (3.4.0), its files in one and without their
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

class CSV
  module InputRecordSeparator
    class << self
      if RUBY_VERSION >= "3.0.0"
        def value
          "\n"
        end
      else
        def value
          $INPUT_RECORD_SEPARATOR
        end
      end
    end
  end
end

class CSV

  class FieldsConverter
    include Enumerable

    NO_QUOTED_FIELDS = []
    def NO_QUOTED_FIELDS.[](_index)
      false
    end
    NO_QUOTED_FIELDS.freeze

    def initialize(options={})
      @converters = []
      @nil_value = options[:nil_value]
      @empty_value = options[:empty_value]
      @empty_value_is_empty_string = (@empty_value == "")
      @accept_nil = options[:accept_nil]
      @builtin_converters_name = options[:builtin_converters_name]
      @need_static_convert = need_static_convert?
    end

    def add_converter(name=nil, &converter)
      if name.nil?
        if converter.nil?
          message = "converter name or block is required"
          raise ArgumentError, message
        end
        @converters << converter
      else
        combo = builtin_converters[name]
        case combo
        when Array
          combo.each do |sub_name|
            add_converter(sub_name)
          end
        when nil
          message = "unknown converter name: #{name.inspect}"
          if @builtin_converters_name
            message += " (not in CSV::#{@builtin_converters_name})"
          end
          raise ArgumentError, message
        else
          @converters << combo
        end
      end
    end

    def each(&block)
      @converters.each(&block)
    end

    def empty?
      @converters.empty?
    end

    def convert(fields, headers, lineno, quoted_fields=NO_QUOTED_FIELDS)
      return fields unless need_convert?

      fields.collect.with_index do |field, index|
        if field.nil?
          field = @nil_value
        elsif field.is_a?(String) and field.empty?
          field = @empty_value unless @empty_value_is_empty_string
        end
        @converters.each do |converter|
          break if field.nil? and @accept_nil
          if converter.arity == 1
            field = converter[field]
          else
            if headers
              header = headers[index]
            else
              header = nil
            end
            quoted = quoted_fields[index]
            field = converter[field, FieldInfo.new(index, lineno, header, quoted)]
          end
          break unless field.is_a?(String)
        end
        field
      end
    end

    private
    def need_static_convert?
      not (@nil_value.nil? and @empty_value_is_empty_string)
    end

    def need_convert?
      @need_static_convert or
        (not @converters.empty?)
    end

    def builtin_converters
      @builtin_converters ||= begin
        if @builtin_converters_name
          ::CSV.const_get(@builtin_converters_name)
        else
          {}
        end
      end
    end
  end
end

class CSV

  class Row

    def initialize(headers, fields, header_row = false)
      @header_row = header_row
      headers.each { |h| h.freeze if h.is_a? String }

      @row = if headers.size >= fields.size
        headers.zip(fields)
      else
        fields.zip(headers).each(&:reverse!)
      end
    end

    attr_reader :row
    protected   :row

    extend Forwardable
    def_delegators :@row, :empty?, :length, :size

    def initialize_copy(other)
      super_return_value = super
      @row = @row.collect(&:dup)
      super_return_value
    end

    def header_row?
      @header_row
    end

    def field_row?
      not header_row?
    end

    def headers
      @row.map(&:first)
    end

    def field(header_or_index, minimum_index = 0)

      finder = (header_or_index.is_a?(Integer) || header_or_index.is_a?(Range)) ? :[] : :assoc
      pair   = (@row[minimum_index..-1] || []).public_send(finder, header_or_index)

      if pair.nil?
        nil
      else
        header_or_index.is_a?(Range) ? pair.map(&:last) : pair.last
      end
    end
    alias_method :[], :field

    def fetch(header, *varargs)
      raise ArgumentError, "Too many arguments" if varargs.length > 1
      pair = @row.assoc(header)
      if pair
        pair.last
      else
        if block_given?
          yield header
        elsif varargs.empty?
          raise KeyError, "key not found: #{header}"
        else
          varargs.first
        end
      end
    end

    def has_key?(header)
      !!@row.assoc(header)
    end
    alias_method :include?, :has_key?
    alias_method :key?,     :has_key?
    alias_method :member?,  :has_key?
    alias_method :header?,  :has_key?

    def []=(*args)
      value = args.pop

      if args.first.is_a? Integer
        if @row[args.first].nil?
          @row[args.first] = [nil, value]
          @row.map! { |pair| pair.nil? ? [nil, nil] : pair }
        else
          @row[args.first][1] = value
        end
      else
        index = index(*args)
        if index.nil?
          self << [args.first, value]
        else
          @row[index][1] = value
        end
      end
    end

    def <<(arg)
      if arg.is_a?(Array) and arg.size == 2
        @row << arg
      elsif arg.is_a?(Hash)
        arg.each { |pair| @row << pair }
      else
        @row << [nil, arg]
      end

      self
    end

    def push(*args)
      args.each { |arg| self << arg }

      self
    end

    def delete(header_or_index, minimum_index = 0)
      if header_or_index.is_a? Integer
        @row.delete_at(header_or_index)
      else
        i = index(header_or_index, minimum_index)
        if i
          @row.delete_at(i)
        else
          nil
        end
      end
    end

    def delete_if(&block)
      return enum_for(__method__) { size } unless block_given?

      @row.delete_if(&block)

      self
    end

    def fields(*headers_and_or_indices)
      if headers_and_or_indices.empty?
        @row.map(&:last)
      else
        all = []
        headers_and_or_indices.each do |h_or_i|
          if h_or_i.is_a? Range
            index_begin = h_or_i.begin.is_a?(Integer) ? h_or_i.begin :
                                                        index(h_or_i.begin)
            index_end   = h_or_i.end.is_a?(Integer)   ? h_or_i.end :
                                                        index(h_or_i.end)
            new_range   = h_or_i.exclude_end? ? (index_begin...index_end) :
                                                (index_begin..index_end)
            all.concat(fields.values_at(new_range))
          else
            all << field(*Array(h_or_i))
          end
        end
        return all
      end
    end
    alias_method :values_at, :fields

    def index(header, minimum_index = 0)

      index = (headers[minimum_index..-1] || []).index(header)

      index.nil? ? nil : index + minimum_index
    end

    def field?(data)
      fields.include? data
    end

    include Enumerable

    def each(&block)
      return enum_for(__method__) { size } unless block_given?

      @row.each(&block)

      self
    end

    alias_method :each_pair, :each

    def ==(other)
      return @row == other.row if other.is_a? CSV::Row
      @row == other
    end

    def to_h
      hash = {}

      if block_given?
        each do |key, _value|
          result = yield(key, self[key])
          result_array = Array.try_convert(result)
          raise TypeError, "wrong element type #{result.class} (expected array)" if result_array.nil?
          raise ArgumentError, "wrong array length (expected 2, was #{result_array.size})" unless result_array.size == 2

          key, value = result_array
          next if hash.key?(key)

          key.freeze if key.is_a?(String) && !key.frozen?
          hash[key] = value
        end
      else
        each do |key, _value|
          hash[key] = self[key] unless hash.key?(key)
        end
      end

      hash
    end
    alias_method :to_hash, :to_h

    def deconstruct_keys(keys)
      if keys.nil?
        to_h
      else
        keys.to_h { |key| [key, self[key]] }
      end
    end

    alias_method :to_ary, :to_a

    def deconstruct
      fields
    end

    def to_csv(**options)
      fields.to_csv(**options)
    end
    alias_method :to_s, :to_csv

    def dig(index_or_header, *indexes)
      value = field(index_or_header)
      if value.nil?
        nil
      elsif indexes.empty?
        value
      else
        unless value.respond_to?(:dig)
          raise TypeError, "#{value.class} does not have \#dig method"
        end
        value.dig(*indexes)
      end
    end

    def inspect
      str = ["#<", self.class.to_s]
      each do |header, field|
        str << " " << (header.is_a?(Symbol) ? header.to_s : header.inspect) <<
               ":" << field.inspect
      end
      str << ">"
      begin
        str.join('')
      rescue
        str.map do |s|
          e = Encoding::Converter.asciicompat_encoding(s.encoding)
          e ? s.encode(e) : s.force_encoding("ASCII-8BIT")
        end.join('')
      end
    end
  end
end

class CSV

  class Table

    def initialize(array_of_rows, headers: nil)
      @table = array_of_rows
      @headers = headers
      unless @headers
        if @table.empty?
          @headers = []
        else
          @headers = @table.first.headers
        end
      end

      @mode  = :col_or_row
    end

    attr_reader :mode

    attr_reader :table
    protected   :table

    extend Forwardable
    def_delegators :@table, :empty?, :length, :size

    def by_col
      self.class.new(@table.dup).by_col!
    end

    def by_col!
      @mode = :col

      self
    end

    def by_col_or_row
      self.class.new(@table.dup).by_col_or_row!
    end

    def by_col_or_row!
      @mode = :col_or_row

      self
    end

    def by_row
      self.class.new(@table.dup).by_row!
    end

    def by_row!
      @mode = :row

      self
    end

    def headers
      if @table.empty?
        @headers.dup
      else
        @table.first.headers
      end
    end

    def [](index_or_header)
      if @mode == :row or
         (@mode == :col_or_row and (index_or_header.is_a?(Integer) or index_or_header.is_a?(Range)))
        @table[index_or_header]
      else
        @table.map { |row| row[index_or_header] }
      end
    end

    def []=(index_or_header, value)
      if @mode == :row or
         (@mode == :col_or_row and index_or_header.is_a? Integer)
        if value.is_a? Array
          @table[index_or_header] = Row.new(headers, value)
        else
          @table[index_or_header] = value
        end
      else
        unless index_or_header.is_a? Integer
          index = @headers.index(index_or_header) || @headers.size
          @headers[index] = index_or_header
        end
        if value.is_a? Array
          @table.each_with_index do |row, i|
            if row.header_row?
              row[index_or_header] = index_or_header
            else
              row[index_or_header] = value[i]
            end
          end
        else
          @table.each do |row|
            if row.header_row?
              row[index_or_header] = index_or_header
            else
              row[index_or_header] = value
            end
          end
        end
      end
    end

    def values_at(*indices_or_headers)
      if @mode == :row or
         ( @mode == :col_or_row and indices_or_headers.all? do |index|
                                      index.is_a?(Integer)         or
                                      ( index.is_a?(Range)         and
                                        index.first.is_a?(Integer) and
                                        index.last.is_a?(Integer) )
                                    end )
        @table.values_at(*indices_or_headers)
      else
        @table.map { |row| row.values_at(*indices_or_headers) }
      end
    end

    def <<(row_or_array)
      if row_or_array.is_a? Array
        @table << Row.new(headers, row_or_array)
      else
        @table << row_or_array
      end

      self
    end

    def push(*rows)
      rows.each { |row| self << row }

      self
    end

    def delete(*indexes_or_headers)
      if indexes_or_headers.empty?
        raise ArgumentError, "wrong number of arguments (given 0, expected 1+)"
      end
      deleted_values = indexes_or_headers.map do |index_or_header|
        if @mode == :row or
            (@mode == :col_or_row and index_or_header.is_a? Integer)
          @table.delete_at(index_or_header)
        else
          if index_or_header.is_a? Integer
            @headers.delete_at(index_or_header)
          else
            @headers.delete(index_or_header)
          end
          @table.map do |row|
            _header, value = row.delete(index_or_header)
            value
          end
        end
      end
      if indexes_or_headers.size == 1
        deleted_values[0]
      else
        deleted_values
      end
    end

    def delete_if(&block)
      return enum_for(__method__) { @mode == :row or @mode == :col_or_row ? size : headers.size } unless block_given?

      if @mode == :row or @mode == :col_or_row
        @table.delete_if(&block)
      else
        headers.each do |header|
          delete(header) if yield([header, self[header]])
        end
      end

      self
    end

    include Enumerable

    def each(&block)
      return enum_for(__method__) { @mode == :col ? headers.size : size } unless block_given?

      if @mode == :col
        headers.each.with_index do |header, i|
          yield([header, @table.map {|row| row[header, i]}])
        end
      else
        @table.each(&block)
      end

      self
    end

    def ==(other)
      return @table == other.table if other.is_a? CSV::Table
      @table == other
    end

    def to_a
      array = [headers]
      @table.each do |row|
        array.push(row.fields) unless row.header_row?
      end

      array
    end

    def to_csv(write_headers: true, limit: nil, **options)
      headers = options[:headers]
      case headers
      when Array, String

      else

        headers = self.headers
      end
      rows = []
      limit ||= @table.size
      limit = @table.size + 1 + limit if limit < 0
      limit = 0 if limit < 0
      @table.first(limit).each do |row|
        rows << row.fields unless row.header_row?
      end

      encoding = options[:encoding]
      unless encoding
        if write_headers
          first_fields = headers.is_a?(String) ? [headers] : headers
        else
          first_fields = rows.first || []
        end
        first_string = first_fields.find {|field| field.is_a?(String)}
        if first_string and !first_string.encoding.ascii_compatible?

          encoding = first_string.encoding
        else

          encoding = Encoding::US_ASCII
        end
      end
      output = StringIO.new

      output.set_encoding(encoding)
      options = options.merge(headers: headers, write_headers: write_headers)
      generator = CSV.new(output, **options)
      rows.each do |fields|
        generator << fields
      end
      csv = output.string
      if !options[:encoding] and
          csv.encoding == Encoding::US_ASCII and
          !csv.ascii_only?

        csv.force_encoding(Encoding::ASCII_8BIT)
      end
      csv
    end
    alias_method :to_s, :to_csv

    def dig(index_or_header, *index_or_headers)
      value = self[index_or_header]
      if value.nil?
        nil
      elsif index_or_headers.empty?
        value
      else
        unless value.respond_to?(:dig)
          raise TypeError, "#{value.class} does not have \#dig method"
        end
        value.dig(*index_or_headers)
      end
    end

    def inspect
      row_count = 1 + @table.count {|row| not row.header_row?}
      inspected = +"#<#{self.class} mode:#{@mode} row_count:#{row_count}>"
      summary = to_csv(limit: 5)
      inspected << "\n" << summary if summary.encoding.ascii_compatible?
      inspected
    end
  end
end

class CSV

  class Parser

    class << self
      ARGF_OBJECT_ID = ARGF.object_id

      def eof?(input)

        input.object_id != ARGF_OBJECT_ID and
          input.respond_to?(:eof?) and
          input.eof?
      end
    end

    class InvalidEncoding < StandardError

      attr_reader :encoding_error
      def initialize(encoding_error=nil)
        @encoding_error = encoding_error
        super()
      end
    end

    class UnexpectedError < StandardError
    end

    class Scanner < StringScanner
      alias_method :scan_all, :scan

      def initialize(*args)
        super
        @keeps = []
      end

      def each_line(row_separator)
        position = pos

        rest = string.byteslice(position, string.bytesize - position)
        rest.each_line(row_separator) do |line|
          position += line.bytesize
          self.pos = position
          yield(line)
        end
      end

      def keep_start
        @keeps.push(pos)
      end

      def keep_end
        start = @keeps.pop
        string.byteslice(start, pos - start)
      end

      def keep_back
        self.pos = @keeps.pop
      end

      def keep_drop
        @keeps.pop
      end
    end

    class InputsScanner
      def initialize(inputs, encoding, row_separator, chunk_size: 8192)
        @inputs = inputs.dup
        @encoding = encoding
        @row_separator = row_separator
        @chunk_size = chunk_size
        @last_scanner = @inputs.empty?
        @keeps = []
        @need_chunk = false
        @scanner = nil
        read_chunk
      end

      def each_line(row_separator)
        return enum_for(__method__, row_separator) unless block_given?
        buffer = nil
        input = @scanner.rest
        position = @scanner.pos
        offset = 0
        n_row_separator_chars = row_separator.size

        while true
          input.each_line(row_separator) do |line|
            if buffer
              if n_row_separator_chars == 2 and
                buffer.end_with?(row_separator[0]) and
                line.start_with?(row_separator[1])
                buffer << line[0]
                line = line[1..-1]
                position += buffer.bytesize + offset
                @scanner.pos = position
                offset = 0
                yield(buffer)
                buffer = nil
                next if line.empty?
              else
                buffer << line
                line = buffer
                buffer = nil
              end
            end
            position += line.bytesize + offset
            @scanner.pos = position
            offset = 0
            if line.end_with?(row_separator)
              yield(line)
            else
              buffer = line
            end
          end
          break unless read_needed_chunk
          input = @scanner.rest
          position = @scanner.pos
          offset = -buffer.bytesize if buffer
        end
        yield(buffer) if buffer
      end

      def scan(pattern)

        value = @scanner.scan(pattern)

        return value if @last_scanner

        if value
          read_chunk if @scanner.eos?
        elsif @need_chunk and @scanner.eos? and read_needed_chunk
          value = scan(pattern)
        end

        value
      end

      def scan_all(pattern)

        value = @scanner.scan(pattern)

        return value if @last_scanner

        if value.nil?

          if @need_chunk and @scanner.eos? and read_needed_chunk
            return scan_all(pattern)
          else
            return nil
          end
        end
        while @scanner.eos? and read_chunk and (sub_value = @scanner.scan(pattern))

          value << sub_value
        end

        value
      end

      def eos?
        @last_scanner and @scanner.eos?
      end

      def keep_start

        adjust_last_keep
        @keeps.push([@scanner, @scanner.pos, nil])

      end

      def keep_end

        scanner, start, buffer = @keeps.pop
        if scanner == @scanner
          keep = @scanner.string.byteslice(start, @scanner.pos - start)
        else
          keep = @scanner.string.byteslice(0, @scanner.pos)
        end
        if buffer
          buffer << keep
          keep = buffer
        end

        keep
      end

      def keep_back

        scanner, start, buffer = @keeps.pop
        if buffer

          string = @scanner.string
          if scanner == @scanner
            keep = string.byteslice(start..-1)
          else
            keep = string
          end
          if keep and not keep.empty?
            @inputs.unshift(StringIO.new(keep))
            @last_scanner = false
          end
          @scanner = StringScanner.new(buffer)
        else
          if @scanner != scanner
            message = "scanners are different but no buffer: "
            message += "#{@scanner.inspect}(#{@scanner.object_id}): "
            message += "#{scanner.inspect}(#{scanner.object_id})"
            raise UnexpectedError, message
          end

          @scanner.pos = start
        end
        read_chunk if @scanner.eos?
      end

      def keep_drop
        scanner, start, buffer = @keeps.pop

        return unless buffer

        last_keep = @keeps.last

        return unless last_keep

        if last_keep[2]
          last_keep[2] << buffer
        else
          last_keep[2] = buffer
        end

        last_keep[0] = scanner
        last_keep[1] = start

      end

      def rest
        @scanner.rest
      end

      def check(pattern)
        @scanner.check(pattern)
      end

      private
      def trace(*args)
        pp([*args, @scanner, @scanner&.string, @scanner&.pos, @keeps])
      end

      def adjust_last_keep

        keep = @keeps.last

        return if keep.nil?

        scanner, start, buffer = keep
        string = @scanner.string
        if @scanner != scanner
          start = 0
        end
        if start == 0 and @scanner.eos?
          keep_data = string
        else
          keep_data = string.byteslice(start, @scanner.pos - start)
        end
        if keep_data
          if buffer
            buffer << keep_data
          else
            keep[2] = keep_data.dup
          end
        end

        keep[0] = @scanner
        keep[1] = @scanner.pos

      end

      def read_chunk
        return false if @last_scanner

        adjust_last_keep

        input = @inputs.first
        if input.is_a?(InvalidEncoding)
          use_empty_chunk
          return true
        end
        if input.is_a?(EncodingError)

          @inputs.shift
          skip_invalid_line("", input)
          return true
        end

        @need_chunk = false
        if input.is_a?(StringIO)
          string = input.read
          if string.valid_encoding?

            @scanner = StringScanner.new(string)
            @inputs.shift
            @last_scanner = @inputs.empty?
            return true
          end

          input = @inputs[0] = UnoptimizedStringIO.new(string)
        end

        begin
          chunk = input.gets(@row_separator, @chunk_size)
        rescue Encoding::InvalidByteSequenceError,
               Encoding::UndefinedConversionError => error

          skip_invalid_line("", error)
          return true
        end
        if chunk
          if chunk.valid_encoding?

            @scanner = StringScanner.new(chunk)
            if Parser.eof?(input)
              @inputs.shift
              @last_scanner = @inputs.empty?
            end
          else

            n_bytes = row_separator_rest_bytesize(@scanner&.string, chunk)
            if n_bytes.zero?
              skip_invalid_line(chunk)
            else

              remaining_chunk = chunk.byteslice(n_bytes..-1)
              @inputs.unshift(StringIO.new(remaining_chunk))
              @last_scanner = false
              @scanner = StringScanner.new(chunk.byteslice(0, n_bytes))
            end
          end
          true
        else

          @scanner = StringScanner.new("".encode(@encoding))
          @inputs.shift
          @last_scanner = @inputs.empty?
          if @last_scanner
            false
          else
            read_chunk
          end
        end
      end

      def read_needed_chunk
        if @inputs.first.is_a?(InvalidEncoding)
          invalid_encoding = @inputs.shift
          @last_scanner = @inputs.empty?
          @keeps.clear

          read_chunk
          raise invalid_encoding
        end
        read_chunk
      end

      def use_empty_chunk
        @scanner = StringScanner.new("".encode(@encoding))
        @need_chunk = true
      end

      def skip_invalid_line(chunk, encoding_error=nil)
        skip_line(chunk)
        @inputs.unshift(InvalidEncoding.new(encoding_error))
        use_empty_chunk
      end

      def row_separator_rest_bytesize(previous_chunk, chunk)
        return 0 if previous_chunk.nil?

        1.upto(@row_separator.size - 1) do |i|
          next unless previous_chunk.end_with?(@row_separator[0, i])
          rest = @row_separator[i..-1]
          return rest.bytesize if chunk.start_with?(rest)
        end
        0
      end

      def skip_line(chunk)
        until chunk.b.end_with?(@row_separator.b)
          input = @inputs.first
          return if input.nil?
          if input.is_a?(EncodingError)

            @inputs.shift
            chunk = ""
            next
          end
          begin
            next_chunk = input.gets(@row_separator, @chunk_size)
          rescue Encoding::InvalidByteSequenceError,
                 Encoding::UndefinedConversionError

            chunk = ""
            next
          end
          if next_chunk.nil?
            @inputs.shift
            next
          end
          @inputs.shift if Parser.eof?(input)
          n_bytes = row_separator_rest_bytesize(chunk, next_chunk)
          unless n_bytes.zero?
            remaining_chunk = next_chunk.byteslice(n_bytes..-1)
            unless remaining_chunk.empty?
              @inputs.unshift(StringIO.new(remaining_chunk))
            end
            return
          end
          chunk = next_chunk
        end
      end
    end

    def initialize(input, options)
      @input = input
      @options = options
      @samples = []

      prepare
    end

    def column_separator
      @column_separator
    end

    def row_separator
      @row_separator
    end

    def quote_character
      @quote_character
    end

    def field_size_limit
      @max_field_size&.succ
    end

    def max_field_size
      @max_field_size
    end

    def skip_lines
      @skip_lines
    end

    def unconverted_fields?
      @unconverted_fields
    end

    def headers
      @headers
    end

    def header_row?
      @use_headers and @headers.nil?
    end

    def return_headers?
      @return_headers
    end

    def skip_blanks?
      @skip_blanks
    end

    def liberal_parsing?
      @liberal_parsing
    end

    def lineno
      @lineno
    end

    def line
      last_line
    end

    def parse(&block)
      return to_enum(__method__) unless block_given?

      if @invalid_header_row

        @use_headers = false
        @invalid_header_row = false
      end

      if @return_headers and @headers and @raw_headers
        headers = Row.new(@headers, @raw_headers, true)
        if @unconverted_fields
          headers = add_unconverted_fields(headers, [])
        end
        @raw_headers = nil
        yield headers
      end

      begin
        @scanner ||= build_scanner
        __send__(@parse_method, &block)
      rescue InvalidEncoding => error

        @lineno += 1
        @last_line = String.new(encoding: @encoding)
        raise build_invalid_encoding_error(error.encoding_error)
      rescue UnexpectedError => error
        if @scanner
          ignore_broken_line
          lineno = @lineno
        else
          lineno = @lineno + 1
        end
        message = "This should not be happen: #{error.message}: "
        message += "Please report this to https://github.com/ruby/csv/issues"
        raise MalformedCSVError.new(message, lineno)
      end
    rescue MalformedCSVError
      @invalid_header_row = true if header_row?
      raise
    end

    def eof?
      return false if @scanner.nil?
      @scanner.eos?
    end

    def use_headers?
      @use_headers
    end

    private

    def prepare
      prepare_variable
      prepare_quote_character
      prepare_backslash
      prepare_skip_lines
      prepare_strip
      prepare_separators
      validate_strip_and_col_sep_options
      prepare_quoted
      prepare_unquoted
      prepare_line
      prepare_header
      prepare_parser
    end

    def prepare_variable
      @encoding = @options[:encoding]
      liberal_parsing = @options[:liberal_parsing]
      if liberal_parsing
        @liberal_parsing = true
        if liberal_parsing.is_a?(Hash)
          @double_quote_outside_quote =
            liberal_parsing[:double_quote_outside_quote]
          @backslash_quote = liberal_parsing[:backslash_quote]
        else
          @double_quote_outside_quote = false
          @backslash_quote = false
        end
      else
        @liberal_parsing = false
        @backslash_quote = false
      end
      @unconverted_fields = @options[:unconverted_fields]
      @max_field_size = @options[:max_field_size]
      @skip_blanks = @options[:skip_blanks]
      @fields_converter = @options[:fields_converter]
      @header_fields_converter = @options[:header_fields_converter]
    end

    def prepare_quote_character
      @quote_character = @options[:quote_character]
      if @quote_character.nil?
        @escaped_quote_character = nil
        @escaped_quote = nil
      else
        @quote_character = @quote_character.to_s.encode(@encoding)
        if @quote_character.length != 1
          message = ":quote_char has to be nil or a single character String"
          raise ArgumentError, message
        end
        @escaped_quote_character = Regexp.escape(@quote_character)
        @escaped_quote = Regexp.new(@escaped_quote_character)
      end
    end

    def prepare_backslash
      return unless @backslash_quote

      @backslash_character = "\\".encode(@encoding)

      @escaped_backslash_character = Regexp.escape(@backslash_character)
      @escaped_backslash = Regexp.new(@escaped_backslash_character)
      if @quote_character.nil?
        @backslash_quote_character = nil
      else
        @backslash_quote_character =
          @backslash_character + @escaped_quote_character
      end
    end

    def prepare_skip_lines
      skip_lines = @options[:skip_lines]
      case skip_lines
      when String
        @skip_lines = skip_lines.encode(@encoding)
      when Regexp, nil
        @skip_lines = skip_lines
      else
        unless skip_lines.respond_to?(:match)
          message =
            ":skip_lines has to respond to \#match: #{skip_lines.inspect}"
          raise ArgumentError, message
        end
        @skip_lines = skip_lines
      end
    end

    def prepare_strip
      @strip = @options[:strip]
      @escaped_strip = nil
      @strip_value = nil
      @lstrip_value = nil
      @rstrip_value = nil
      if @strip.is_a?(String)
        case @strip.length
        when 0
          raise ArgumentError, ":strip must not be an empty String"
        when 1

        else
          raise ArgumentError, ":strip doesn't support 2 or more characters yet"
        end
        @strip = @strip.encode(@encoding)
        @escaped_strip = Regexp.escape(@strip)
        @lstrip_value = Regexp.new("\\A".encode(@encoding) +
                                   @escaped_strip +
                                   "+".encode(@encoding))
        if @quote_character
          @strip_value = Regexp.new(@escaped_strip +
                                    "+".encode(@encoding))
          @rstrip_value = Regexp.new(@escaped_strip +
                                     "+\\z".encode(@encoding))
        end
      elsif @strip
        strip_values = " \t\f\v"
        @escaped_strip = strip_values.encode(@encoding)
        if @quote_character
          @strip_value = Regexp.new("[#{strip_values}]+".encode(@encoding))
          @rstrip_value = Regexp.new("[#{strip_values}]+\\z".encode(@encoding))
        end
      end
    end

    begin
      StringScanner.new("x").scan("x")
    rescue TypeError
      STRING_SCANNER_SCAN_ACCEPT_STRING = false
    else
      STRING_SCANNER_SCAN_ACCEPT_STRING = true
    end

    def prepare_separators
      column_separator = @options[:column_separator]
      @column_separator = column_separator.to_s.encode(@encoding)
      if @column_separator.size < 1
        message = ":col_sep must be 1 or more characters: "
        message += column_separator.inspect
        raise ArgumentError, message
      end
      row_separator = @options[:row_separator]
      @row_separator =
        resolve_row_separator(row_separator).encode(@encoding)
      if @row_separator.empty?
        message = ":row_sep must be 1 or more characters: "
        message += row_separator.inspect
        raise ArgumentError, message
      end

      @escaped_column_separator = Regexp.escape(@column_separator)
      @escaped_first_column_separator = Regexp.escape(@column_separator[0])
      if @column_separator.size > 1
        @column_end = Regexp.new(@escaped_column_separator)
        @column_ends = @column_separator.each_char.collect do |char|
          Regexp.new(Regexp.escape(char))
        end
      else
        if STRING_SCANNER_SCAN_ACCEPT_STRING
          @column_end = @column_separator
        else
          @column_end = Regexp.new(@escaped_column_separator)
        end
        @column_ends = nil
      end

      escaped_row_separator = Regexp.escape(@row_separator)
      @row_end = Regexp.new(escaped_row_separator)
      if @row_separator.size > 1
        @row_ends = @row_separator.each_char.collect do |char|
          Regexp.new(Regexp.escape(char))
        end
      else
        @row_ends = nil
      end
      escaped_row_separator_head = Regexp.escape(@row_separator[0])
      @row_separator_head = Regexp.new(escaped_row_separator_head)
      @not_row_separator_head =
        Regexp.new("[^".encode(@encoding) +
                   escaped_row_separator_head +
                   "]+".encode(@encoding))

      @cr = "\r".encode(@encoding)
      @lf = "\n".encode(@encoding)
      @line_end = Regexp.new("\r\n|\n|\r".encode(@encoding))
      @not_line_end = Regexp.new("[^\r\n]+".encode(@encoding))
    end

    def validate_strip_and_col_sep_options
      return unless @strip

      if @strip.is_a?(String)
        if @column_separator.start_with?(@strip) || @column_separator.end_with?(@strip)
          raise ArgumentError,
                "The provided strip (#{@escaped_strip}) and " \
                "col_sep (#{@escaped_column_separator}) options are incompatible."
        end
      else
        if Regexp.new("\\A[#{@escaped_strip}]|[#{@escaped_strip}]\\z").match?(@column_separator)
          raise ArgumentError,
                "The provided strip (true) and " \
                "col_sep (#{@escaped_column_separator}) options are incompatible."
        end
      end
    end

    def prepare_quoted
      if @quote_character
        @quotes = Regexp.new(@escaped_quote_character +
                             "+".encode(@encoding))
        no_quoted_values = @escaped_quote_character.dup
        if @backslash_quote
          no_quoted_values << @escaped_backslash_character
        end
        @quoted_value = Regexp.new("[^".encode(@encoding) +
                                   no_quoted_values +
                                   "]+".encode(@encoding))
      end
      if @escaped_strip
        strip_pattern = "[".encode(@encoding) +
                        @escaped_strip +
                        "]*".encode(@encoding)
        @split_column_separator = Regexp.new(strip_pattern +
                                             @escaped_column_separator +
                                             strip_pattern)
      else
        if @column_separator == " ".encode(@encoding)
          @split_column_separator = Regexp.new(@escaped_column_separator)
        else
          @split_column_separator = @column_separator
        end
      end
    end

    def prepare_unquoted
      return if @quote_character.nil?

      no_unquoted_characters = @row_separator.chars
      no_unquoted_characters << @column_separator[0]
      unless @liberal_parsing
        no_unquoted_characters << @quote_character
      end
      no_unquoted_characters.uniq!
      escaped_no_unquoted_characters =
        no_unquoted_characters.collect do |character|
          Regexp.escape(character).encode(@encoding)
        end
      @unquoted_value = Regexp.new("[^".encode(@encoding) +
                                   escaped_no_unquoted_characters.join +
                                   "]+".encode(@encoding))

      separator_characters = []
      if @column_separator.size > 1
        separator_characters << @column_separator[0]
      end
      if @row_separator.size > 1
        separator_characters.concat(@row_separator.chars)
      end
      separator_characters.delete(@cr)
      separator_characters.delete(@lf)
      separator_characters.delete(@quote_character)
      separator_characters.uniq!
      if separator_characters.empty?
        @unquoted_separator_character = nil
      else
        escaped_separator_characters = separator_characters.collect do |character|
          Regexp.escape(character).encode(@encoding)
        end
        @unquoted_separator_character =
          Regexp.new("[".encode(@encoding) +
                     escaped_separator_characters.join +
                     "]".encode(@encoding))
      end
    end

    def resolve_row_separator(separator)
      if separator == :auto
        cr = "\r".encode(@encoding)
        lf = "\n".encode(@encoding)
        if @input.is_a?(StringIO)
          pos = @input.pos
          sample = @input.read
          separator = detect_unquoted_row_separator(sample, cr, lf) ||
                      detect_row_separator(sample, cr, lf)
          @input.seek(pos)
        elsif @input.respond_to?(:gets)
          if @input.is_a?(File)
            chunk_size = 32 * 1024
          else
            chunk_size = 1024
          end
          begin
            while separator == :auto

              sample = read_sample(chunk_size, cr, lf)
              break if sample.nil?

              first_sample = @samples.none?(String)
              @samples << sample
              if first_sample
                separator = detect_unquoted_row_separator(sample, cr, lf) ||
                            detect_row_separator(sample, cr, lf)
              else
                separator = detect_row_separator(sample, cr, lf)
              end
            end
          rescue IOError

          end
        end
        separator = InputRecordSeparator.value if separator == :auto
      end
      separator.to_s.encode(@encoding)
    end

    def read_sample(chunk_size, cr, lf)
      if @input.is_a?(File)
        begin
          pos = @input.pos
        rescue SystemCallError

          pos = nil
        end
      end
      if pos
        begin
          sample = @input.gets(nil, chunk_size)

          if sample&.end_with?(cr)
            sample << (@input.gets(nil, 1) || "")
          end
          return sample
        rescue Encoding::InvalidByteSequenceError,
               Encoding::UndefinedConversionError

          @input.seek(pos)
        end
      end
      read_sample_line_by_line(chunk_size, cr, lf)
    end

    def read_sample_line_by_line(chunk_size, cr, lf)
      if @input.respond_to?(:internal_encoding) and @input.internal_encoding

        separator = nil
      else

        separator = lf
      end
      in_quote = false
      after_cr = false
      sample = nil
      loop do
        if sample

          break if sample.bytesize >= chunk_size and not sample.end_with?(cr)
          limit = [chunk_size - sample.bytesize, 1].max
        else
          limit = chunk_size
        end
        begin
          if separator
            line = @input.gets(separator, limit)
          else

            line = @input.gets(nil, 1)
          end
        rescue Encoding::InvalidByteSequenceError,
               Encoding::UndefinedConversionError => error
          @samples << sample if sample
          @samples << error
          sample = nil

          in_quote = false
          after_cr = false
          next
        end
        break if line.nil?
        if separator.nil?

          if after_cr
            if line == lf
              separator = lf
            else
              separator = cr
            end
          elsif line == @quote_character
            in_quote = !in_quote
          elsif not in_quote
            if line == lf
              separator = lf
            elsif line == cr
              after_cr = true
            end
          end
        end
        if sample
          sample << line
        else
          sample = line
        end
      end
      sample
    end

    def detect_unquoted_row_separator(sample, cr, lf)
      return nil if @quote_character.nil?
      lf_index = sample.index(lf)
      return nil if lf_index and !sample[0, lf_index].include?(@quote_character)
      offset = 0
      while (quote_index = sample.index(@quote_character, offset))
        separator = detect_row_separator(sample[offset...quote_index], cr, lf)
        return separator unless separator == :auto
        if quote_at_field_start?(sample, quote_index)
          offset = find_quoted_field_end(sample, quote_index + 1)
          return nil if offset.nil?
        else

          offset = quote_index + 1
        end
      end
      detect_row_separator(sample[offset..-1], cr, lf)
    end

    def quote_at_field_start?(sample, quote_index)
      return true if quote_index.zero?
      separator_size = @column_separator.size
      return false if quote_index < separator_size
      sample[quote_index - separator_size, separator_size] == @column_separator
    end

    def find_quoted_field_end(sample, offset)
      loop do
        quote_index = sample.index(@quote_character, offset)
        return nil if quote_index.nil?

        return quote_index + 1 if sample[quote_index + 1] != @quote_character
        offset = quote_index + 2
      end
    end

    def detect_row_separator(sample, cr, lf)
      lf_index = sample.index(lf)
      if lf_index
        cr_index = sample[0, lf_index].index(cr)
      else
        cr_index = sample.index(cr)
      end
      if cr_index and lf_index
        if cr_index + 1 == lf_index
          cr + lf
        elsif cr_index < lf_index
          cr
        else
          lf
        end
      elsif cr_index
        cr
      elsif lf_index
        lf
      else
        :auto
      end
    end

    def prepare_line
      @lineno = 0
      @last_line = nil
      @scanner = nil
    end

    def last_line
      if @scanner
        @last_line ||= @scanner.keep_end
      else
        @last_line
      end
    end

    def prepare_header
      @return_headers = @options[:return_headers]
      @invalid_header_row = false

      headers = @options[:headers]
      case headers
      when Array
        @raw_headers = headers
        quoted_fields = FieldsConverter::NO_QUOTED_FIELDS
        @use_headers = true
      when String
        @raw_headers, quoted_fields = parse_headers(headers)
        @use_headers = true
      when nil, false
        @raw_headers = nil
        @use_headers = false
      else
        @raw_headers = nil
        @use_headers = true
      end
      if @raw_headers
        @headers = adjust_headers(@raw_headers, quoted_fields)
      else
        @headers = nil
      end
    end

    def parse_headers(row)
      quoted_fields = []
      converter = lambda do |field, info|
        quoted_fields << info.quoted?
        field
      end
      headers = CSV.parse_line(row,
                               col_sep:    @column_separator,
                               row_sep:    @row_separator,
                               quote_char: @quote_character,
                               converters: [converter])
      [headers, quoted_fields]
    end

    def adjust_headers(headers, quoted_fields)
      adjusted_headers = @header_fields_converter.convert(headers, nil, @lineno, quoted_fields)
      adjusted_headers.each {|h| h.freeze if h.is_a? String}
      adjusted_headers
    end

    def prepare_parser
      @may_quoted = may_quoted?
      if @quote_character.nil?
        @parse_method = :parse_no_quote
      elsif @liberal_parsing or @strip
        @parse_method = :parse_quotable_robust
      else
        @parse_method = :parse_quotable_loose
      end
    end

    def may_quoted?
      return false if @quote_character.nil?

      if @input.is_a?(StringIO)
        pos = @input.pos
        sample = @input.read
        @input.seek(pos)
      else
        sample = @samples.find {|s| s.is_a?(String)}
        return false if sample.nil?
      end
      sample[0, 128].index(@quote_character)
    end

    class UnoptimizedStringIO
      def initialize(string)
        @io = StringIO.new(string, "rb:#{string.encoding}")
      end

      def gets(*args)
        @io.gets(*args)
      end

      def each_line(*args, &block)
        @io.each_line(*args, &block)
      end

      def eof?
        @io.eof?
      end
    end

    SCANNER_TEST = (ENV["CSV_PARSER_SCANNER_TEST"] == "yes")
    if SCANNER_TEST
      SCANNER_TEST_CHUNK_SIZE_NAME = "CSV_PARSER_SCANNER_TEST_CHUNK_SIZE"
      SCANNER_TEST_CHUNK_SIZE_VALUE = ENV[SCANNER_TEST_CHUNK_SIZE_NAME]
      def build_scanner
        inputs = @samples.collect do |sample|
          if sample.is_a?(String)
            UnoptimizedStringIO.new(sample)
          else
            sample
          end
        end
        if @input.is_a?(StringIO)
          inputs << UnoptimizedStringIO.new(@input.read)
        else
          inputs << @input
        end
        begin
          chunk_size_value = ENV[SCANNER_TEST_CHUNK_SIZE_NAME]
        rescue

          chunk_size_value = SCANNER_TEST_CHUNK_SIZE_VALUE
        end
        chunk_size = Integer((chunk_size_value || "1"), 10)
        InputsScanner.new(inputs,
                          @encoding,
                          @row_separator,
                          chunk_size: chunk_size)
      end
    else
      def build_scanner
        string = nil
        if @samples.empty? and @input.is_a?(StringIO)
          string = @input.read
        elsif @samples.size == 1 and
              @samples[0].is_a?(String) and
              Parser.eof?(@input)
          string = @samples[0]
        end
        if string
          return Scanner.new(string) if string.valid_encoding?

          inputs = [StringIO.new(string)]
        else
          inputs = @samples.collect do |sample|
            if sample.is_a?(String)
              StringIO.new(sample)
            else
              sample
            end
          end
          inputs << @input
        end
        InputsScanner.new(inputs, @encoding, @row_separator)
      end
    end

    def skip_needless_lines
      return unless @skip_lines

      until @scanner.eos?
        @scanner.keep_start
        line = scan_line
        if skip_line?(line)
          @lineno += 1
          @scanner.keep_drop
        else
          @scanner.keep_back
          return
        end
      end
    end

    def scan_line
      line = "".encode(@encoding)
      while true
        value = @scanner.scan_all(@not_row_separator_head)
        line << value if value
        if parse_row_end
          line << @row_separator
          break
        end
        head = @scanner.scan(@row_separator_head)
        break if head.nil?
        line << head
      end
      line
    end

    def skip_line?(line)
      line = line.delete_suffix(@row_separator)
      case @skip_lines
      when String
        line.include?(@skip_lines)
      when Regexp
        @skip_lines.match?(line)
      else
        @skip_lines.match(line)
      end
    end

    def validate_field_size(field)
      return unless @max_field_size
      return if field.size <= @max_field_size
      message = "Field size exceeded: #{field.size} > #{@max_field_size}"
      raise MalformedCSVError.new(message, @lineno)
    end

    def parse_no_quote(&block)
      @scanner.each_line(@row_separator) do |line|
        next if @skip_lines and skip_line?(line)
        original_line = line
        line = line.delete_suffix(@row_separator)

        if line.empty?
          next if @skip_blanks
          row = []
        else
          line = strip_value(line)
          row = line.split(@split_column_separator, -1)
          n_columns = row.size
          i = 0
          while i < n_columns
            row[i] = nil if row[i].empty?
            i += 1
          end
        end
        @last_line = original_line
        emit_row(row, &block)
      end
    end

    def parse_quotable_loose(&block)
      @scanner.keep_start
      kept = true
      begin
        @scanner.each_line(@row_separator) do |line|
          if @skip_lines and skip_line?(line)
            @scanner.keep_drop
            @scanner.keep_start
            next
          end
          original_line = line
          line = line.delete_suffix(@row_separator)

          if line.empty?
            if @skip_blanks
              @scanner.keep_drop
              @scanner.keep_start
              next
            end
            row = []
            quoted_fields = FieldsConverter::NO_QUOTED_FIELDS
          elsif line.include?(@cr) or line.include?(@lf)
            kept = false
            @scanner.keep_back
            @parse_method = :parse_quotable_robust
            return parse_quotable_robust(&block)
          else
            row = line.split(@split_column_separator, -1)
            quoted_fields = []
            n_columns = row.size
            i = 0
            while i < n_columns
              column = row[i]
              if column.empty?
                quoted_fields << false
                row[i] = nil
              else
                n_quotes = column.count(@quote_character)
                if n_quotes.zero?
                  quoted_fields << false

                elsif n_quotes == 2 and
                     column.start_with?(@quote_character) and
                     column.end_with?(@quote_character)
                  quoted_fields << true
                  row[i] = column[1..-2]
                else
                  kept = false
                  @scanner.keep_back
                  @parse_method = :parse_quotable_robust
                  return parse_quotable_robust(&block)
                end
              end
              i += 1
            end
          end
          @scanner.keep_drop
          @scanner.keep_start
          @last_line = original_line
          emit_row(row, quoted_fields, &block)
        end
      ensure
        @scanner.keep_drop if kept
      end
    end

    def parse_quotable_robust(&block)
      row = []
      quoted_fields = []
      skip_needless_lines
      start_row
      while true
        @quoted_column_value = false
        @unquoted_column_value = false
        @scanner.scan_all(@strip_value) if @strip_value
        value = parse_column_value
        if value
          @scanner.scan_all(@strip_value) if @strip_value
        end
        if parse_column_end
          row << value
          quoted_fields << @quoted_column_value
        elsif parse_row_end
          if row.empty? and value.nil?
            emit_row([], &block) unless @skip_blanks
          else
            row << value
            quoted_fields << @quoted_column_value
            emit_row(row, quoted_fields, &block)
            row = []
            quoted_fields.clear
          end
          skip_needless_lines
          start_row
        elsif @scanner.eos?
          break if row.empty? and value.nil?
          row << value
          quoted_fields << @quoted_column_value
          emit_row(row, quoted_fields, &block)
          break
        else
          if @quoted_column_value
            if liberal_parsing? and (new_line = @scanner.check(@line_end))
              message =
                "Illegal end-of-line sequence outside of a quoted field " +
                "<#{new_line.inspect}>"
            else
              message = "Any value after quoted field isn't allowed"
            end
            ignore_broken_line
            raise MalformedCSVError.new(message, @lineno)
          elsif @unquoted_column_value and
                (new_line = @scanner.scan(@line_end))
            ignore_broken_line
            message = "Unquoted fields do not allow new line " +
                      "<#{new_line.inspect}>"
            raise MalformedCSVError.new(message, @lineno)
          elsif @scanner.rest.start_with?(@quote_character)
            ignore_broken_line
            message = "Illegal quoting"
            raise MalformedCSVError.new(message, @lineno)
          elsif (new_line = @scanner.scan(@line_end))
            ignore_broken_line
            message = "New line must be <#{@row_separator.inspect}> " +
                      "not <#{new_line.inspect}>"
            raise MalformedCSVError.new(message, @lineno)
          else
            ignore_broken_line
            raise MalformedCSVError.new("TODO: Meaningful message",
                                        @lineno)
          end
        end
      end
    end

    def parse_column_value
      if @liberal_parsing
        quoted_value = parse_quoted_column_value
        if quoted_value
          @scanner.scan_all(@strip_value) if @strip_value
          unquoted_value = parse_unquoted_column_value
          if unquoted_value
            if @double_quote_outside_quote
              unquoted_value = unquoted_value.gsub(@quote_character * 2,
                                                   @quote_character)
              if quoted_value.empty?
                return @quote_character + unquoted_value
              end
            end
            @quote_character + quoted_value + @quote_character + unquoted_value
          else
            quoted_value
          end
        else
          parse_unquoted_column_value
        end
      elsif @may_quoted
        parse_quoted_column_value ||
          parse_unquoted_column_value
      else
        parse_unquoted_column_value ||
          parse_quoted_column_value
      end
    end

    def parse_unquoted_column_value
      value = @scanner.scan_all(@unquoted_value)
      if @unquoted_separator_character
        while true
          break if at_separator?(@column_end, @column_ends)
          break if at_separator?(@row_end, @row_ends)
          separator_character = @scanner.scan(@unquoted_separator_character)
          break if separator_character.nil?
          if value
            value << separator_character
          else
            value = separator_character
          end
          sub_value = @scanner.scan_all(@unquoted_value)
          value << sub_value if sub_value
        end
      end
      return nil unless value

      @unquoted_column_value = true
      value.gsub!(@backslash_quote_character, @quote_character) if @backslash_quote
      if @rstrip_value
        value.gsub!(@rstrip_value, "")
      end
      value
    end

    def at_separator?(separator, separator_characters)
      @scanner.keep_start
      if separator_characters
        found = separator_characters.all? do |separator_character|
          @scanner.scan(separator_character)
        end
      else
        found = @scanner.scan(separator)
      end
      @scanner.keep_back
      found
    end

    def parse_quoted_column_value
      quotes = @scanner.scan_all(@quotes)
      return nil unless quotes

      @quoted_column_value = true
      n_quotes = quotes.size
      if (n_quotes % 2).zero?
        quotes[0, (n_quotes - 2) / 2]
      else
        value = quotes[0, n_quotes / 2]
        while true
          quoted_value = @scanner.scan_all(@quoted_value)
          value << quoted_value if quoted_value
          if @backslash_quote
            if @scanner.scan(@escaped_backslash)
              if @scanner.scan(@escaped_quote)
                value << @quote_character
              else
                value << @backslash_character
              end
              next
            end
          end

          quotes = @scanner.scan_all(@quotes)
          unless quotes
            ignore_broken_line
            message = "Unclosed quoted field"
            raise MalformedCSVError.new(message, @lineno)
          end
          n_quotes = quotes.size
          if n_quotes == 1
            break
          else
            value << quotes[0, n_quotes / 2]
            break if (n_quotes % 2) == 1
          end
        end
        value
      end
    end

    def parse_column_end
      return true if @scanner.scan(@column_end)
      return false unless @column_ends

      @scanner.keep_start
      if @column_ends.all? {|column_end| @scanner.scan(column_end)}
        @scanner.keep_drop
        true
      else
        @scanner.keep_back
        false
      end
    end

    def parse_row_end
      return true if @scanner.scan(@row_end)
      return false unless @row_ends
      @scanner.keep_start
      if @row_ends.all? {|row_end| @scanner.scan(row_end)}
        @scanner.keep_drop
        true
      else
        @scanner.keep_back
        false
      end
    end

    def strip_value(value)
      return value unless @strip
      return value if value.nil?

      case @strip
      when String
        value.sub!(@lstrip_value, "")
        while value.delete_suffix!(@strip)

        end
      else
        value.strip!
      end
      value
    end

    def build_invalid_encoding_error(encoding_error)
      case encoding_error
      when Encoding::InvalidByteSequenceError
        InvalidEncodingError.new(encoding_error.source_encoding, @lineno)
      when Encoding::UndefinedConversionError
        message = "Undefined conversion of #{encoding_error.message}"
        InvalidEncodingError.new(encoding_error.destination_encoding,
                                 @lineno,
                                 message: message)
      else
        InvalidEncodingError.new(@encoding, @lineno)
      end
    end

    def ignore_broken_line
      @scanner.scan_all(@not_line_end)
      @scanner.scan_all(@line_end)
      @lineno += 1
    end

    def start_row
      if @last_line
        @last_line = nil
      else
        @scanner.keep_drop
      end
      @scanner.keep_start
    end

    def emit_row(row, quoted_fields=FieldsConverter::NO_QUOTED_FIELDS, &block)
      @lineno += 1

      if @max_field_size
        row.each do |field|
          validate_field_size(field) if field
        end
      end

      raw_row = row
      if @use_headers
        if @headers.nil?
          begin
            @headers = adjust_headers(row, quoted_fields)
          rescue

            @invalid_header_row = true
            raise
          end
          return unless @return_headers
          row = Row.new(@headers, row, true)
        else
          row = Row.new(@headers,
                        @fields_converter.convert(raw_row, @headers, @lineno, quoted_fields))
        end
      else

        row = @fields_converter.convert(raw_row, nil, @lineno, quoted_fields)
      end

      if @unconverted_fields and not row.respond_to?(:unconverted_fields)
        add_unconverted_fields(row, raw_row)
      end

      yield(row)
    end

    def add_unconverted_fields(row, fields)
      class << row
        attr_reader :unconverted_fields
      end
      row.instance_variable_set(:@unconverted_fields, fields)
      row
    end
  end
end

class CSV

  class Writer

    attr_reader :lineno
    attr_reader :headers

    def initialize(output, options)
      @output = output
      @options = options
      @lineno = 0
      @fields_converter = nil
      prepare
      if @options[:write_headers] and @headers
        self << @headers
      end
      @fields_converter = @options[:fields_converter]
    end

    def <<(row)
      case row
      when Row
        row = row.fields
      when Hash
        row = @headers.collect {|header| row[header]}
      end

      @headers ||= row if @use_headers
      @lineno += 1

      if @fields_converter
        row = @fields_converter.convert(row, nil, lineno)
      end

      i = -1
      converted_row = row.collect do |field|
        i += 1
        quote(field, i)
      end
      line = converted_row.join(@column_separator) + @row_separator
      if @output_encoding
        line = line.encode(@output_encoding)
      end
      @output << line

      self
    end

    def rewind
      @lineno = 0
      @headers = nil if @options[:headers].nil?
    end

    private
    def prepare
      prepare_encoding
      prepare_header
      prepare_format
      prepare_output
    end

    def prepare_encoding
      @encoding = @options[:encoding]
      return if @encoding != Encoding::US_ASCII
      return if @options[:force_encoding]

      [
        @options[:column_separator],
        @options[:row_separator],
        @options[:quote_character],
      ].each do |separator|
        separator = separator.to_s
        next if separator.ascii_only?
        next unless separator.encoding.ascii_compatible?
        @encoding = separator.encoding
        break
      end
    end

    def prepare_header
      headers = @options[:headers]
      case headers
      when Array
        @headers = headers
        @use_headers = true
      when String
        @headers = CSV.parse_line(headers,
                                  col_sep: @options[:column_separator],
                                  row_sep: @options[:row_separator],
                                  quote_char: @options[:quote_character])
        @use_headers = true
      when true
        @headers = nil
        @use_headers = true
      else
        @headers = nil
        @use_headers = false
      end
      return unless @headers

      converter = @options[:header_fields_converter]
      @headers = converter.convert(@headers, nil, 0, [])
      @headers.each do |header|
        header.freeze if header.is_a?(String)
      end
    end

    def prepare_force_quotes_fields(force_quotes)
      @force_quotes_fields = {}
      force_quotes.each do |name_or_index|
        case name_or_index
        when Integer
          index = name_or_index
          @force_quotes_fields[index] = true
        when String, Symbol
          name = name_or_index.to_s
          if @headers.nil?
            message = ":headers is required when you use field name " +
                      "in :force_quotes: " +
                      "#{name_or_index.inspect}: #{force_quotes.inspect}"
            raise ArgumentError, message
          end
          index = @headers.index do |header|
            header = header.to_s if header.is_a?(Symbol)
            header == name
          end
          next if index.nil?
          @force_quotes_fields[index] = true
        else
          message = ":force_quotes element must be " +
                    "field index or field name: " +
                    "#{name_or_index.inspect}: #{force_quotes.inspect}"
          raise ArgumentError, message
        end
      end
    end

    def prepare_format
      @column_separator = @options[:column_separator].to_s.encode(@encoding)
      row_separator = @options[:row_separator]
      if row_separator == :auto
        @row_separator = InputRecordSeparator.value.encode(@encoding)
      else
        @row_separator = row_separator.to_s.encode(@encoding)
      end
      prepare_quote_character
      force_quotes = @options[:force_quotes]
      if @quote_character.nil? and force_quotes
        message = ":force_quotes can't be used with quote_char: nil"
        raise ArgumentError, message
      end
      if force_quotes.is_a?(Array)
        prepare_force_quotes_fields(force_quotes)
        @force_quotes = false
      elsif force_quotes
        @force_quotes_fields = nil
        @force_quotes = true
      else
        @force_quotes_fields = nil
        @force_quotes = false
      end
      if @quote_character and not @force_quotes
        quotable_characters = [
          "\r".encode(@encoding),
          "\n".encode(@encoding),
          *@column_separator.chars,
          *@row_separator.chars,
          @quote_character,
        ].uniq
        escaped_quotable_characters =
          quotable_characters.collect {|character| Regexp.escape(character)}
        @quotable_pattern =
          Regexp.new("[".encode(@encoding) +
                     escaped_quotable_characters.join +
                     "]".encode(@encoding))
      end
      @quote_empty = @options.fetch(:quote_empty, true)
    end

    def prepare_quote_character
      @quote_character = @options[:quote_character]
      return if @quote_character.nil?

      @quote_character = @quote_character.to_s.encode(@encoding)
      if @quote_character.length != 1
        message = ":quote_char has to be nil or a single character String"
        raise ArgumentError, message
      end

      @quote_repetitions = @quote_character.ord == "\\".ord ? 4 : 2
    end

    def prepare_output
      @output_encoding = nil
      return unless @output.is_a?(StringIO)

      output_encoding = @output.internal_encoding || @output.external_encoding
      if @encoding != output_encoding
        if @options[:force_encoding]
          @output_encoding = output_encoding
        else
          compatible_encoding = Encoding.compatible?(@encoding, output_encoding)
          if compatible_encoding
            @output.set_encoding(compatible_encoding)
            @output.seek(0, IO::SEEK_END)
          end
        end
      end
    end

    def quote_field(field)
      field = String(field)
      encoded_quote_character = @quote_character.encode(field.encoding)
      encoded_quote_character +
        field.gsub(encoded_quote_character,
                   encoded_quote_character * @quote_repetitions) +
        encoded_quote_character
    end

    def quote(field, i)

      return String(field) if @quote_character.nil?

      if @force_quotes
        quote_field(field)
      elsif @force_quotes_fields and @force_quotes_fields[i]
        quote_field(field)
      else
        if field.nil?
          ""
        else
          field = String(field)
          if @quote_empty and field.empty?

            quote_field(field)
          elsif not field.valid_encoding?

            quote_field(field)
          elsif @quotable_pattern.match?(field)
            quote_field(field)
          else
            field
          end
        end
      end
    end
  end
end

class CSV

  class MalformedCSVError < RuntimeError
    attr_reader :line_number
    alias_method :lineno, :line_number
    def initialize(message, line_number)
      @line_number = line_number
      super("#{message} in line #{line_number}.")
    end
  end

  class InvalidEncodingError < MalformedCSVError
    attr_reader :encoding
    def initialize(encoding, line_number, message: nil)
      @encoding = encoding
      message ||= "Invalid byte sequence in #{encoding}"
      super(message, line_number)
    end
  end

  FieldInfo = Struct.new(:index, :line, :header, :quoted?)

  DateMatcher     = / \A(?: (\w+,?\s+)?\w+\s+\d{1,2},?\s+\d{2,4} |
                            \d{4}-\d{2}-\d{2} )\z /x

  DateTimeMatcher =
    / \A(?: (\w+,?\s+)?\w+\s+\d{1,2}\s+\d{1,2}:\d{1,2}:\d{1,2},?\s+\d{2,4} |
            # ISO-8601 and RFC-3339 (space instead of T) recognized by (Date)Time.parse
            \d{4}-\d{2}-\d{2}
              (?:[T\s]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?(?:[+-]\d{2}(?::\d{2})|Z)?)?)?
        )\z /x

  ConverterEncoding = Encoding.find("UTF-8")

  Converters  = {
    integer:   lambda { |f|
      Integer(f.encode(ConverterEncoding)) rescue f
    },
    float:     lambda { |f|
      Float(f.encode(ConverterEncoding)) rescue f
    },
    numeric:   [:integer, :float],
    date:      lambda { |f|
      begin
        e = f.encode(ConverterEncoding)
        e.match?(DateMatcher) ? Date.parse(e) : f
      rescue
        f
      end
    },
    date_time: lambda { |f|
      begin
        e = f.encode(ConverterEncoding)
        e.match?(DateTimeMatcher) ? DateTime.parse(e) : f
      rescue
        f
      end
    },
    time: lambda { |f|
      begin
        e = f.encode(ConverterEncoding)
        e.match?(DateTimeMatcher) ? Time.parse(e) : f
      rescue
        f
      end
    },
    all:       [:date_time, :numeric],
  }

  HeaderConverters = {
    downcase: lambda { |h| h.encode(ConverterEncoding).downcase },
    symbol:   lambda { |h|
      h.encode(ConverterEncoding).downcase.gsub(/[^\s\w]+/, "").strip.
                                           gsub(/\s+/, "_").to_sym
    },
    symbol_raw: lambda { |h| h.encode(ConverterEncoding).to_sym }
  }

  DEFAULT_OPTIONS = {

    col_sep:            ",",
    row_sep:            :auto,
    quote_char:         '"',

    field_size_limit:   nil,
    max_field_size:     nil,
    converters:         nil,
    unconverted_fields: nil,
    headers:            false,
    return_headers:     false,
    header_converters:  nil,
    skip_blanks:        false,
    skip_lines:         nil,
    liberal_parsing:    false,
    nil_value:          nil,
    empty_value:        "",
    strip:              false,

    write_headers:      nil,
    quote_empty:        true,
    force_quotes:       false,
    write_converters:   nil,
    write_nil_value:    nil,
    write_empty_value:  "",
  }.freeze

  class << self

    def instance(data = $stdout, **options)

      sig = [self, data.object_id, options]

      @@instances ||= Hash.new
      instance = (@@instances[sig] ||= new(data, **options))

      if block_given?
        yield instance
      else
        instance
      end
    end

    def filter(input=nil, output=nil, **options)

      in_options, out_options = Hash.new, {row_sep: InputRecordSeparator.value}
      options.each do |key, value|
        case key
        when /\Ain(?:put)?_(.+)\Z/
          in_options[$1.to_sym] = value
        when /\Aout(?:put)?_(.+)\Z/
          out_options[$1.to_sym] = value
        else
          in_options[key]  = value
          out_options[key] = value
        end
      end

      input  = new(input  || ARGF, **in_options)
      output = new(output || $stdout, **out_options)

      need_manual_header_output =
        (in_options[:headers] and
         not in_options[:return_headers] and
         out_options[:headers] == true and
         out_options[:write_headers])
      if need_manual_header_output
        first_row = input.shift
        if first_row
          if first_row.is_a?(Row)
            headers = first_row.headers
            yield headers
            output << headers
          end
          yield first_row
          output << first_row
        end
      end

      input.each do |row|
        yield row
        output << row
      end
    end

    def foreach(path_or_io, mode="r", **options, &block)
      return to_enum(__method__, path_or_io, mode, **options) unless block_given?
      open(path_or_io, mode, **options) do |csv|
        csv.each(&block)
      end
    end

    def generate(str=nil, **options)
      encoding = options[:encoding]

      if str
        str = StringIO.new(str)
        str.seek(0, IO::SEEK_END)
        str.set_encoding(encoding) if encoding
      else
        str = +""
        str.force_encoding(encoding) if encoding
      end
      csv = new(str, **options)
      yield csv
      csv.string
    end

    def generate_line(row, **options)
      options = {row_sep: InputRecordSeparator.value}.merge(options)
      str = +""
      if options[:encoding]
        str.force_encoding(options[:encoding])
      else
        fallback_encoding = nil
        output_encoding = nil
        row.each do |field|
          next unless field.is_a?(String)
          fallback_encoding ||= field.encoding
          next if field.ascii_only?
          output_encoding = field.encoding
          break
        end
        output_encoding ||= fallback_encoding
        if output_encoding
          str.force_encoding(output_encoding)
        end
      end
      (new(str, **options) << row).string
    end

    def generate_lines(rows, **options)
      self.generate(**options) do |csv|
        rows.each do |row|
          csv << row
        end
      end
    end

    def open(path_or_io, mode="r", **options)

      file_opts = {}
      may_enable_bom_detection_automatically(path_or_io,
                                             mode,
                                             options,
                                             file_opts)
      file_opts.merge!(options)
      unless file_opts.key?(:newline)
        file_opts[:universal_newline] ||= false
      end
      options.delete(:invalid)
      options.delete(:undef)
      options.delete(:replace)
      options.delete_if {|k, _| /newline\z/.match?(k)}

      if path_or_io.is_a?(StringIO)
        f = create_stringio(path_or_io.string, mode, **file_opts)
      else
        begin
          f = File.open(path_or_io, mode, **file_opts)
        rescue ArgumentError => e
          raise unless /needs binmode/.match?(e.message) and mode == "r"
          mode = "rb"
          file_opts = {encoding: Encoding.default_external}.merge(file_opts)
          retry
        end
      end

      begin
        csv = new(f, **options)
      rescue Exception
        f.close
        raise
      end

      if block_given?
        begin
          yield csv
        ensure
          csv.close
        end
      else
        csv
      end
    end

    def parse(str, **options, &block)
      csv = new(str, **options)

      return csv.each(&block) if block_given?

      begin
        csv.read
      ensure
        csv.close
      end
    end

    def parse_line(line, **options)
      new(line, **options).each.first
    end

    def read(path_or_io, **options)
      open(path_or_io, **options) { |csv| csv.read }
    end

    def readlines(path_or_io, **options)
      read(path_or_io, **options)
    end

    def table(path_or_io, **options)
      default_options = {
        headers:           true,
        converters:        :numeric,
        header_converters: :symbol,
      }
      options = default_options.merge(options)
      read(path_or_io, **options)
    end

    ON_WINDOWS = /mingw|mswin/.match?(RUBY_PLATFORM)
    private_constant :ON_WINDOWS

    private
    def may_enable_bom_detection_automatically(path_or_io,
                                               mode,
                                               options,
                                               file_opts)
      if path_or_io.is_a?(StringIO)

        return if RUBY_VERSION < "2.7"
      else

        return if ON_WINDOWS
      end
      return unless Encoding.default_external == Encoding::UTF_8
      return if options.key?(:encoding)
      return if options.key?(:external_encoding)
      return if mode.is_a?(String) and mode.include?(":")
      file_opts[:encoding] = "bom|utf-8"
    end

    if RUBY_VERSION < "2.7"
      def create_stringio(str, mode, opts)
        opts.delete_if {|k, _| k == :universal_newline or DEFAULT_OPTIONS.key?(k)}
        raise ArgumentError, "Unsupported options parsing StringIO: #{opts.keys}" unless opts.empty?
        StringIO.new(str, mode)
      end
    else
      def create_stringio(str, mode, opts)
        StringIO.new(str, mode, **opts)
      end
    end
  end

  def initialize(data,
                 col_sep: ",",
                 row_sep: :auto,
                 quote_char: '"',
                 field_size_limit: nil,
                 max_field_size: nil,
                 converters: nil,
                 unconverted_fields: nil,
                 headers: false,
                 return_headers: false,
                 write_headers: nil,
                 header_converters: nil,
                 skip_blanks: false,
                 force_quotes: false,
                 skip_lines: nil,
                 liberal_parsing: false,
                 internal_encoding: nil,
                 external_encoding: nil,
                 encoding: nil,
                 nil_value: nil,
                 empty_value: "",
                 strip: false,
                 quote_empty: true,
                 write_converters: nil,
                 write_nil_value: nil,
                 write_empty_value: "")
    raise ArgumentError.new("Cannot parse nil as CSV") if data.nil?

    if data.is_a?(String)
      if encoding
        if encoding.is_a?(String)
          data_external_encoding, data_internal_encoding = encoding.split(":", 2)
          if data_internal_encoding
            data = data.encode(data_internal_encoding, data_external_encoding)
          else
            data = data.dup.force_encoding(data_external_encoding)
          end
        else
          data = data.dup.force_encoding(encoding)
        end
      end
      @io = StringIO.new(data)
    else
      @io = data
    end
    @encoding = determine_encoding(encoding, internal_encoding)

    @base_fields_converter_options = {
      nil_value: nil_value,
      empty_value: empty_value,
    }
    @write_fields_converter_options = {
      nil_value: write_nil_value,
      empty_value: write_empty_value,
    }
    @initial_converters = converters
    @initial_header_converters = header_converters
    @initial_write_converters = write_converters

    if max_field_size.nil? and field_size_limit
      max_field_size = field_size_limit - 1
    end
    @parser_options = {
      column_separator: col_sep,
      row_separator: row_sep,
      quote_character: quote_char,
      max_field_size: max_field_size,
      unconverted_fields: unconverted_fields,
      headers: headers,
      return_headers: return_headers,
      skip_blanks: skip_blanks,
      skip_lines: skip_lines,
      liberal_parsing: liberal_parsing,
      encoding: @encoding,
      nil_value: nil_value,
      empty_value: empty_value,
      strip: strip,
    }
    @parser = nil

    @writer_options = {
      encoding: @encoding,
      force_encoding: (not encoding.nil?),
      force_quotes: force_quotes,
      headers: headers,
      write_headers: write_headers,
      column_separator: col_sep,
      row_separator: row_sep,
      quote_character: quote_char,
      quote_empty: quote_empty,
    }

    @writer = nil
    writer if @writer_options[:write_headers]
  end

  class TSV < CSV
    def initialize(data, **options)
      super(data, **({col_sep: "\t"}.merge(options)))
    end
  end

  def col_sep
    parser.column_separator
  end

  def row_sep
    parser.row_separator
  end

  def quote_char
    parser.quote_character
  end

  def field_size_limit
    parser.field_size_limit
  end

  def max_field_size
    parser.max_field_size
  end

  def skip_lines
    parser.skip_lines
  end

  def converters
    parser_fields_converter.map do |converter|
      name = Converters.rassoc(converter)
      name ? name.first : converter
    end
  end

  def unconverted_fields?
    parser.unconverted_fields?
  end

  def headers
    if @writer
      @writer.headers
    else
      parsed_headers = parser.headers
      return parsed_headers if parsed_headers

      return nil unless parser.use_headers?
      raw_headers = @parser_options[:headers]
      raw_headers = nil if raw_headers == false
      raw_headers
    end
  end

  def return_headers?
    parser.return_headers?
  end

  def write_headers?
    @writer_options[:write_headers]
  end

  def header_converters
    header_fields_converter.map do |converter|
      name = HeaderConverters.rassoc(converter)
      name ? name.first : converter
    end
  end

  def skip_blanks?
    parser.skip_blanks?
  end

  def force_quotes?
    @writer_options[:force_quotes]
  end

  def liberal_parsing?
    parser.liberal_parsing?
  end

  attr_reader :encoding

  def lineno
    if @writer
      @writer.lineno
    else
      parser.lineno
    end
  end

  def line
    parser.line
  end

  extend Forwardable
  def_delegators :@io, :binmode, :close, :close_read, :close_write,
                       :closed?, :external_encoding, :fcntl,
                       :fileno, :flush, :fsync, :internal_encoding,
                       :isatty, :pid, :pos, :pos=, :reopen,
                       :seek, :string, :sync, :sync=, :tell,
                       :truncate, :tty?

  def binmode?
    if @io.respond_to?(:binmode?)
      @io.binmode?
    else
      false
    end
  end

  def flock(*args)
    raise NotImplementedError unless @io.respond_to?(:flock)
    @io.flock(*args)
  end

  def ioctl(*args)
    raise NotImplementedError unless @io.respond_to?(:ioctl)
    @io.ioctl(*args)
  end

  def path
    @io.path if @io.respond_to?(:path)
  end

  def stat(*args)
    raise NotImplementedError unless @io.respond_to?(:stat)
    @io.stat(*args)
  end

  def to_i
    raise NotImplementedError unless @io.respond_to?(:to_i)
    @io.to_i
  end

  def to_io
    @io.respond_to?(:to_io) ? @io.to_io : @io
  end

  def eof?
    parser.eof?
  end
  alias_method :eof, :eof?

  def rewind
    @parser = nil
    @writer.rewind if @writer
    @io.rewind
  end

  def <<(row)
    writer << row
    self
  end
  alias_method :add_row, :<<
  alias_method :puts,    :<<

  def convert(name = nil, &converter)
    parser_fields_converter.add_converter(name, &converter)
  end

  def header_convert(name = nil, &converter)
    header_fields_converter.add_converter(name, &converter)
  end

  include Enumerable

  def each(&block)
    parser.parse(&block)
  end

  def read
    rows = to_a
    if parser.use_headers?
      Table.new(rows, headers: parser.headers.dup)
    else
      rows
    end
  end
  alias_method :readlines, :read

  def header_row?
    parser.header_row?
  end

  def shift
    parser.parse do |row|
      return row
    end
    nil
  end
  alias_method :gets,     :shift
  alias_method :readline, :shift

  def inspect
    str = ["#<", self.class.to_s, " io_type:"]

    if    @io == $stdout then str << "$stdout"
    elsif @io == $stdin  then str << "$stdin"
    elsif @io == $stderr then str << "$stderr"
    else                      str << @io.class.to_s
    end

    if @io.respond_to?(:path) and (p = @io.path)
      str << " io_path:" << p.inspect
    end

    str << " encoding:" << @encoding.name

    ["lineno", "col_sep", "row_sep", "quote_char"].each do |attr_name|
      if a = __send__(attr_name)
        str << " " << attr_name << ":" << a.inspect
      end
    end
    ["skip_blanks", "liberal_parsing"].each do |attr_name|
      if a = __send__("#{attr_name}?")
        str << " " << attr_name << ":" << a.inspect
      end
    end
    _headers = headers
    str << " headers:" << _headers.inspect if _headers
    str << ">"
    begin
      str.join('')
    rescue
      str.map do |s|
        e = Encoding::Converter.asciicompat_encoding(s.encoding)
        e ? s.encode(e) : s.force_encoding("ASCII-8BIT")
      end.join('')
    end
  end

  private

  def determine_encoding(encoding, internal_encoding)

    io_encoding = raw_encoding
    return io_encoding if io_encoding

    return Encoding.find(internal_encoding) if internal_encoding

    if encoding
      encoding, = encoding.split(":", 2) if encoding.is_a?(String)
      return Encoding.find(encoding)
    end

    Encoding.default_internal || Encoding.default_external
  end

  def normalize_converters(converters)
    converters ||= []
    unless converters.is_a?(Array)
      converters = [converters]
    end
    converters.collect do |converter|
      case converter
      when Proc
        [nil, converter]
      else
        [converter, nil]
      end
    end
  end

  def convert_fields(fields, headers = false)
    if headers
      header_fields_converter.convert(fields, nil, 0)
    else
      parser_fields_converter.convert(fields, @headers, lineno)
    end
  end

  def raw_encoding
    if @io.respond_to? :internal_encoding
      @io.internal_encoding || @io.external_encoding
    elsif @io.respond_to? :encoding
      @io.encoding
    else
      nil
    end
  end

  def parser_fields_converter
    @parser_fields_converter ||= build_parser_fields_converter
  end

  def build_parser_fields_converter
    specific_options = {
      builtin_converters_name: :Converters,
    }
    options = @base_fields_converter_options.merge(specific_options)
    build_fields_converter(@initial_converters, options)
  end

  def header_fields_converter
    @header_fields_converter ||= build_header_fields_converter
  end

  def build_header_fields_converter
    specific_options = {
      builtin_converters_name: :HeaderConverters,
      accept_nil: true,
    }
    options = @base_fields_converter_options.merge(specific_options)
    build_fields_converter(@initial_header_converters, options)
  end

  def writer_fields_converter
    @writer_fields_converter ||= build_writer_fields_converter
  end

  def build_writer_fields_converter
    build_fields_converter(@initial_write_converters,
                           @write_fields_converter_options)
  end

  def build_fields_converter(initial_converters, options)
    fields_converter = FieldsConverter.new(options)
    normalize_converters(initial_converters).each do |name, converter|
      fields_converter.add_converter(name, &converter)
    end
    fields_converter
  end

  def parser
    @parser ||= Parser.new(@io, parser_options)
  end

  def parser_options
    @parser_options.merge(header_fields_converter: header_fields_converter,
                          fields_converter: parser_fields_converter)
  end

  def writer
    @writer ||= Writer.new(@io, writer_options)
  end

  def writer_options
    @writer_options.merge(header_fields_converter: header_fields_converter,
                          fields_converter: writer_fields_converter)
  end
end

def CSV(*args, **options, &block)
  CSV.instance(*args, **options, &block)
end

class CSV

  VERSION = "3.4.0"
end

class Array

  def to_csv(**options)
    CSV.generate_line(self, **options)
  end
end

class String

  def parse_csv(**options)
    CSV.parse_line(self, **options)
  end
end
