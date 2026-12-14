class File
  def self.open(*args, **kw, &block)
    f = new(*args, **kw)
    if block
      begin
        yield f
      ensure
        begin
          f.close
        rescue IOError => e
          raise unless e.message.include?("closed stream")
        end
      end
    else
      f
    end
  end
end

module Kernel
  def open(*args, **kw, &block)
    File.open(*args, **kw, &block)
  end
  module_function :open
end
