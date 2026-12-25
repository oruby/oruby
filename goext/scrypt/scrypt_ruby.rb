module SCrypt
  class Password < String
    attr_reader :cost, :salt, :digest

    def self.create(secret, options = {}, **kw)
      opts = options.merge(kw)
      key_len = opts[:key_len] || 32
      salt = Engine.generate_salt(opts)
      new(Engine.hash_secret(secret.to_s, salt, key_len))
    end

    def initialize(raw_hash)
      parts = raw_hash.to_s.split("$")
      raise Errors::InvalidHash, "invalid scrypt hash" unless parts.length == 5
      @cost = "#{parts[0]}$#{parts[1]}$#{parts[2]}$"
      @salt = parts[3]
      @digest = parts[4]
      super(raw_hash.to_s)
    end

    def ==(secret)
      expected = Engine.hash_secret(secret.to_s, "#{@cost}#{@salt}", @digest.bytesize / 2)
      SCrypt.__secure_eql(to_s, expected)
    end
    alias is_password? ==
  end
end
