# The Converter class of Encoding and String#encode, as in MRI, on the Go converter
# (transcode.go). Conversions go through UTF-8 unless one side is UTF-8;
# errors name the step of that path they happened in.

class Encoding
  class InvalidByteSequenceError
    attr_reader :source_encoding_name, :destination_encoding_name,
                :source_encoding, :destination_encoding,
                :error_bytes, :readagain_bytes

    def incomplete_input?
      @incomplete_input
    end
  end

  class UndefinedConversionError
    attr_reader :source_encoding_name, :destination_encoding_name,
                :source_encoding, :destination_encoding, :error_char
  end

  class ConverterNotFoundError
  end

  class Converter
    # [Encoding or nil, name] for an encoding argument: an Encoding, or
    # anything with to_str (an unknown name is kept, for the error)
    def self.__enc_arg(enc)
      return [enc, enc.name] if enc.is_a?(Encoding)
      unless enc.respond_to?(:to_str)
        raise TypeError, "no implicit conversion of #{enc.nil? ? 'nil' : enc.class} into String"
      end
      name = enc.to_str
      raise TypeError, "can't convert #{enc.class} to String" unless name.is_a?(String)
      e = __find(name)
      [e, e ? e.name : name]
    end

    # nil for an encoding pure's Strings cannot have (Big5)
    def self.__find(name)
      Encoding.find(name)
    rescue ArgumentError
      nil
    end

    def self.__not_found(src, dst)
      ConverterNotFoundError.new("code converter not found (#{src} to #{dst})")
    end

    # flags and replacement from the options of #new and String#encode
    def self.__econv_opts(opts)
      flags = 0
      return [0, nil] if opts.nil? || opts.empty?
      case opts[:invalid]
      when nil
      when :replace then flags |= INVALID_REPLACE
      else raise ArgumentError, "unknown value for invalid character option"
      end
      case opts[:undef]
      when nil
      when :replace then flags |= UNDEF_REPLACE
      else raise ArgumentError, "unknown value for undefined character option"
      end
      rep = nil
      if opts.key?(:replace)
        rep = opts[:replace]
        unless rep.nil?
          rep = rep.to_str if !rep.is_a?(String) && rep.respond_to?(:to_str)
          raise TypeError, "no implicit conversion of #{rep.class} into String" unless rep.is_a?(String)
        end
      end
      case opts[:xml]
      when nil
      when :text then flags |= XML_TEXT_DECORATOR | UNDEF_HEX_CHARREF
      when :attr then flags |= XML_ATTR_CONTENT_DECORATOR | XML_ATTR_QUOTE_DECORATOR | UNDEF_HEX_CHARREF
      else raise ArgumentError, "unexpected value for xml option#{": #{opts[:xml]}" if opts[:xml].is_a?(Symbol)}"
      end
      case opts[:newline]
      when nil
      when :universal then flags |= UNIVERSAL_NEWLINE_DECORATOR
      when :crlf then flags |= CRLF_NEWLINE_DECORATOR
      when :cr then flags |= CR_NEWLINE_DECORATOR
      when :lf then flags |= LF_NEWLINE_DECORATOR
      else raise ArgumentError, "unexpected value for newline option#{": #{opts[:newline]}" if opts[:newline].is_a?(Symbol)}"
      end
      flags |= UNIVERSAL_NEWLINE_DECORATOR if opts[:universal_newline]
      flags |= CRLF_NEWLINE_DECORATOR if opts[:crlf_newline]
      flags |= CR_NEWLINE_DECORATOR if opts[:cr_newline]
      flags |= LF_NEWLINE_DECORATOR if opts[:lf_newline]
      [flags, rep]
    end

    def self.__decorators(flags)
      {
        XML_TEXT_DECORATOR => "xml_text_escape",
        XML_ATTR_CONTENT_DECORATOR => "xml_attr_content_escape",
        XML_ATTR_QUOTE_DECORATOR => "xml_attr_quote",
        CRLF_NEWLINE_DECORATOR => "crlf_newline",
        CR_NEWLINE_DECORATOR => "cr_newline",
        LF_NEWLINE_DECORATOR => "lf_newline",
        UNIVERSAL_NEWLINE_DECORATOR => "universal_newline",
      }.select { |bit, _| flags & bit != 0 }.map { |_, name| name }
    end

    def self.__convpath(sname, dname, flags)
      steps = __path(sname, dname)
      raise __not_found(sname, dname) if steps.nil?
      steps.map { |step| step.map { |name| __find(name) || name } } + __decorators(flags)
    end

    def self.search_convpath(src, dst, **opts)
      _, sname = __enc_arg(src)
      _, dname = __enc_arg(dst)
      flags, = __econv_opts(opts)
      __convpath(sname, dname, flags)
    end

    def self.asciicompat_encoding(enc)
      e = if enc.is_a?(Encoding)
            enc
          else
            begin
              Encoding.find(enc.to_str)
            rescue ArgumentError
              nil
            end
          end
      return nil if e.nil?
      case e.name
      when "UTF-16BE", "UTF-16LE", "UTF-32BE", "UTF-32LE", "UTF-16", "UTF-32"
        Encoding::UTF_8
      when "ISO-2022-JP"
        Encoding.find("stateless-ISO-2022-JP")
      when "ISO-2022-JP-KDDI"
        Encoding.find("stateless-ISO-2022-JP-KDDI")
      end
    end

    # __open(sname, dname, flags, replacement): the converter String#encode
    # uses, names as String#encode resolves them ("" for decorators only)
    def self.__open(sname, dname, flags, rep = nil)
      ec = allocate
      ec.__send__(:__init, sname, dname, flags, rep)
      ec
    end

    def initialize(*args, **opts)
      if args.size < 2 || args.size > 3
        raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 2..3)"
      end
      src, dst, opt = args
      flags = 0
      rep = nil
      unless opt.nil?
        raise ArgumentError, "wrong number of arguments (given 4, expected 2..3)" unless opts.empty?
        raise TypeError, "no implicit conversion of #{opt.class} into Integer" unless opt.respond_to?(:to_int)
        flags = opt.to_int
      end
      unless opts.empty?
        f, rep = Converter.__econv_opts(opts)
        flags |= f
      end
      senc, sname = Converter.__enc_arg(src)
      denc, dname = Converter.__enc_arg(dst)
      raise Converter.__not_found(sname, dname) if senc && senc.equal?(denc)
      __init(sname, dname, flags, opts.key?(:replace) ? rep : nil, opts.key?(:replace))
    end

    def __init(sname, dname, flags, rep, rep_given = !rep.nil?)
      raise Converter.__not_found(sname, dname) unless __setup(sname, dname, flags)
      @source_encoding = sname.empty? ? nil : Converter.__find(sname)
      @destination_encoding = dname.empty? ? nil : Converter.__find(dname)
      @flags = flags
      self.replacement = rep if rep_given && !rep.nil?
    end
    private :__init

    attr_reader :source_encoding, :destination_encoding

    def inspect
      sname, dname, = __names
      desc = [:UNIVERSAL_NEWLINE, :CRLF_NEWLINE, :CR_NEWLINE, :LF_NEWLINE, :XML_TEXT, :XML_ATTR_CONTENT, :XML_ATTR_QUOTE]
             .select { |n| @flags & Converter.const_get(:"#{n}_DECORATOR") != 0 }.map { |n| n.to_s.downcase }.join(",")
      if !sname.empty? || !dname.empty?
        names = "#{@source_encoding&.name || sname} to #{@destination_encoding&.name || dname}"
        desc = desc.empty? ? names : "#{names} with #{desc}"
      elsif desc.empty?
        desc = "no-conversion"
      end
      "#<Encoding::Converter: #{desc}>"
    end

    def convpath
      sname, dname, = __names
      Converter.__convpath(sname, dname, @flags)
    end

    def replacement
      bytes, enc = __replacement
      bytes.force_encoding(Converter.__find(enc) || Encoding::BINARY)
    end

    def replacement=(str)
      str = str.to_str if !str.is_a?(String) && str.respond_to?(:to_str)
      raise TypeError, "no implicit conversion of #{str.nil? ? 'nil' : str.class} into String" unless str.is_a?(String)
      unless __set_replacement(str.b, str.encoding.name)
        raise UndefinedConversionError, "replacement character setup failed"
      end
      str
    end

    def primitive_convert(src, dst, dst_start = nil, dst_size = nil, opt = nil, partial_input: nil, after_output: nil)
      raise FrozenError, "can't modify frozen String: #{dst.inspect}" if dst.frozen?
      flags = 0
      if opt.is_a?(Integer)
        flags = opt
      elsif opt
        h = opt.to_hash
        partial_input = h[:partial_input] if partial_input.nil?
        after_output = h[:after_output] if after_output.nil?
      end
      flags |= PARTIAL_INPUT if partial_input
      flags |= AFTER_OUTPUT if after_output
      start = dst_start.nil? ? dst.bytesize : dst_start.to_int
      raise ArgumentError, "output_byteoffset too big" if start > dst.bytesize
      raise ArgumentError, "negative output_byteoffset" if start < 0
      size = dst_size.nil? ? -1 : dst_size.to_int
      raise ArgumentError, "negative output_bytesize" if dst_size && size < 0
      input = src.nil? ? nil : src.b
      status, consumed, out = __convert(input, size, flags)
      if src && consumed > 0
        enc = src.encoding
        src.replace(src.b.byteslice(consumed, src.bytesize - consumed))
        src.force_encoding(enc)
      end
      result = dst.b.byteslice(0, start) + out.b
      dst.replace(result)
      dst.force_encoding(@destination_encoding || Encoding::BINARY)
      status
    end

    def convert(str)
      str = str.to_str unless str.is_a?(String)
      src = str.b
      dst = String.new
      loop do
        status = primitive_convert(src, dst, nil, nil, PARTIAL_INPUT)
        case status
        when :source_buffer_empty then break
        when :finished then raise ArgumentError, "converter already finished"
        when :destination_buffer_full, :after_output then next
        else raise last_error
        end
      end
      dst
    end

    def finish
      dst = String.new
      loop do
        status = primitive_convert(nil, dst, nil, nil, 0)
        case status
        when :finished then break
        when :destination_buffer_full, :after_output then next
        else raise last_error
        end
      end
      dst
    end

    def insert_output(str)
      str = str.to_str unless str.is_a?(String)
      unless __insert(str.b, str.encoding.name)
        raise ArgumentError, "too big fallback string"
      end
      nil
    end

    def putback(max = nil)
      bytes = __putback(max.nil? ? -1 : max.to_int)
      bytes.force_encoding(@source_encoding || Encoding::BINARY)
      bytes
    end

    def primitive_errinfo
      info = __errinfo
      if info[3]
        info[3] = info[3].b
        info[4] = info[4].b
      end
      info
    end

    def last_error
      status, esrc, edst, ebytes, ragain = __errinfo
      sname, dname, *path = __names
      case status
      when :invalid_byte_sequence, :incomplete_input
        msg = if status == :incomplete_input
                "incomplete #{ebytes.dump} on #{esrc}"
              elsif ragain.empty?
                "#{ebytes.dump} on #{esrc}"
              else
                "#{ebytes.dump} followed by #{ragain.dump} on #{esrc}"
              end
        e = InvalidByteSequenceError.new(msg)
        e.instance_variable_set(:@error_bytes, ebytes.b)
        e.instance_variable_set(:@readagain_bytes, ragain.b)
        e.instance_variable_set(:@incomplete_input, status == :incomplete_input)
      when :undefined_conversion
        char = ebytes.dup.force_encoding(esrc) rescue ebytes
        dumped = esrc == "UTF-8" ? format("U+%04X", char.ord) : ebytes.dump
        msg = if esrc == sname && edst == dname
                "#{dumped} from #{esrc} to #{edst}"
              else
                "#{dumped} to #{edst} in conversion from #{([sname] + path).join(' to ')}"
              end
        e = UndefinedConversionError.new(msg)
        e.instance_variable_set(:@error_char, char)
      else
        return nil
      end
      e.instance_variable_set(:@source_encoding_name, esrc)
      e.instance_variable_set(:@destination_encoding_name, edst)
      e.instance_variable_set(:@source_encoding, Converter.__find(esrc))
      e.instance_variable_set(:@destination_encoding, Converter.__find(edst))
      e
    end
  end
end

class Encoding::Converter
  def self.__unicode?(enc)
    %w[UTF-8 UTF8-MAC UTF-16BE UTF-16LE UTF-32BE UTF-32LE UTF-16 UTF-32].include?(enc.name)
  end
end
