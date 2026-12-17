# Process-wide hash salt to resist hash collision / DoS attacks (CVE-2011-4815)
module Kernel
  # Go's OS-seeded generator (Random.__boot_seed): mruby's own Random, the
  # only one before 40_random.rb, gave many processes the same salt
  @__hash_salt = begin
    (Random.__boot_seed.unpack1("Q") & 0x3fff_ffff_ffff_ffff) | 1
  rescue NoMethodError
    Random.rand(1..0x3fff_ffff_ffff_ffff) rescue 0x5a5a5a5a_5a5a5a5a
  end

  def self.__hash_salt
    @__hash_salt
  end

  alias __orig_hash hash
  def hash
    __orig_hash ^ Kernel.__hash_salt
  end
end

[Integer, Float, Rational, Complex, String, Regexp].each do |mod|
  next unless mod.respond_to?(:instance_methods) && mod.instance_methods(false).include?(:hash)
  mod.class_eval do
    alias __orig_hash hash
    def hash
      __orig_hash ^ Kernel.__hash_salt
    end
  end
end
