module SecureRandom
  VERSION = "0.4.1"

  extend Random::Formatter

  def self.random_bytes(n = nil)
    n = n ? n.to_int : 16
    bytes(n)
  end
end
