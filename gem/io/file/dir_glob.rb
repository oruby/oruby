class Dir
  # a NUL byte: a lone String pattern is MRI's old NUL-separated list, an
  # element of several a path name with a NUL in it
  def self.__oruby_glob_pattern(pat, single)
    pat = pat.to_path if !(String === pat) && pat.respond_to?(:to_path)
    pat = pat.to_str if !(String === pat) && pat.respond_to?(:to_str)
    raise TypeError, "no implicit conversion of #{pat.class} into String" unless String === pat
    if pat.include?("\0")
      raise ArgumentError, single ? "nul-separated glob pattern is deprecated" : "path name contains null byte"
    end
    pat
  end

  def self.__oruby_glob_run(pats, flags, base, sort, single)
    raise ArgumentError, "expected true or false as sort: #{sort.inspect}" unless true.equal?(sort) || false.equal?(sort)
    unless base.nil?
      base = base.path if Dir === base
      base = base.to_path if !(String === base) && base.respond_to?(:to_path)
      raise TypeError, "no implicit conversion of #{base.class} into String" unless String === base
      base = nil if base.empty?
    end
    out = []
    pats.each do |pat|
      pat = __oruby_glob_pattern(pat, single)
      enc = pat.encoding
      unless enc.respond_to?(:ascii_compatible?)
        # no Encoding support loaded: bytes in, bytes out
        out.concat(__oruby_glob(pat, flags, base, sort))
        next
      end
      raise Encoding::CompatibilityError, "incompatible character encodings: #{enc} and US-ASCII" unless enc.ascii_compatible?
      # the file system's names are UTF-8: a pattern in another encoding is
      # matched as UTF-8, the paths come back in its encoding
      conv = !pat.ascii_only? && enc != Encoding::UTF_8 && enc != Encoding::BINARY
      __oruby_glob(conv ? pat.encode(Encoding::UTF_8) : pat, flags, base, sort).each do |r|
        out << (conv ? r.force_encoding(Encoding::UTF_8).encode(enc) : r.force_encoding(enc))
      end
    end
    out
  end

  # MRI's dir_s_glob: flags positionally or as flags: (which wins)
  def self.glob(pattern, pflags = 0, flags: nil, base: nil, sort: true, &block)
    flags = pflags if flags.nil?
    unless Integer === flags
      raise TypeError, "no implicit conversion of #{flags.class} into Integer" unless flags.respond_to?(:to_int)
      flags = flags.to_int
    end
    r = __oruby_glob_run(Array === pattern ? pattern : [pattern], flags, base, sort, !(Array === pattern))
    return r unless block
    r.each(&block)
    nil
  end

  def self.[](*patterns, base: nil, sort: true)
    __oruby_glob_run(patterns, 0, base, sort, patterns.size == 1)
  end

  def self.mkdir(dirpath, permissions = 0777, perm: permissions, parents: false)
    unless true.equal?(parents) || false.equal?(parents)
      raise ArgumentError, "expected true or false as parents: #{parents.inspect}"
    end
    __oruby_mkdir(dirpath, perm, parents)
  end

  class << self
    def rmdir(dirpath, parents: false, ignore_non_empty: false)
      unless true.equal?(parents) || false.equal?(parents)
        raise ArgumentError, "expected true or false as parents: #{parents.inspect}"
      end
      unless true.equal?(ignore_non_empty) || false.equal?(ignore_non_empty) || ignore_non_empty == :parents
        raise ArgumentError, "expected true, false or :parents as ignore_non_empty: #{ignore_non_empty.inspect}"
      end
      __oruby_rmdir(dirpath, parents, ignore_non_empty)
    end
    alias delete rmdir
    alias unlink rmdir
  end
end
