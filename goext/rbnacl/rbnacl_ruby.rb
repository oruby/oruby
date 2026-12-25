module RbNaCl
  class SimpleBox
    def self.from_secret_key(key)
      new(SecretBox.new(key))
    end

    def self.from_keypair(public_key, private_key)
      new(Box.new(public_key, private_key))
    end

    def initialize(box)
      @box = box
    end

    def encrypt(message)
      nonce = Random.random_bytes(@box.nonce_bytes)
      nonce + @box.encrypt(nonce, message)
    end
    alias box encrypt

    def decrypt(ciphertext)
      nb = @box.nonce_bytes
      nonce = ciphertext.byteslice(0, nb)
      ct = ciphertext.byteslice(nb, ciphertext.bytesize - nb)
      @box.decrypt(nonce, ct)
    end
    alias open decrypt
  end
end
