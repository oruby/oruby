# frozen_string_literal: true

# Ruby 4.1.0's openssl/buffering.rb without its documentation:
# scripts/gen_release_libs.rb writes this file.
module OpenSSL::Buffering
  include Enumerable

  unless String.method_defined?(:append_as_bytes)
    using Module.new {
      refine String do
        def append_as_bytes(string)
          if string.encoding == Encoding::BINARY
            self << string
          else
            self << string.b
          end

          self
        end
      end
    }
  end

  attr_accessor :sync

  BLOCK_SIZE = 1024*16

  def initialize(*)
    super
    @eof = false
    @rbuffer = String.new
    @sync = io.respond_to?(:sync) ? io.sync : true
  end

  private

  def fill_rbuff
    begin
      @rbuffer.append_as_bytes(self.sysread(BLOCK_SIZE))
    rescue EOFError
      @eof = true
    end
  end

  def consume_rbuff(size=nil)
    if @rbuffer.empty?
      nil
    else
      size = @rbuffer.size unless size
      @rbuffer.slice!(0, size)
    end
  end

  public

  def getbyte
    read(1)&.ord
  end

  def readbyte
    raise EOFError if eof?
    getbyte
  end

  def read(size=nil, buf=nil)
    if size
      return buf&.clear || String.new if size == 0
      raise ArgumentError, "negative length #{size} given" if size < 0
    end
    until @eof
      break if size && size <= @rbuffer.size
      fill_rbuff
    end
    if ret = consume_rbuff(size)
      buf ? buf.replace(ret) : ret
    else
      buf.clear if buf
      return nil if size
      buf || String.new
    end
  end

  def readpartial(maxlen, buf=nil)
    if maxlen
      return buf&.clear || String.new if maxlen == 0
      raise ArgumentError, "negative length #{maxlen} given" if maxlen < 0
    end
    if @rbuffer.empty?
      return sysread(maxlen, buf)
    end
    ret = consume_rbuff(maxlen)
    if buf
      buf.replace(ret)
      ret = buf
    end
    ret
  end

  def read_nonblock(maxlen, buf=nil, exception: true)
    if maxlen
      return buf&.clear || String.new if maxlen == 0
      raise ArgumentError, "negative length #{maxlen} given" if maxlen < 0
    end
    if @rbuffer.empty?
      return sysread_nonblock(maxlen, buf, exception: exception)
    end
    ret = consume_rbuff(maxlen)
    if buf
      buf.replace(ret)
      ret = buf
    end
    ret
  end

  def gets(eol = $/, limit = nil, chomp: false)
    if limit.nil? && Integer === eol
      eol, limit = $/, eol
    end
    limit = nil if limit && limit < 0
    return String.new if limit == 0

    case eol
    when nil
      gets_slurp(limit)
    when Regexp
      if chomp
        raise ArgumentError,
          "chomp is not supported with Regexp record separator"
      end
      gets_regexp(eol, limit)
    when ""
      swallow_newlines
      ret = gets_string("\n\n", limit, chomp)
      swallow_newlines
      ret
    else
      gets_string(eol, limit, chomp)
    end
  end

  private def gets_string(eol, limit, chomp)
    pos = 0
    while true
      break if idx = @rbuffer.index(eol, pos)
      break if limit && @rbuffer.bytesize >= limit
      pos = [0, @rbuffer.bytesize - eol.bytesize + 1].max
      break if @eof
      fill_rbuff
    end
    if idx
      size = idx + eol.bytesize
      if limit && size > limit
        size = limit
        chomp = false
      end
    else
      size = limit
    end
    line = consume_rbuff(size)
    if chomp && idx
      line.chomp!(eol)
    end
    line
  end

  private def gets_regexp(eol, limit)
    while true
      break if idx = @rbuffer.index(eol)
      break if limit && @rbuffer.bytesize >= limit
      break if @eof
      fill_rbuff
    end
    if idx
      size = idx + $&.size
      size = [size, limit].min if limit
    else
      size = limit
    end
    consume_rbuff(size)
  end

  private def gets_slurp(limit)
    ret = read(limit)
    return nil if ret && ret.empty?
    ret
  end

  private def swallow_newlines
    while true
      @rbuffer.sub!(/\A\n+/, "")
      break if @eof || !@rbuffer.empty?
      fill_rbuff
    end
  end

  def each(eol = $/, limit = nil, chomp: false)
    return to_enum(__method__, eol, limit, chomp: chomp) unless block_given?
    if limit.nil? && Integer === eol
      eol, limit = $/, eol
    end
    raise ArgumentError, "invalid limit: 0 for each_line" if limit == 0
    while line = gets(eol, limit, chomp: chomp)
      yield line
    end
    self
  end
  alias each_line each

  def readlines(eol = $/, limit = nil, chomp: false)
    each_line(eol, limit, chomp: chomp).to_a
  end

  def readline(eol = $/, limit = nil, chomp: false)
    gets(eol, limit, chomp: chomp) or raise EOFError
  end

  def getc
    read(1)
  end

  def each_char
    return to_enum(__method__) unless block_given?
    while c = getc
      yield c
    end
    self
  end

  def each_byte
    return to_enum(__method__) unless block_given?
    while c = getbyte
      yield c
    end
    self
  end

  def readchar
    raise EOFError if eof?
    getc
  end

  def ungetc(c)
    if Integer === c
      @rbuffer[0, 0] = c.chr(Encoding::BINARY)
    else
      @rbuffer[0, 0] = c.to_str.b
    end
    nil
  end

  def ungetbyte(c)
    if Integer === c
      @rbuffer[0, 0] = (c & 0xff).chr
    else
      @rbuffer[0, 0] = c.to_str.b
    end
    nil
  end

  def eof?
    fill_rbuff if !@eof && @rbuffer.empty?
    @eof && @rbuffer.empty?
  end
  alias eof eof?

  private

  def do_write(s)
    @wbuffer = String.new unless defined? @wbuffer
    @wbuffer.append_as_bytes(s)

    @sync ||= false
    buffer_size = @wbuffer.bytesize
    if @sync or buffer_size > BLOCK_SIZE
      nwrote = 0
      begin
        while nwrote < buffer_size do
          chunk = if nwrote > 0
            @wbuffer.byteslice(nwrote, @wbuffer.bytesize)
          else
            @wbuffer
          end

          nwrote += syswrite(chunk)
        end
      ensure
        if nwrote < @wbuffer.bytesize
          @wbuffer[0, nwrote] = ""
        else
          @wbuffer.clear
        end
      end
    end
  end

  public

  def write(*s)
    written = 0
    s.each do |str|
      str = str.to_s
      do_write(str)
      written += str.bytesize
    end
    written
  end

  def write_nonblock(s, exception: true)
    flush
    syswrite_nonblock(s, exception: exception)
  end

  def <<(s)
    do_write(s.to_s)
    self
  end

  def puts(*args)
    if args.empty?
      do_write("\n")
      return nil
    end

    s = String.new
    args.flatten!
    args.each do |arg|
      b = arg.to_s
      s.append_as_bytes(b)
      s.append_as_bytes("\n") unless b.getbyte(-1) == 0x0a
    end
    do_write(s)
    nil
  end

  def putc(ch)
    do_write(String === ch ? ch.chr : (ch.to_int & 0xff).chr)
    ch
  end

  def print(*args)
    s = String.new
    args.each{ |arg| s.append_as_bytes(arg.to_s) }
    do_write(s)
    nil
  end

  def printf(s, *args)
    do_write(s % args)
    nil
  end

  def flush
    osync = @sync
    @sync = true
    do_write ""
    return self
  ensure
    @sync = osync
  end

  def close
    flush rescue nil
    sysclose
  end
end
