class Dir
  def self.foreach(path, encoding: nil)
    unless block_given?
      return encoding ? to_enum(:foreach, path, encoding: encoding) : to_enum(:foreach, path)
    end
    entries(path, encoding: encoding).each { |name| yield name }
    nil
  end

  def self.each_child(path, encoding: nil)
    unless block_given?
      return encoding ? to_enum(:each_child, path, encoding: encoding) : to_enum(:each_child, path)
    end
    children(path, encoding: encoding).each { |name| yield name }
    nil
  end

  def each
    return to_enum(:each) unless block_given?
    rewind if tell != 0
    while (name = read)
      yield name
    end
    self
  end

  def each_child
    return to_enum(:each_child) unless block_given?
    rewind if tell != 0
    while (name = read)
      yield name unless name == "." || name == ".."
    end
    self
  end
end
