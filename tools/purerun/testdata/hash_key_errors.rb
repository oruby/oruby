# Hash key hash/eql? error propagation and Array subclass keys

class BadHash
  def hash
    raise "boom_hash"
  end
end

class BadEql
  def hash
    42
  end
  def eql?(other)
    raise "boom_eql"
  end
end

class NonIntHash
  def hash
    "not_an_int"
  end
end

class ToIntHashObj
  def to_int
    77
  end
end

class ToIntHash
  def hash
    ToIntHashObj.new
  end
  def eql?(other)
    other.is_a?(ToIntHash)
  end
end

class SubArr < Array
  attr_reader :tag
  def initialize(arr, tag)
    super(arr)
    @tag = tag
  end
  def hash
    @tag.hash
  end
  def eql?(other)
    other.is_a?(SubArr) && @tag == other.tag && super
  end
end

# 1. Errors raised by hash / eql? must propagate
[
  -> { { BadHash.new => 1 } },
  -> { { [BadHash.new] => 1 } },
  -> { h = {}; h[BadHash.new] },
  -> { h = {}; h[[BadHash.new]] },
  -> { h = { BadEql.new => 1 }; h[BadEql.new] },
  -> { h = { BadEql.new => 1 }; h.fetch(BadEql.new, :def) },
  -> { h = { BadEql.new => 1 }; h.key?(BadEql.new) },
  -> { h = { BadEql.new => 1 }; h.delete(BadEql.new) },
  -> { { [BadEql.new] => 1 }[[BadEql.new]] },
  -> { [BadHash.new, BadHash.new].uniq },
  -> { [BadEql.new, BadEql.new].uniq },
  -> { { NonIntHash.new => 1 } },
  -> { { [NonIntHash.new] => 1 } },
  -> { h = { 1 => 2 }; h[NonIntHash.new] },
].each_with_index do |fn, i|
  begin
    fn.call
    puts "#{i}: no error"
  rescue Exception => e
    puts "#{i}: #{e.class}: #{e.message}"
  end
end

# 2. Single-element uniq does not call hash
p [:uniq_single, [BadHash.new].uniq.size]

# 3. hash returning object with #to_int works
ht = { ToIntHash.new => :ok }
p [:to_int_hash, ht[ToIntHash.new]]

# 4. Array subclass with custom hash/eql?
s1 = SubArr.new([1, 2], :a)
s2 = SubArr.new([1, 2], :a)
s3 = SubArr.new([1, 2], :b)
hs = { s1 => :va, s3 => :vb }
p [:sub_arr, hs[s2], hs[s3], hs[[1, 2]]]

# 5. Array instance with singleton hash/eql?
sa = [1, 2]
def sa.hash; 99999; end
def sa.eql?(o); o.equal?(self); end
hsa = { sa => :singleton }
p [:singleton_arr, hsa[sa], hsa[[1, 2]]]
