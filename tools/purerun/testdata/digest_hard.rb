require "digest"
require "tmpdir"

TMP_DIG = Dir.mktmpdir("oruby-digest-hard-")
at_exit { FileUtils.remove_entry(TMP_DIG) if File.exist?(TMP_DIG) }

FOX = "The quick brown fox jumps over the lazy dog"

# --- MD5 vectors ---
t("MD5: empty hexdigest") { Digest::MD5.hexdigest("") }
t("MD5: abc hexdigest") { Digest::MD5.hexdigest("abc") }
t("MD5: fox hexdigest") { Digest::MD5.hexdigest(FOX) }
t("MD5: binary bytes") { Digest::MD5.hexdigest("\x00\xFF".b) }
t("MD5: UTF-8 string") { Digest::MD5.hexdigest("héllo 🌍") }
t("MD5: base64digest") { Digest::MD5.base64digest("abc") }
t("MD5: digest returns ASCII-8BIT of length 16") {
  d = Digest::MD5.digest("abc")
  [d.encoding.name, d.bytesize]
}
t("MD5: digest_length and block_length") {
  d = Digest::MD5.new
  [d.digest_length, d.length, d.size, d.block_length]
}

# --- SHA1 vectors ---
t("SHA1: empty hexdigest") { Digest::SHA1.hexdigest("") }
t("SHA1: abc hexdigest") { Digest::SHA1.hexdigest("abc") }
t("SHA1: fox hexdigest") { Digest::SHA1.hexdigest(FOX) }
t("SHA1: base64digest") { Digest::SHA1.base64digest("abc") }
t("SHA1: digest_length and block_length") {
  d = Digest::SHA1.new
  [d.digest_length, d.block_length]
}

# --- SHA256 vectors ---
t("SHA256: empty hexdigest") { Digest::SHA256.hexdigest("") }
t("SHA256: abc hexdigest") { Digest::SHA256.hexdigest("abc") }
t("SHA256: fox hexdigest") { Digest::SHA256.hexdigest(FOX) }
t("SHA256: binary bytes") { Digest::SHA256.hexdigest("\x00\xFF".b) }
t("SHA256: UTF-8 string") { Digest::SHA256.hexdigest("héllo 🌍") }
t("SHA256: base64digest") { Digest::SHA256.base64digest("abc") }
t("SHA256: digest returns ASCII-8BIT of length 32") {
  d = Digest::SHA256.digest("abc")
  [d.encoding.name, d.bytesize]
}
t("SHA256: digest_length and block_length") {
  d = Digest::SHA256.new
  [d.digest_length, d.block_length]
}

# --- SHA384 / SHA512 / SHA2 ---
t("SHA384: empty hexdigest") { Digest::SHA384.hexdigest("") }
t("SHA384: abc hexdigest") { Digest::SHA384.hexdigest("abc") }
t("SHA384: digest_length and block_length") {
  d = Digest::SHA384.new
  [d.digest_length, d.block_length]
}
t("SHA512: empty hexdigest") { Digest::SHA512.hexdigest("") }
t("SHA512: abc hexdigest") { Digest::SHA512.hexdigest("abc") }
t("SHA512: base64digest") { Digest::SHA512.base64digest("abc") }
t("SHA512: digest_length and block_length") {
  d = Digest::SHA512.new
  [d.digest_length, d.block_length]
}
t("SHA2: default 256") { Digest::SHA2.new.hexdigest == Digest::SHA256.hexdigest("") }
t("SHA2: 256 matches SHA256") { Digest::SHA2.new(256).update("abc").hexdigest == Digest::SHA256.hexdigest("abc") }
t("SHA2: 384 matches SHA384") { Digest::SHA2.new(384).update("abc").hexdigest == Digest::SHA384.hexdigest("abc") }
t("SHA2: 512 matches SHA512") { Digest::SHA2.new(512).update("abc").hexdigest == Digest::SHA512.hexdigest("abc") }
t("SHA2: invalid bitlen raises ArgumentError") { Digest::SHA2.new(123) }

