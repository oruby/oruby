# StringIO: IO-like access to a String (byte positions, shared backing String)
class StringIO
  include Enumerable

  VERSION = "3.2.3"
  MAX_LENGTH = 0x7fffffffffffffff

  module GenericReadable; end
  module GenericWritable; end
  include GenericReadable
  include GenericWritable

  def self.open(*args, **opts)
    io = new(*args, **opts)
    return io unless block_given?
    begin
      yield io
    ensure
      io.instance_variable_set(:@string, nil)
      io.instance_variable_set(:@readable, false)
      io.instance_variable_set(:@writable, false)
    end
  end

  attr_reader :lineno

  def initialize(string = nil, mode = nil, **opts)
    warn "warning: StringIO::new() does not take block; use StringIO::open() instead" if block_given?
    __setup(string, mode, opts, true)
    self # MRI's returns self: Puma's IOBuffer does super.binmode
  end
  private :initialize

  def initialize_copy(other)
    super
    self
  end

  def reopen(*args, **opts)
    if args.size == 1 && opts.empty? && !args[0].is_a?(String)
      other = args[0]
      unless other.is_a?(StringIO)
        if other.respond_to?(:to_strio)
          other = other.to_strio
          raise TypeError, "can't convert #{args[0].class} to StringIO (#{args[0].class}#to_strio gives #{other.class})" unless other.is_a?(StringIO)
        else
          raise TypeError, "no implicit conversion of #{other.nil? ? 'nil' : other.class} into StringIO"
        end
      end
      @string = other.string
      @pos = other.pos
      @lineno = other.lineno
      @readable = !other.closed_read?
      @writable = !other.closed_write?
      @append = false
      return self
    end
    __setup(args[0], args[1], opts, args.empty?)
    self
  end

  def string
    @string
  end

  def string=(str)
    str = __to_str(str)
    @string = str
    @pos = 0
    @lineno = 0
    @readable = true
    @writable = !str.frozen?
    str
  end

  def pos
    __check_open
    @pos
  end
  alias tell pos

  def pos=(n)
    __check_open
    n = __to_int(n)
    raise Errno::EINVAL if n < 0
    @pos = n
  end

  def lineno=(n)
    @lineno = __to_int(n)
  end

  def rewind
    __check_open
    @pos = 0
    @lineno = 0
    0
  end

  def seek(offset, whence = 0)
    raise IOError, "closed stream" if closed?
    offset = __to_int(offset)
    base = case whence
           when 0, :SET, IO::SEEK_SET then 0
           when 1, :CUR, IO::SEEK_CUR then @pos
           when 2, :END, IO::SEEK_END then @string.bytesize
           else raise Errno::EINVAL, "invalid whence"
           end
    n = base + offset
    raise Errno::EINVAL if n < 0
    @pos = n
    0
  end

  def size
    raise IOError, "not opened" if @string.nil?
    @string.bytesize
  end
  alias length size

  def eof?
    __check_readable
    @pos >= @string.bytesize
  end
  alias eof eof?

  # -- state ---------------------------------------------------------------

  def close
    @readable = false
    @writable = false
    nil
  end

  def close_read
    raise IOError, "closing non-duplex IO for reading" unless @readable_mode
    @readable = false
    nil
  end

  def close_write
    raise IOError, "closing non-duplex IO for writing" unless @writable_mode
    @writable = false
    nil
  end

  def closed?
    !@readable && !@writable
  end

  def closed_read?
    !@readable
  end

  def closed_write?
    !@writable
  end

  def sync = true
  def sync=(v)
    v
  end

  def flush = self
  def fsync = 0
  def fileno = nil
  def isatty = false
  alias tty? isatty
  def pid = nil
  def fcntl(*) = raise(NotImplementedError, "fcntl() function is unimplemented on this machine")
  def binmode
    @binmode = true
    @string.force_encoding(Encoding::BINARY) if @string && !@string.frozen?
    self
  end

  def external_encoding
    @encoding || (@string ? @string.encoding : nil)
  end

  def internal_encoding = nil

  def set_encoding(ext, _int = nil, **)
    enc = case ext
          when nil then nil
          when Encoding then ext
          else Encoding.find(ext.to_s.split(":").first)
          end
    @encoding = enc
    @string.force_encoding(enc) if enc && @string && @writable && !@string.frozen?
    self
  end

  def set_encoding_by_bom
    raise FrozenError, "can't modify frozen StringIO" if frozen?
    return nil unless @string
    s = @string
    [
      ["\x00\x00\xFE\xFF".b, "UTF-32BE"],
      ["\xFF\xFE\x00\x00".b, "UTF-32LE"],
      ["\xEF\xBB\xBF".b, "UTF-8"],
      ["\xFE\xFF".b, "UTF-16BE"],
      ["\xFF\xFE".b, "UTF-16LE"],
    ].each do |bom, enc|
      if s.bytesize >= bom.bytesize && s.byteslice(0, bom.bytesize).b == bom
        @pos = bom.bytesize
        set_encoding(enc)
        return Encoding.find(enc)
      end
    end
    nil
  end

  alias inspect to_s

  # -- reading -------------------------------------------------------------

  def read(length = nil, outbuf = nil)
    s = @string
    if @readable && s
      if outbuf.nil?
        pos = @pos
        size = s.bytesize
        if length.nil?
          if pos == 0 && s.instance_of?(String)
            data = s.dup
            data.force_encoding(@encoding) if @encoding
            @pos = size
            return data
          end
          if pos < size
            data = s.byteslice(pos, size - pos)
            @pos = size
            data.force_encoding(@encoding) if @encoding
            return data
          end
          return (+"").force_encoding(@encoding || s.encoding)
        elsif Integer === length && length > 0
          return nil if pos >= size
          data = s.byteslice(pos, length)
          @pos = pos + data.bytesize
          return data.force_encoding(Encoding::BINARY)
        end
      end
      unless length.nil?
        length = __to_int(length)
        raise ArgumentError, "negative length #{length} given" if length < 0
      end
      outbuf = __to_str(outbuf) unless outbuf.nil?
      size = s.bytesize
      if length.nil?
        data = @pos < size ? s.byteslice(@pos, size - @pos) : +""
        data.force_encoding(external_encoding || Encoding::UTF_8)
        @pos = size if @pos < size
      else
        if length == 0
          data = +""
        elsif @pos >= size
          if outbuf
            enc = outbuf.encoding
            outbuf.replace("")
            outbuf.force_encoding(enc)
          end
          return nil
        else
          data = s.byteslice(@pos, length)
          @pos += data.bytesize
        end
        data.force_encoding(Encoding::BINARY)
      end
      if outbuf
        enc = outbuf.encoding
        outbuf.replace(data.b)
        outbuf.force_encoding(enc)
        return outbuf
      end
      return data
    end
    __check_readable
    nil
  end

  def pread(maxlen, offset, outbuf = nil)
    __check_readable
    maxlen = __to_int(maxlen)
    offset = __to_int(offset)
    raise ArgumentError, "negative string size (or size too big): #{maxlen}" if maxlen < 0
    raise Errno::EINVAL, "pread: Invalid offset argument" if offset < 0
    return (outbuf ? outbuf.replace("") : +"") if maxlen == 0
    raise EOFError, "end of file reached" if offset >= @string.bytesize
    data = @string.byteslice(offset, maxlen).b
    outbuf ? outbuf.replace(data) : data
  end

  def sysread(length = nil, outbuf = nil, exception: true)
    length = __to_int(length) unless length.nil?
    data = read(length, outbuf)
    if data.nil? || (length.nil? ? false : (length > 0 && data.empty?))
      return nil unless exception
      raise EOFError, "end of file reached"
    end
    data
  end
  alias readpartial sysread

  def read_nonblock(length, outbuf = nil, exception: true)
    length = __to_int(length) unless length.nil?
    data = read(length, outbuf)
    if data.nil? && length && length > 0
      return nil unless exception
      raise EOFError, "end of file reached"
    end
    data
  end

  def getc
    s = @string
    if @readable && s
      pos = @pos
      size = s.bytesize
      return nil if pos >= size
      if @encoding.nil?
        enc = s.encoding
        if enc == Encoding::UTF_8
          b = s.getbyte(pos)
          if b < 0x80
            @pos = pos + 1
            return s.byteslice(pos, 1)
          end
          len = __utf8_len(s, pos, b, size)
          @pos = pos + len
          return s.byteslice(pos, len)
        elsif enc == Encoding::BINARY || enc == Encoding::US_ASCII
          @pos = pos + 1
          return s.byteslice(pos, 1)
        end
      end
      len = __char_len(pos)
      c = s.byteslice(pos, len)
      @pos = pos + len
      c.force_encoding(external_encoding) if external_encoding
      return c
    end
    __check_readable
    nil
  end

  def getbyte
    s = @string
    if @readable && s
      pos = @pos
      return nil if pos >= s.bytesize
      @pos = pos + 1
      return s.getbyte(pos)
    end
    __check_readable
    nil
  end

  def readchar
    c = getc
    raise EOFError, "end of file reached" if c.nil?
    c
  end

  def readbyte
    b = getbyte
    raise EOFError, "end of file reached" if b.nil?
    b
  end

  def each_char
    return to_enum(:each_char) unless block_given?
    s = @string
    if @readable && s && @encoding.nil?
      enc = s.encoding
      if enc == Encoding::UTF_8
        while @readable && (s = @string) && @encoding.nil? && s.encoding == Encoding::UTF_8
          pos = @pos
          size = s.bytesize
          break if pos >= size
          b = s.getbyte(pos)
          if b < 0x80
            @pos = pos + 1
            yield s.byteslice(pos, 1)
          else
            len = __utf8_len(s, pos, b, size)
            @pos = pos + len
            yield s.byteslice(pos, len)
          end
        end
      elsif enc == Encoding::BINARY || enc == Encoding::US_ASCII
        while @readable && (s = @string) && @encoding.nil? && (s.encoding == Encoding::BINARY || s.encoding == Encoding::US_ASCII)
          pos = @pos
          break if pos >= s.bytesize
          @pos = pos + 1
          yield s.byteslice(pos, 1)
        end
      end
    end
    while (c = getc)
      yield c
    end
    self
  end

  def each_byte
    return to_enum(:each_byte) unless block_given?
    while @readable && (s = @string)
      pos = @pos
      break if pos >= s.bytesize
      @pos = pos + 1
      yield s.getbyte(pos)
    end
    __check_readable
    self
  end

  def each_codepoint
    return to_enum(:each_codepoint) unless block_given?
    while (c = getc)
      yield c.ord
    end
    self
  end

  def ungetc(c)
    s = @string
    if @readable && s
      return nil if c.nil?
      unless String === c
        c = case c
            when Integer then c.chr(external_encoding || Encoding::UTF_8) rescue c.chr
            else __to_str(c)
            end
      end
      return nil if c.empty?
      c = __conv(c, s.encoding) unless c.encoding == s.encoding
      len = c.bytesize
      pos = @pos
      return __unget(c) if s.frozen? || len > pos || pos > s.bytesize
      @pos = pos -= len
      s.__send__(:__oruby_raw_bytesplice, pos, len, c)
      return nil
    end
    __check_readable
    nil
  end
  alias __ungetc_slow ungetc

  def ungetbyte(c)
    __check_readable
    return nil if c.nil?
    c = c.is_a?(Integer) ? (c & 0xff).chr : __to_str(c)
    __unget(c)
  end

  def gets(sep = (no_sep = true; $/), limit = (no_lim = true; nil), chomp: false)
    s = @string
    if @readable && s
      if @encoding.nil? && no_lim
        if (no_sep && $/ == "\n") || sep == "\n"
          line = __next_line(chomp, nil)
          unless line == false
            $_ = line
            return line
          end
          pos = @pos
          size = s.bytesize
          if pos >= size
            $_ = nil
            return nil
          end
          idx = begin
            s.byteindex("\n", pos)
          rescue IndexError # within a character
            s.b.byteindex("\n", pos)
          rescue EncodingError # UTF-16
            return $_ = __gets_slow(no_sep ? [] : [sep], chomp)
          end
          if idx
            stop = idx + 1
            len = chomp ? (idx > pos && s.getbyte(idx - 1) == 13 ? idx - 1 - pos : idx - pos) : stop - pos
          else
            stop = size
            len = stop - pos
          end
          line = s.byteslice(pos, len)
          @pos = stop
          @lineno += 1
          $_ = line
          return line
        elsif !no_sep && Integer === sep && sep > 0 && $/ == "\n"
          line = __next_line(chomp, sep)
          unless line == false
            $_ = line
            return line
          end
          pos = @pos
          size = s.bytesize
          if pos >= size
            $_ = nil
            return nil
          end
          part = s.byteslice(pos, sep)
          idx = begin
            part.byteindex("\n")
          rescue EncodingError # UTF-16
            return $_ = __gets_slow([sep], chomp)
          end
          if idx
            stop = pos + idx + 1
            len = chomp ? (idx > 0 && part.getbyte(idx - 1) == 13 ? idx - 1 : idx) : idx + 1
          else
            stop = pos + sep < size ? __limit_end(pos, sep) : size
            len = stop - pos
          end
          line = s.byteslice(pos, len)
          @pos = stop
          @lineno += 1
          $_ = line
          return line
        end
      end
      return $_ = __gets_slow(no_sep ? [] : (no_lim ? [sep] : [sep, limit]), chomp)
    end
    __check_readable
    nil
  end

  def readline(*args, chomp: false)
    line = gets(*args, chomp: chomp)
    raise EOFError, "end of file reached" if line.nil?
    line
  end

  def each_line(sep = (no_sep = true; $/), limit = (no_lim = true; nil), chomp: false)
    if !block_given?
      args = no_sep ? [] : (no_lim ? [sep] : [sep, limit])
      return to_enum(:each_line, *args, chomp: chomp)
    end
    s = @string
    if @readable && s && @encoding.nil? && no_lim && ((no_sep && $/ == "\n") || sep == "\n")
      while (line = __next_line(chomp, nil))
        yield line
      end
      if line.nil?
        __check_readable # closed by the block
        return self
      end
      while @readable && (s = @string) && @encoding.nil?
        pos = @pos
        size = s.bytesize
        break if pos >= size
        idx = begin
          s.byteindex("\n", pos)
        rescue IndexError # within a character
          s.b.byteindex("\n", pos)
        rescue EncodingError # UTF-16
          break
        end
        if idx
          stop = idx + 1
          len = chomp ? (idx > pos && s.getbyte(idx - 1) == 13 ? idx - 1 - pos : idx - pos) : stop - pos
        else
          stop = size
          len = stop - pos
        end
        @pos = stop
        @lineno += 1
        yield s.byteslice(pos, len)
      end
      __check_readable
      return self if !(s = @string) || @pos >= s.bytesize
    end
    __check_readable
    args = no_sep ? [] : (no_lim ? [sep] : [sep, limit])
    sep, limit = __line_args(args)
    raise ArgumentError, "invalid limit: 0 for each_line" if limit == 0
    while (line = __getline(sep, limit, chomp))
      @lineno += 1
      yield line
      __check_readable
    end
    self
  end
  alias each each_line

  def readlines(sep = (no_sep = true; $/), limit = (no_lim = true; nil), chomp: false)
    s = @string
    if @readable && s && @encoding.nil? && no_lim && ((no_sep && $/ == "\n") || sep == "\n")
      lines = __read_all_lines(chomp)
      return lines if lines
    end
    if @readable && s && @encoding.nil? && no_lim && s.encoding.ascii_compatible? && ((no_sep && $/ == "\n") || sep == "\n")
      lines = []
      pos = @pos
      size = s.bytesize
      n = 0
      while pos < size
        idx = begin
          s.byteindex("\n", pos)
        rescue IndexError # within a character
          s.b.byteindex("\n", pos)
        end
        if idx
          stop = idx + 1
          len = chomp ? (idx > pos && s.getbyte(idx - 1) == 13 ? idx - 1 - pos : idx - pos) : stop - pos
        else
          stop = size
          len = stop - pos
        end
        lines << s.byteslice(pos, len)
        pos = stop
        n += 1
      end
      @pos = pos
      @lineno += n
      return lines
    end
    __check_readable
    args = no_sep ? [] : (no_lim ? [sep] : [sep, limit])
    sep, limit = __line_args(args)
    raise ArgumentError, "invalid limit: 0 for readlines" if limit == 0
    lines = []
    while (line = __getline(sep, limit, chomp))
      @lineno += 1
      lines << line
    end
    lines
  end

  # -- writing -------------------------------------------------------------

  def write(obj = (no_arg = true; nil), *rest)
    return 0 if no_arg
    s = @string
    if @writable && s && !s.frozen?
      if rest.empty?
        return __write(obj)
      else
        total = __write(obj)
        i = 0
        n = rest.size
        while i < n
          total += __write(rest[i])
          i += 1
        end
        return total
      end
    end
    __check_writable
    0
  end

  def syswrite(obj)
    write(obj)
  end

  def write_nonblock(obj, exception: true)
    write(obj)
  end

  # these go through #write, which a subclass or the object may have its own of
  def <<(obj)
    write(obj)
    self
  end

  def print(obj = (no_arg = true; $_), *rest)
    write(obj)
    unless rest.empty?
      rest.each do |o|
        write($,) if $,
        write(o)
      end
    end
    write($\) if $\
    nil
  end

  def printf(fmt, *args)
    write(format(fmt, *args))
    nil
  end

  def putc(c)
    __check_writable
    s = c.is_a?(String) ? c[0] : (__to_int(c) & 0xff).chr
    __write(s)
    c
  end

  def puts(obj = (no_arg = true; nil), *rest)
    if no_arg
      write("\n")
    elsif !rest.empty?
      __puts_ary([obj, *rest], [])
    elsif String === obj
      __puts_line(obj)
    else
      __puts_ary([obj], [])
    end
    nil
  end

  def truncate(length)
    __check_writable
    length = __to_int(length)
    raise Errno::EINVAL, "negative length" if length < 0
    size = @string.bytesize
    if length < size
      @string.replace(@string.byteslice(0, length))
    elsif length > size
      @string << ("\0" * (length - size))
    end
    0
  end

  private

  def __setup(string, mode, opts, default_string)
    if opts.key?(:mode)
      raise ArgumentError, "mode specified twice" if mode && opts[:mode]
      mode ||= opts[:mode]
    end
    if opts[:binmode] && opts[:textmode]
      raise ArgumentError, "both textmode and binmode specified"
    end
    if string.nil?
      string = (+"").force_encoding(Encoding.default_external)
    else
      string = __to_str(string)
    end
    mode = __to_str(mode) if mode && !mode.is_a?(Integer)
    if mode.is_a?(String)
      parts = mode.split(":", 3)
      acc_part = parts[0].to_s
      if parts.size > 1 && (opts[:encoding] || opts[:external_encoding] || opts[:internal_encoding])
        raise ArgumentError, "encoding specified twice"
      end
      if (acc_part.include?("b") || acc_part.include?("t")) && (opts.key?(:binmode) || opts.key?(:textmode))
        raise ArgumentError, "binmode/textmode specified twice"
      end
    end
    readable, writable, append, truncate = __mode(mode, string)
    if writable && string.frozen?
      raise Errno::EACCES
    end
    if truncate
      raise FrozenError, "can't modify frozen String" if string.frozen?
      enc = string.encoding
      string.replace("")
      string.force_encoding(enc)
    end
    @string = string
    @pos = 0
    @lineno = 0
    @readable = @readable_mode = readable
    @writable = @writable_mode = writable
    @append = append
    @encoding = nil
    if opts[:encoding]
      set_encoding(opts[:encoding])
    elsif opts[:external_encoding]
      set_encoding(opts[:external_encoding])
    elsif mode.is_a?(String) && mode.include?(":")
      enc_part = mode.split(":", 3)[1]
      set_encoding(enc_part) if enc_part && !enc_part.empty?
    end
    binmode if opts[:binmode] || (mode.is_a?(String) && mode.split(":").first.to_s.include?("b"))
  end

  def __mode(mode, string)
    case mode
    when nil
      string.frozen? ? [true, false, false, false] : [true, true, false, false]
    when Integer
      acc = mode & 3
      readable = acc == File::RDONLY || acc == File::RDWR
      writable = acc == File::WRONLY || acc == File::RDWR
      [readable, writable, (mode & File::APPEND) != 0, (mode & File::TRUNC) != 0]
    else
      m = mode.split(":").first.to_s.delete("bt")
      case m
      when "r" then [true, false, false, false]
      when "r+" then [true, true, false, false]
      when "w" then [false, true, false, true]
      when "w+" then [true, true, false, true]
      when "a" then [false, true, true, false]
      when "a+" then [true, true, true, false]
      else raise ArgumentError, "invalid access mode #{mode}"
      end
    end
  end

  def __check_open
    raise IOError, "not opened" if @string.nil?
  end

  def __check_readable
    raise IOError, "not opened for reading" if @string.nil? || !@readable
  end

  def __check_writable
    raise IOError, "not opened for writing" if @string.nil? || !@writable
    raise IOError, "not modifiable string" if @string.frozen?
  end

  def __to_str(obj)
    return obj if obj.is_a?(String)
    if obj.respond_to?(:to_str)
      s = obj.to_str
      return s if s.is_a?(String)
    end
    raise TypeError, "no implicit conversion of #{obj.nil? ? 'nil' : obj.class} into String"
  end

  def __to_int(obj)
    return obj if obj.is_a?(Integer)
    if obj.respond_to?(:to_int)
      i = obj.to_int
      return i if i.is_a?(Integer)
    end
    raise TypeError, "no implicit conversion of #{obj.nil? ? 'nil' : obj.class} into Integer"
  end

  def __binary?
    enc = external_encoding
    enc == Encoding::BINARY || enc == Encoding::US_ASCII
  end

  # length in bytes of the character starting at byte position pos
  def __char_len(pos)
    return 1 if __binary?
    enc = external_encoding
    if enc && enc != Encoding::UTF_8 && defined?(Encoding::Converter) && Encoding::Converter.respond_to?(:__char_len)
      return Encoding::Converter.__char_len(@string, pos, enc.name)
    end
    __utf8_len(@string, pos, @string.getbyte(pos), @string.bytesize)
  end

  # The bytes of the character at pos, whose first is b; 1 when it is not
  # valid (too long a form, a surrogate, past U+10FFFF). One the String's end
  # cuts off is the bytes there are.
  def __utf8_len(s, pos, b, size)
    if b < 0xc2 || b > 0xf4
      1
    elsif b < 0xe0
      pos + 2 <= size && (s.getbyte(pos + 1) & 0xc0) == 0x80 ? 2 : 1
    else
      n = b < 0xf0 ? 3 : 4
      left = size - pos
      return 1 if left == 1
      b1 = s.getbyte(pos + 1)
      return 1 if b1 < (b == 0xe0 ? 0xa0 : b == 0xf0 ? 0x90 : 0x80) || b1 > (b == 0xed ? 0x9f : b == 0xf4 ? 0x8f : 0xbf)
      return 2 if left == 2
      return 1 if (s.getbyte(pos + 2) & 0xc0) != 0x80
      return left < n ? 3 : n if n == 3 || left == 3
      (s.getbyte(pos + 3) & 0xc0) == 0x80 ? 4 : 1
    end
  end

  # str in the encoding enc, or str itself when it cannot be converted or
  # need not be (rb_str_conv_enc).
  def __conv(str, enc)
    from = str.encoding
    return str if from == enc || enc == Encoding::BINARY
    if str.ascii_only?
      return str if enc.ascii_compatible?
      str = str.dup.force_encoding(Encoding::UTF_8) if from == Encoding::BINARY
    elsif from == Encoding::BINARY || from == Encoding::US_ASCII
      return str
    end
    str.encode(enc) rescue str
  end

  # strio_write
  def __write(str)
    str = str.to_s unless String === str
    dst = @string
    pos = @pos
    size = dst.bytesize
    from = str.encoding
    enc = @encoding || dst.encoding
    if from != enc && enc != Encoding::BINARY && enc != Encoding::US_ASCII && !(str.ascii_only? && enc.ascii_compatible?)
      conv = __conv(str, enc)
      if conv.equal?(str) && !str.empty? && from != Encoding::BINARY && from != Encoding::US_ASCII
        raise Encoding::CompatibilityError, "incompatible character encodings: #{enc} and #{from}"
      end
      str = conv
    end
    len = str.bytesize # before: str may be dst
    return 0 if len == 0
    pos = size if @append
    if pos == size
      if from == enc || enc != Encoding::BINARY && from != Encoding::BINARY
        dst << str
      else
        __splice_bytes(size, 0, str)
      end
    elsif pos > size
      __splice_bytes(size, 0, ("\0" * (pos - size)).b << str.b)
    else
      rem = size - pos
      __splice_bytes(pos, len < rem ? len : rem, str)
    end
    @pos = pos + len
    len
  end

  def __unget(str)
    return nil if str.empty?
    raise IOError, "not modifiable string" if @string.frozen?
    len = str.bytesize
    size = @string.bytesize
    if @pos > size
      target = @pos - len
      if target >= size
        __splice_bytes(size, 0, ("\0" * (target - size)).b << str.b)
        @pos = target
      elsif target >= 0
        __splice_bytes(target, size - target, str)
        @pos = target
      else
        __splice_bytes(0, size, str)
        @pos = 0
      end
      return nil
    end
    if len > @pos
      __splice_bytes(0, @pos, str)
      @pos = 0
    else
      @pos -= len
      __splice_bytes(@pos, len, str)
    end
    nil
  end

  def __puts_line(s)
    b = s.getbyte(-1)
    if b.nil?
      write("\n")
    elsif (b == 10 || b == 0) && s.end_with?(s.encoding.ascii_compatible? ? "\n" : "\n".encode(s.encoding))
      write(s)
    else
      write(s, "\n")
    end
  end

  def __puts_ary(objs, seen)
    objs.each do |obj|
      if obj.is_a?(Array)
        if seen.include?(obj.object_id)
          write("[...]", "\n")
        else
          __puts_ary(obj, seen + [obj.object_id])
        end
        next
      end
      if obj.respond_to?(:to_ary) && !obj.is_a?(String)
        ary = obj.to_ary
        if ary.is_a?(Array)
          __puts_ary(ary, seen)
          next
        end
      end
      s = obj.nil? ? "" : obj.to_s
      s = s.is_a?(String) ? s : ::Kernel.instance_method(:to_s).bind_call(obj)
      __puts_line(s)
    end
  end

  def __line_args(args)
    raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 0..2)" if args.size > 2
    sep = $/
    limit = nil
    case args.size
    when 1
      a = args[0]
      if a.nil?
        sep = nil
      elsif a.is_a?(String)
        sep = a
      elsif a.is_a?(Integer) || (a.respond_to?(:to_int) && !a.respond_to?(:to_str))
        limit = __to_int(a)
      else
        sep = __to_str(a)
      end
    when 2
      sep = args[0].nil? ? nil : __to_str(args[0])
      limit = args[1].nil? ? nil : __to_int(args[1])
    end
    limit = nil if limit && limit < 0
    if sep && @string && sep.encoding != (enc = external_encoding) && !(sep.ascii_only? && (sep.empty? || enc.ascii_compatible?))
      raise ArgumentError, "encoding mismatch: #{enc} IO with #{sep.encoding} RS" unless sep.equal?($/)
      sep = "\n".encode(enc)
    end
    [sep, limit]
  end

  def __gets_slow(args, chomp)
    sep, limit = __line_args(args)
    line = __getline(sep, limit, chomp)
    @lineno += 1 if line
    line
  end

  # strio_getline: the separator is looked for as bytes, within the limit
  def __getline(sep, limit, chomp)
    s = @string
    size = s.bytesize
    start = @pos
    return nil if start >= size
    enc = external_encoding
    return (+"").force_encoding(enc) if limit == 0
    return __getparagraph(limit, chomp) if sep == ""
    stop = limit ? __limit_end(start, limit) : size
    cut = 0
    if sep
      n = sep.bytesize
      idx = if limit
              i = s.byteslice(start, stop - start).b.byteindex(sep.b)
              i && start + i
            else
              s.b.byteindex(sep.b, start)
            end
      if idx && n > 1 && !enc.ascii_compatible?
        # UTF-16 and UTF-32: a separator is whole characters from start
        bytes = s.b
        while idx && (idx - start) % n != 0
          idx = bytes.byteindex(sep.b, idx + 1)
          idx = nil if idx && idx + n > stop
        end
      end
      if idx
        stop = idx + n
        if chomp
          cut = n
          cut = 2 if n == 1 && idx > start && s.getbyte(idx - 1) == 13
        end
      end
    end
    line = s.byteslice(start, stop - start - cut)
    @pos = stop
    line.force_encoding(enc)
  end

  # where limit bytes from start end, the last character whole
  def __limit_end(start, limit)
    size = @string.bytesize
    target = start + limit
    return size if target >= size
    return target if __binary?
    while start < target
      n = __char_len(start)
      start += n > 0 ? n : 1
    end
    start > size ? size : start
  end

  # gets(""): newlines before the paragraph are skipped, all of those after it
  # too, and only the text counts for the limit. Port of: stringio.c
  # (strio_getline).
  def __getparagraph(limit, chomp)
    str = @string
    size = str.bytesize
    start = @pos
    start += 1 while start < size && str.getbyte(start) == 10
    if start >= size
      @pos = start
      return nil
    end
    stop = limit ? __limit_end(start, limit) : size
    cut = 0
    idx = (limit ? str.byteslice(start, stop - start) : str).b.byteindex("\n\n", limit ? 0 : start)
    if idx
      stop = (limit ? start + idx : idx) + 2
      cut = 2 if chomp
    end
    line = str.byteslice(start, stop - start - cut)
    stop += 1 while stop < size && str.getbyte(stop) == 10
    @pos = stop
    line.force_encoding(external_encoding) if external_encoding
    line
  end

  # the bytes of str replace len bytes at pos, wherever the characters are
  # (MRI's StringIO copies bytes; String#bytesplice checks boundaries)
  # as bytes, wherever the characters are and whatever the encodings
  def __splice_bytes(pos, len, str)
    @string.__send__(:__oruby_raw_bytesplice, pos, len, str.equal?(@string) ? str.dup : str)
  end
end
