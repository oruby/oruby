module XXhash
  def self.xxh32_stream(io, seed = 0, chunk_size = 32768)
    h = StreamingHash32.new(seed)
    while (chunk = io.read(chunk_size))
      h.update(chunk)
    end
    h.digest
  end

  def self.xxh64_stream(io, seed = 0, chunk_size = 32768)
    h = StreamingHash64.new(seed)
    while (chunk = io.read(chunk_size))
      h.update(chunk)
    end
    h.digest
  end
end
