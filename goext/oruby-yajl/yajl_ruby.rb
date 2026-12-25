module Yajl
  class Parser
    attr_accessor :on_parse_complete

    def self.parse(str_or_io, options = {}, &block)
      new(options).parse(str_or_io, &block)
    end

    def initialize(options = {})
      @options = options || {}
      @sym_keys = !!@options[:symbolize_keys]
      @buf = +""
      @on_parse_complete = nil
    end

    def parse(str_or_io, _buffer_size = nil, &block)
      src = str_or_io.respond_to?(:read) ? str_or_io.read : str_or_io.to_s
      vals = Yajl.__parse_stream(src, @sym_keys)
      cb = block || @on_parse_complete
      if cb
        vals.each { |v| cb.call(v) }
        nil
      else
        vals.length <= 1 ? vals.first : vals
      end
    end

    def <<(chunk)
      @buf << chunk.to_s
      begin
        vals = Yajl.__parse_stream(@buf, @sym_keys)
        @buf = +""
        vals.each { |v| @on_parse_complete.call(v) } if @on_parse_complete
      rescue ParseError
        # Wait for remaining chunk bytes
      end
      self
    end
  end

  class Encoder
    def self.encode(obj, io = nil, options = {}, &block)
      if io.is_a?(Hash) && options.empty?
        options = io
        io = nil
      end
      new(options).encode(obj, io, &block)
    end

    def initialize(options = {})
      @options = options || {}
      @pretty = !!@options[:pretty]
      @indent = @options[:indent] || "  "
      @html_safe = !!@options[:html_safe]
    end

    def encode(obj, io = nil, &block)
      out = Yajl.__encode(obj, @pretty, @indent, @html_safe)
      if io
        io.write(out)
        nil
      elsif block
        block.call(out)
        nil
      else
        out
      end
    end
  end

  def self.load(str_or_io, options = {}, &block)
    Parser.parse(str_or_io, options, &block)
  end

  def self.dump(obj, io = nil, options = {}, &block)
    Encoder.encode(obj, io, options, &block)
  end
end
