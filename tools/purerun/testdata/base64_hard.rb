require "base64"

ALL_BYTES = (0..255).map(&:chr).join.b
PLUS_SLASH = "\xFB\xEF\xFF".b

# --- encode64 / decode64 ---
t("encode64: empty string") { Base64.encode64("") }
t("encode64: 1 byte double padding") { Base64.encode64("a") }
t("encode64: 2 bytes single padding") { Base64.encode64("ab") }
t("encode64: 3 bytes no padding") { Base64.encode64("abc") }
t("encode64: wraps at 60 chars with newline") { Base64.encode64("a" * 45) }
t("encode64: wraps 46 bytes onto two lines") { Base64.encode64("a" * 46) }
t("encode64: binary bytes with + and /") { Base64.encode64(PLUS_SLASH) }
t("encode64: UTF-8 multibyte") { Base64.encode64("héllo 🌍") }
t("encode64: null bytes") { Base64.encode64("\x00\x00\x00".b) }
t("encode64: frozen input") { Base64.encode64("hello".freeze) }
t("encode64: output encoding is US-ASCII") { Base64.encode64("hi").encoding.name }

t("decode64: empty string") { Base64.decode64("") }
t("decode64: double padded") { Base64.decode64("YQ==\n") }
t("decode64: single padded") { Base64.decode64("YWI=\n") }
t("decode64: unpadded 3 bytes") { Base64.decode64("YWJj\n") }
t("decode64: ignores newlines and spaces") { Base64.decode64("Y W\n J j\r\n") }
t("decode64: ignores non-base64 chars") { Base64.decode64("!YWJj!") }
t("decode64: output encoding is ASCII-8BIT") { Base64.decode64("YQ==").encoding.name }
t("decode64: roundtrip all 256 byte values") { Base64.decode64(Base64.encode64(ALL_BYTES)) == ALL_BYTES }
t("decode64: roundtrip 1000 bytes") {
  data = ("xyz" * 334).byteslice(0, 1000).b
  Base64.decode64(Base64.encode64(data)) == data
}
t("decode64: roundtrip UTF-8 forced back") {
  s = "héllo 🌍"
  Base64.decode64(Base64.encode64(s)).force_encoding("UTF-8") == s
}

# --- strict_encode64 / strict_decode64 ---
t("strict_encode64: empty string") { Base64.strict_encode64("") }
t("strict_encode64: 1 byte double padding") { Base64.strict_encode64("a") }
t("strict_encode64: 2 bytes single padding") { Base64.strict_encode64("ab") }
t("strict_encode64: 3 bytes no padding") { Base64.strict_encode64("abc") }
t("strict_encode64: no newline for long input") {
  enc = Base64.strict_encode64("a" * 100)
  [!enc.include?("\n"), enc.length]
}
t("strict_encode64: emits + and /") { Base64.strict_encode64(PLUS_SLASH) }
t("strict_encode64: output encoding is US-ASCII") { Base64.strict_encode64("hi").encoding.name }

t("strict_decode64: empty string") { Base64.strict_decode64("") }
t("strict_decode64: valid strings") {
  [Base64.strict_decode64("YQ=="), Base64.strict_decode64("YWI="), Base64.strict_decode64("YWJj")]
}
t("strict_decode64: rejects newline") { Base64.strict_decode64("YWJj\n") }
t("strict_decode64: rejects space") { Base64.strict_decode64("YW Jj") }
t("strict_decode64: rejects invalid char") { Base64.strict_decode64("YWJ!") }
t("strict_decode64: rejects bad length") { Base64.strict_decode64("YWJ") }
t("strict_decode64: rejects missing padding") { Base64.strict_decode64("YQ") }
t("strict_decode64: rejects extra padding") { Base64.strict_decode64("YQ===") }
t("strict_decode64: rejects - and _") { Base64.strict_decode64("--__") }
t("strict_decode64: output encoding is ASCII-8BIT") { Base64.strict_decode64("YQ==").encoding.name }
t("strict_decode64: roundtrip all 256 bytes") {
  Base64.strict_decode64(Base64.strict_encode64(ALL_BYTES)) == ALL_BYTES
}

# --- urlsafe_encode64 / urlsafe_decode64 ---
t("urlsafe_encode64: empty string") { Base64.urlsafe_encode64("") }
t("urlsafe_encode64: emits - and _ instead of + and /") { Base64.urlsafe_encode64(PLUS_SLASH) }
t("urlsafe_encode64: padding true default") { Base64.urlsafe_encode64("a") }
t("urlsafe_encode64: padding false omits =") { Base64.urlsafe_encode64("a", padding: false) }
t("urlsafe_encode64: 2 bytes padding false") { Base64.urlsafe_encode64("ab", padding: false) }
t("urlsafe_encode64: 3 bytes padding false") { Base64.urlsafe_encode64("abc", padding: false) }
t("urlsafe_encode64: no newline for long input") {
  enc = Base64.urlsafe_encode64("a" * 100)
  !enc.include?("\n")
}
t("urlsafe_encode64: output encoding is US-ASCII") { Base64.urlsafe_encode64("hi").encoding.name }

t("urlsafe_decode64: empty string") { Base64.urlsafe_decode64("") }
t("urlsafe_decode64: decodes - and _") { Base64.urlsafe_decode64("--__").bytes }
t("urlsafe_decode64: accepts padded input") { Base64.urlsafe_decode64("YQ==") }
t("urlsafe_decode64: accepts unpadded 1-byte") { Base64.urlsafe_decode64("YQ") }
t("urlsafe_decode64: accepts unpadded 2-byte") { Base64.urlsafe_decode64("YWI") }
t("urlsafe_decode64: rejects + and /") { Base64.urlsafe_decode64("++//") }
t("urlsafe_decode64: rejects newline") { Base64.urlsafe_decode64("YWJj\n") }
t("urlsafe_decode64: rejects invalid char") { Base64.urlsafe_decode64("YWJ*") }
t("urlsafe_decode64: rejects bad length mod 4 == 1") { Base64.urlsafe_decode64("A") }
t("urlsafe_decode64: output encoding is ASCII-8BIT") { Base64.urlsafe_decode64("YQ").encoding.name }
t("urlsafe_decode64: roundtrip all 256 bytes padded") {
  Base64.urlsafe_decode64(Base64.urlsafe_encode64(ALL_BYTES, padding: true)) == ALL_BYTES
}
t("urlsafe_decode64: roundtrip all 256 bytes unpadded") {
  Base64.urlsafe_decode64(Base64.urlsafe_encode64(ALL_BYTES, padding: false)) == ALL_BYTES
}
t("error: encode64 nil raises") { Base64.encode64(nil) rescue :raised }
t("error: decode64 integer raises") { Base64.decode64(123) rescue :raised }
t("chain: strict encode urlsafe decode roundtrip") {
  data = "ruby 4.1 base64 test\x00\xFF".b
  Base64.strict_decode64(Base64.strict_encode64(data)) == data
}
