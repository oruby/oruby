class IO
  def self.binread(*args)
    if args.length < 1 || args.length > 3
      raise ArgumentError, "wrong number of arguments (given #{args.length}, expected 1..3)"
    end
    name, length, offset = args
    offset ||= 0
    raise ArgumentError, "negative length #{length} given" if length && length < 0
    raise SystemCallError.new(22) if offset && offset < 0
    _binread(name, length, offset)
  end

  def self.binwrite(*args, **opts)
    if args.length < 2 || args.length > 3
      raise ArgumentError, "wrong number of arguments (given #{args.length}, expected 2..3)"
    end
    name, string, offset = args
    _binwrite(name, string, offset, opts)
  end

  def self.read(*args, **opts)
    if args.length < 1 || args.length > 3
      raise ArgumentError, "wrong number of arguments (given #{args.length}, expected 1..3)"
    end
    name, length, offset = args
    offset ||= 0
    raise ArgumentError, "negative offset #{offset} given" if offset && offset < 0
    raise ArgumentError, "negative length #{length} given" if length && length < 0
    if opts.key?(:open_args)
      oargs = opts[:open_args]
      oargs = [oargs] unless oargs.is_a?(Array)
      return File.open(name, *oargs) do |f|
        f.seek(offset) if offset && offset > 0
        length ? f.read(length) : f.read
      end
    end
    _read(name, length, offset, opts)
  end

  def self.write(*args, **opts)
    if args.length < 2 || args.length > 3
      raise ArgumentError, "wrong number of arguments (given #{args.length}, expected 2..3)"
    end
    name, string, offset = args
    _write(name, string, offset, opts)
  end
end
