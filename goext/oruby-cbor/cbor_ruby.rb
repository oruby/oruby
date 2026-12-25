module CBOR
  class Tagged
    attr_reader :tag, :value

    def initialize(tag, value)
      @tag = tag.to_i
      @value = value
    end

    def ==(other)
      other.is_a?(Tagged) && @tag == other.tag && @value == other.value
    end

    def to_cbor
      CBOR.encode(self)
    end
  end

  class Simple
    attr_reader :value

    def initialize(value)
      @value = value.to_i
    end

    def ==(other)
      other.is_a?(Simple) && @value == other.value
    end

    def to_cbor
      CBOR.encode(self)
    end
  end

  class Packer
    def initialize(io = nil)
      @io = io
      @buf = +"".b
    end

    def write(obj)
      @buf << CBOR.encode(obj)
      self
    end
    alias pack write

    def flush
      if @io
        @io.write(@buf)
        @buf = +"".b
      end
      self
    end

    def to_s
      @buf.dup
    end
  end

  class Unpacker
    def initialize(io = nil)
      @io = io
      @buf = +"".b
    end

    def feed(data)
      @buf << data.to_s.b
      self
    end

    def each(&block)
      return to_enum(:each) unless block_given?
      src = @io ? @io.read.to_s.b : @buf
      CBOR.__decode_stream(src).each(&block)
    end

    def read
      src = @io ? @io.read.to_s.b : @buf
      CBOR.decode(src)
    end
  end
end

class Object
  def to_cbor
    CBOR.encode(self)
  end
end
