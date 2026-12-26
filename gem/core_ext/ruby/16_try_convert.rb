# Class.try_convert for core classes missing it in mruby
class Hash
  def self.try_convert(obj) = Kernel.__check_implicit(obj, Hash)
end

class String
  def self.try_convert(obj) = Kernel.__check_implicit(obj, String)
end

class Integer
  def self.try_convert(obj) = Kernel.__check_implicit(obj, Integer)
end

# $+ compiles to $~.__last_group
class MatchData
  def __last_group
    (size - 1).downto(1) do |i|
      v = self[i]
      return v unless v.nil?
    end
    nil
  end
end