# --- Streaming instance API ---
t("update: incremental matches one-shot MD5") {
  d = Digest::MD5.new
  d.update("a")
  d.update("bc")
  d.hexdigest == Digest::MD5.hexdigest("abc")
}
t("<<: chaining returns self") {
  d = Digest::SHA256.new
  r = (d << "a" << "b" << "c")
  [r.equal?(d), d.hexdigest == Digest::SHA256.hexdigest("abc")]
}
t("hexdigest: non-destructive on instance") {
  d = Digest::SHA256.new
  d << "a"
  h1 = d.hexdigest
  d << "b"
  h2 = d.hexdigest
  [h1 == Digest::SHA256.hexdigest("a"), h2 == Digest::SHA256.hexdigest("ab")]
}
t("hexdigest!: resets state after returning") {
  d = Digest::SHA256.new
  d << "abc"
  h1 = d.hexdigest!
  h2 = d.hexdigest
  [h1 == Digest::SHA256.hexdigest("abc"), h2 == Digest::SHA256.hexdigest("")]
}
t("digest!: resets state after returning") {
  d = Digest::MD5.new
  d << "abc"
  b1 = d.digest!
  h2 = d.hexdigest
  [Digest.hexencode(b1) == Digest::MD5.hexdigest("abc"), h2 == Digest::MD5.hexdigest("")]
}
t("base64digest!: resets state after returning") {
  d = Digest::SHA1.new
  d << "abc"
  b1 = d.base64digest!
  h2 = d.hexdigest
  [b1 == Digest::SHA1.base64digest("abc"), h2 == Digest::SHA1.hexdigest("")]
}
t("reset: returns self and clears state") {
  d = Digest::SHA256.new
  d << "data"
  r = d.reset
  [r.equal?(d), d.hexdigest == Digest::SHA256.hexdigest("")]
}
t("dup: branches independent mid-stream state") {
  d1 = Digest::SHA256.new
  d1 << "ab"
  d2 = d1.dup
  d1 << "c"
  d2 << "d"
  [d1.hexdigest == Digest::SHA256.hexdigest("abc"), d2.hexdigest == Digest::SHA256.hexdigest("abd")]
}
t("clone: branches independent state") {
  d1 = Digest::MD5.new
  d1 << "foo"
  d2 = d1.clone
  d2 << "bar"
  [d1.hexdigest == Digest::MD5.hexdigest("foo"), d2.hexdigest == Digest::MD5.hexdigest("foobar")]
}
t("to_s: equals hexdigest") {
  d = Digest::SHA256.new
  d << "abc"
  d.to_s == d.hexdigest
}
t("hexdigest: with arg on instance") {
  d = Digest::SHA256.new
  d << "ignored"
  d.hexdigest("abc") == Digest::SHA256.hexdigest("abc")
}
t("update: chunked large input matches one-shot") {
  data = "0123456789" * 500
  d = Digest::SHA256.new
  0.step(data.bytesize - 1, 73) { |i| d.update(data.byteslice(i, 73)) }
  d.hexdigest == Digest::SHA256.hexdigest(data)
}

# --- Equality / inspect / hexencode / file ---
t("==: two instances with same digest equal") {
  (Digest::MD5.new << "abc") == (Digest::MD5.new << "ab" << "c")
}
t("==: instance with different digest not equal") {
  (Digest::MD5.new << "abc") == (Digest::MD5.new << "xyz")
}
t("==: instance equals matching hex string") {
  (Digest::MD5.new << "abc") == Digest::MD5.hexdigest("abc")
}
t("==: instance does not equal wrong hex string") {
  (Digest::MD5.new << "abc") == "0" * 32
}
t("hexencode: empty string") { Digest.hexencode("") }
t("hexencode: binary bytes") { Digest.hexencode("\x00\x0F\xAB\xFF".b) }
t("hexencode: ASCII string") { Digest.hexencode("Hi") }
t("inspect: MD5 includes hex digest") {
  d = Digest::MD5.new << "abc"
  d.inspect.include?(d.hexdigest)
}
t("inspect: SHA256 includes class name") {
  Digest::SHA256.new.inspect.include?("SHA256")
}
t("file: SHA256 matches content digest") {
  p = File.join(TMP_DIG, "f1")
  File.binwrite(p, "file content\n")
  Digest::SHA256.file(p).hexdigest == Digest::SHA256.hexdigest("file content\n")
}
t("file: MD5 empty file") {
  p = File.join(TMP_DIG, "empty")
  File.binwrite(p, "")
  Digest::MD5.file(p).hexdigest == Digest::MD5.hexdigest("")
}
t("file: instance method updates from file") {
  p = File.join(TMP_DIG, "f2")
  File.binwrite(p, "bc")
  d = Digest::SHA256.new << "a"
  d.file(p)
  d.hexdigest == Digest::SHA256.hexdigest("abc")
}
t("chain: update dup hexdigest!") {
  d = Digest::SHA256.new
  d << "hello "
  h1 = d.dup.update("world").hexdigest
  h2 = d.update("ruby").hexdigest!
  h3 = d.hexdigest
  [h1 == Digest::SHA256.hexdigest("hello world"), h2 == Digest::SHA256.hexdigest("hello ruby"), h3 == Digest::SHA256.hexdigest("")]
}
t("MD5: empty digest length 16 binary") {
  d = Digest::MD5.digest("")
  [d.encoding.name, d.bytesize]
}
t("SHA1: empty digest length 20 binary") {
  d = Digest::SHA1.digest("")
  [d.encoding.name, d.bytesize]
}
t("SHA384: empty digest length 48 binary") {
  d = Digest::SHA384.digest("")
  [d.encoding.name, d.bytesize]
}
t("SHA512: empty digest length 64 binary") {
  d = Digest::SHA512.digest("")
  [d.encoding.name, d.bytesize]
}
