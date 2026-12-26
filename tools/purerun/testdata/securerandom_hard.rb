require "securerandom"

# Formats and errors only — 100% deterministic output across runs.

# --- random_bytes / bytes ---
t("random_bytes: default length 16") { SecureRandom.random_bytes.bytesize }
t("random_bytes: nil defaults to 16") { SecureRandom.random_bytes(nil).bytesize }
t("random_bytes: length 0 returns empty") { SecureRandom.random_bytes(0) }
t("random_bytes: length 1") { SecureRandom.random_bytes(1).bytesize }
t("random_bytes: length 32") { SecureRandom.random_bytes(32).bytesize }
t("random_bytes: encoding is ASCII-8BIT") { SecureRandom.random_bytes(8).encoding.name }
t("random_bytes: negative raises ArgumentError") { SecureRandom.random_bytes(-1) }
t("bytes: alias default 16") { SecureRandom.bytes.bytesize }
t("bytes: length 0 returns empty") { SecureRandom.bytes(0) }
t("bytes: length 24") { SecureRandom.bytes(24).bytesize }
t("bytes: encoding is ASCII-8BIT") { SecureRandom.bytes(4).encoding.name }
t("bytes: negative raises ArgumentError") { SecureRandom.bytes(-5) }

# --- hex ---
t("hex: default length 32 chars") { s = SecureRandom.hex; [s.length, /\A[0-9a-f]+\z/.match?(s)] }
t("hex: nil defaults to 32 chars") { s = SecureRandom.hex(nil); [s.length, /\A[0-9a-f]+\z/.match?(s)] }
t("hex: 0 returns empty string") { SecureRandom.hex(0) }
t("hex: 1 returns 2 hex chars") { s = SecureRandom.hex(1); [s.length, /\A[0-9a-f]{2}\z/.match?(s)] }
t("hex: 16 returns 32 hex chars") { s = SecureRandom.hex(16); [s.length, /\A[0-9a-f]{32}\z/.match?(s)] }
t("hex: 32 returns 64 hex chars") { s = SecureRandom.hex(32); [s.length, /\A[0-9a-f]{64}\z/.match?(s)] }
t("hex: negative raises ArgumentError") { SecureRandom.hex(-1) }

# --- base64 ---
t("base64: default length 24 chars") { s = SecureRandom.base64; [s.length, /\A[A-Za-z0-9+\/]+=*\z/.match?(s)] }
t("base64: nil defaults to 24 chars") { SecureRandom.base64(nil).length }
t("base64: 0 returns empty string") { SecureRandom.base64(0) }
t("base64: 3 returns 4 unpadded chars") { s = SecureRandom.base64(3); [s.length, /\A[A-Za-z0-9+\/]{4}\z/.match?(s)] }
t("base64: 1 returns 4 chars ending ==") { s = SecureRandom.base64(1); [s.length, s.end_with?("==")] }
t("base64: 2 returns 4 chars ending =") { s = SecureRandom.base64(2); [s.length, s.end_with?("=")] }
t("base64: no newlines for large n") { !SecureRandom.base64(100).include?("\n") }
t("base64: negative raises ArgumentError") { SecureRandom.base64(-1) }

# --- urlsafe_base64 ---
t("urlsafe_base64: default format") { s = SecureRandom.urlsafe_base64; [s.length, /\A[A-Za-z0-9_-]+\z/.match?(s)] }
t("urlsafe_base64: nil default") { SecureRandom.urlsafe_base64(nil).length }
t("urlsafe_base64: 0 returns empty") { SecureRandom.urlsafe_base64(0) }
t("urlsafe_base64: padding false default") { !SecureRandom.urlsafe_base64(1).include?("=") }
t("urlsafe_base64: padding true includes ==") { s = SecureRandom.urlsafe_base64(1, true); [s.length, s.end_with?("==")] }
t("urlsafe_base64: 2 with padding true ends =") { s = SecureRandom.urlsafe_base64(2, true); [s.length, s.end_with?("=")] }
t("urlsafe_base64: no newlines for large n") { !SecureRandom.urlsafe_base64(100).include?("\n") }
t("urlsafe_base64: negative raises ArgumentError") { SecureRandom.urlsafe_base64(-1) }

