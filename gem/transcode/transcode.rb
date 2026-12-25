class String
  def encode(*args, **opts)
    r = __transcode(args, opts)
    r.equal?(self) ? dup : r
  end

  def encode!(*args, **opts)
    raise FrozenError, "can't modify frozen String: #{inspect}" if frozen?
    r = __transcode(args, opts)
    unless r.equal?(self)
      enc = r.encoding
      replace(r)
      force_encoding(enc)
    end
    self
  end

  # MRI's str_transcode0: self when nothing is to be done, else a new String
  def __transcode(args, opts)
    if args.size > 2
      raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 0..2)"
    end
    if args.size == 1 && opts.empty? && args[0].is_a?(Hash)
      opts = args.pop
    end
    flags, rep = Encoding::Converter.__econv_opts(opts)
    explicitly_invalid_replace = true
    if args.empty?
      to = Encoding.default_internal
      if to.nil?
        return self if flags == 0
        to = encoding
      end
      explicitly_invalid_replace = false if flags & Encoding::Converter::INVALID_MASK == 0
      flags |= Encoding::Converter::INVALID_REPLACE | Encoding::Converter::UNDEF_REPLACE
    else
      to = args[0]
    end
    denc, dname = Encoding::Converter.__enc_arg(to)
    if args.size < 2
      senc = encoding
      sname = senc.name
    else
      senc, sname = Encoding::Converter.__enc_arg(args[1])
    end
    str = self
    decorators = Encoding::Converter::XML_TEXT_DECORATOR | Encoding::Converter::XML_ATTR_CONTENT_DECORATOR |
                 Encoding::Converter::XML_ATTR_QUOTE_DECORATOR | 0x00007f00
    if flags & decorators == 0
      if senc && senc.equal?(denc)
        if flags & Encoding::Converter::INVALID_MASK != 0 && explicitly_invalid_replace
          source = encoding.equal?(senc) ? self : dup.force_encoding(senc)
          return source.scrub(rep)
        end
        return args.size < 2 ? self : dup.force_encoding(denc)
      end
      if senc && denc && senc.ascii_compatible? && denc.ascii_compatible? && ascii_only?
        return dup.force_encoding(denc)
      end
      return (args.size < 2 ? self : dup.force_encoding(denc)) if sname.casecmp?(dname)
    else
      if senc && denc && !senc.ascii_compatible? && !denc.ascii_compatible?
        str = dup.force_encoding(senc).encode(Encoding::UTF_8)
        senc = Encoding::UTF_8
        sname = "UTF-8"
      end
      sname = dname = "" if sname.casecmp?(dname)
    end
    fallback = opts[:fallback]
    ec = Encoding::Converter.__open(sname, dname, flags, rep)
    src = str.b
    dst = String.new
    loop do
      status = ec.primitive_convert(src, dst, nil, nil, 0)
      case status
      when :finished then break
      when :undefined_conversion
        raise ec.last_error if fallback.nil?
        char = ec.last_error.error_char
        r = case fallback
            when Hash then fallback[char]
            when Proc, Method then fallback.call(char)
            else fallback.respond_to?(:[]) ? fallback[char] : nil
            end
        raise ec.last_error if r.nil?
        unless r.is_a?(String)
          raise TypeError, "no implicit conversion of #{r.class} into String" unless r.respond_to?(:to_str)
          r = r.to_str
        end
        ec.insert_output(r)
      else
        raise ec.last_error
      end
    end
    dst.force_encoding(denc || Encoding::BINARY)
  end
  private :__transcode

  alias __mrb_scrub scrub
  def scrub(rep = nil, &block)
    enc = encoding
    return __mrb_scrub(rep, &block) if enc.equal?(Encoding::UTF_8) || enc.equal?(Encoding::BINARY)
    spans = Encoding::Converter.__invalid_spans(b, enc.name)
    return dup if spans.nil? || spans.empty?
    if rep.nil? && !block
      rep = Encoding::Converter.__unicode?(enc) ? "�".encode(enc) : "?".encode(enc)
    end
    bytes = b
    out = String.new
    pos = 0
    spans.each_slice(2) do |start, len|
      out << bytes.byteslice(pos, start - pos)
      bad = bytes.byteslice(start, len).force_encoding(enc)
      out << (block ? block.call(bad) : rep).b
      pos = start + len
    end
    out << bytes.byteslice(pos, bytes.bytesize - pos)
    out.force_encoding(enc)
  end

  def scrub!(rep = nil, &block)
    r = scrub(rep, &block)
    return self if r.bytesize == bytesize && r == self  # nothing to replace: no modification
    enc = r.encoding
    replace(r)
    force_encoding(enc)
  end

  alias __enc_valid_encoding? valid_encoding?
  def valid_encoding?
    enc = encoding
    return __enc_valid_encoding? if enc.equal?(Encoding::UTF_8) || enc.equal?(Encoding::BINARY) || enc.equal?(Encoding::US_ASCII)
    return true if enc.dummy?
    spans = Encoding::Converter.__invalid_spans(b, enc.name)
    spans.nil? || spans.empty?
  end
end
