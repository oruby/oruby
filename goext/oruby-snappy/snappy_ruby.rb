module Snappy
  class Writer
    def initialize(io)
      @io = io
      @buf = +"".b
      if block_given?
        begin
          yield self
        ensure
          flush
        end
      end
    end

    def <<(data)
      @buf << data.to_s.b
      self
    end
    alias write <<

    def flush
      unless @buf.empty?
        @io.write(Snappy.__frame_encode(@buf))
        @buf = +"".b
      end
      self
    end
    alias dump! flush
  end

  class Reader
    def initialize(io)
      @io = io
    end

    def read
      Snappy.__frame_decode(@io.read)
    end

    def each
      return to_enum(:each) unless block_given?
      yield read
    end
  end
end