# --- uuid ---
t("uuid: length is 36") { SecureRandom.uuid.length }
t("uuid: matches RFC 4122 v4 format") {
  /\A[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\z/.match?(SecureRandom.uuid)
}
t("uuid: version nibble is 4") { SecureRandom.uuid[14] }
t("uuid: variant nibble in 89ab") { "89ab".include?(SecureRandom.uuid[19]) }
t("uuid: hyphen positions") { u = SecureRandom.uuid; [u[8], u[13], u[18], u[23]] }
t("uuid_v4: matches v4 format") {
  /\A[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\z/.match?(SecureRandom.uuid_v4)
}

# --- alphanumeric ---
t("alphanumeric: default length 16") { s = SecureRandom.alphanumeric; [s.length, /\A[A-Za-z0-9]{16}\z/.match?(s)] }
t("alphanumeric: 0 returns empty") { SecureRandom.alphanumeric(0) }
t("alphanumeric: length 32") { s = SecureRandom.alphanumeric(32); [s.length, /\A[A-Za-z0-9]{32}\z/.match?(s)] }
t("alphanumeric: custom chars set") { s = SecureRandom.alphanumeric(10, chars: ["0", "1"]); [s.length, /\A[01]{10}\z/.match?(s)] }
t("alphanumeric: custom alpha chars set") { s = SecureRandom.alphanumeric(8, chars: ["A", "B"]); [s.length, /\A[AB]{8}\z/.match?(s)] }
t("alphanumeric: negative raises ArgumentError") { SecureRandom.alphanumeric(-1) }

# --- random_number / rand ---
t("random_number: no arg is float in [0, 1)") { x = SecureRandom.random_number; [x.class, x >= 0.0 && x < 1.0] }
t("random_number: 0 is float in [0, 1)") { x = SecureRandom.random_number(0); [x.class, x >= 0.0 && x < 1.0] }
t("random_number: 1 always returns 0") { SecureRandom.random_number(1) }
t("random_number: positive int in range") { x = SecureRandom.random_number(100); [x.is_a?(Integer), x >= 0 && x < 100] }
t("random_number: float arg in range") { x = SecureRandom.random_number(5.0); [x.class, x >= 0.0 && x < 5.0] }
t("random_number: singleton range 5..5 returns 5") { SecureRandom.random_number(5..5) }
t("random_number: inclusive range 1..10") { x = SecureRandom.random_number(1..10); [x.is_a?(Integer), x >= 1 && x <= 10] }
t("random_number: exclusive range 1...10") { x = SecureRandom.random_number(1...10); [x.is_a?(Integer), x >= 1 && x < 10] }
t("random_number: float range 1.0..2.0") { x = SecureRandom.random_number(1.0..2.0); [x.class, x >= 1.0 && x <= 2.0] }
t("random_number: bignum range") { n = 2**100; x = SecureRandom.random_number(n); [x.is_a?(Integer), x >= 0 && x < n] }
t("random_number: empty range returns float in [0, 1)") { x = SecureRandom.random_number(5..1); [x.class, x >= 0.0 && x < 1.0] }
t("random_number: negative int returns float in [0, 1)") { x = SecureRandom.random_number(-1); [x.class, x >= 0.0 && x < 1.0] }
t("rand: 1 returns 0") { SecureRandom.rand(1) }
t("rand: singleton range 7..7 returns 7") { SecureRandom.rand(7..7) }
t("choose: single element deterministic") { SecureRandom.choose(["x"], 5) }
t("choose: 0 returns empty") { SecureRandom.choose(["a", "b"], 0) }
t("choose: negative raises ArgumentError") { SecureRandom.choose(["a"], -1) }
