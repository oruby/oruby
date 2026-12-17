require 'fileutils'
class Dir
  def self.tmpdir
    [ENV["TMPDIR"], ENV["TMP"], ENV["TEMP"], __systmpdir, "/tmp", "."].each do |d|
      next if d.nil? || d.empty?
      return File.expand_path(d) if File.directory?(d) && File.writable?(d)
    end
    "."
  end

  def self.mktmpdir(prefix_suffix = nil, tmpdir = nil, **)
    prefix, suffix = case prefix_suffix
                     when nil then ["d", ""]
                     when String then [prefix_suffix, ""]
                     when Array then [prefix_suffix[0].to_s, prefix_suffix[1].to_s]
                     else raise ArgumentError, "unexpected prefix_suffix: #{prefix_suffix.inspect}"
                     end
    prefix = prefix.delete("/\\")
    suffix = suffix.delete("/\\")
    t = Time.now.strftime("%Y%m%d") rescue Time.now.to_i.to_s
    # as MRI's Dir::Tmpname.create: a random name made with Dir.mkdir,
    # another one while the name is taken
    base = tmpdir || self.tmpdir
    n = nil
    begin
      path = File.join(base, "#{prefix}#{t}-#{$$}-#{rand(0x100000000).to_s(36)}#{n ? "-#{n}" : ''}#{suffix}")
      mkdir(path, 0700)
    rescue Errno::EEXIST
      n = (n || 0) + 1
      retry if n < 10000
      raise
    end
    if block_given?
      begin
        yield path.dup
      ensure
        FileUtils.remove_entry(path, true)
      end
    else
      path
    end
  end
end
