require "rbconfig"

# What Ruby 4.1.0 changed in the core since its preview, on every runtime.
def rest(**h) = h
def show(h) = [h.default, h.default_proc.nil?, h.compare_by_identity?, h]
def back(**h) = show(h)
def opt(a = 0, **h) = [a, show(h)]
def yielded(h) = yield(**h)
withdef = Hash.new(5).merge!(a: 1)
withproc = Hash.new { |_, k| k }.merge!(a: 1)
ident = { a: 1 }.compare_by_identity

# a sole **h is a full copy, a literal or a mix is a plain Hash
{ default: withdef, proc: withproc, ident: ident, empty: Hash.new(7) }.each do |name, h|
  t("splat #{name}: call") { back(**h) }
  t("splat #{name}: optional") { opt(**h) }
  t("splat #{name}: positional first") { opt(1, **h) }
  t("splat #{name}: with a pair") { back(b: 2, **h) }
  t("splat #{name}: pair after") { back(**h, b: 2) }
  t("splat #{name}: two") { back(**h, **{ c: 3 }) }
  t("splat #{name}: literal") { show({ **h }) }
  t("splat #{name}: literal mix") { show({ **h, z: 1 }) }
  t("splat #{name}: send") { send(:back, **h) }
  # an empty Hash loses its default in these two only in MRI
  t("splat #{name}: public_send") { h.empty? ? :skip : Object.new.then { |o| o.define_singleton_method(:m) { |**k| k.default }; o.public_send(:m, **h) } }
  t("splat #{name}: method") { h.empty? ? :skip : method(:back).call(**h) }
  t("splat #{name}: proc") { proc { |**k| show(k) }.call(**h) }
  t("splat #{name}: lambda") { ->(**k) { show(k) }.(**h) }
  t("splat #{name}: yield") { yielded(h) { |**k| show(k) } }
  t("splat #{name}: new object") { rest(**h).equal?(h) }
  t("splat #{name}: args") { [*[1], **h].last.then { |l| l.is_a?(Hash) ? show(l) : l } }
end
t("splat: writing the copy") { x = rest(**withdef); x[:q] = 1; [x, withdef] }
t("splat: literal in a call") { back(**{ a: 1 }) }
t("splat: nil") { back(**nil) }

t("frozen literals: ternary") { [true ? "a" : "b", "c"].map(&:frozen?) }

t("integer bit_count") { [0, 5, 255, 2**70].map(&:bit_count) }
t("integer bit_count: negative") { -1.bit_count }
t("string bit_count") { ["", "\xff\x01".b, "abc"].map(&:bit_count) }
t("string bit_get") { "\x05".b.then { |s| (0..3).map { |i| s.bit_get(i) } } }
t("string bit_get: outside") { "\x05".b.bit_get(8) }
t("string bit_set?") { "\x05".b.then { |s| (0..3).map { |i| s.bit_set?(i) } } }
t("string bit_set") { s = "\x00\x00".b; s.bit_set(9); s }
t("string bit_clear") { s = "\xff\xff".b; s.bit_clear(0); s }
t("string bit_flip") { s = "\x0f".b; s.bit_flip(7); s }
t("string bit_set: frozen") { "\x00".b.freeze.bit_set(0) }

class Top41; end
class Mid41 < Top41; end
class Low41 < Mid41; end
class Side41 < Top41; end
t("class descendants") { Top41.descendants }
t("class subclasses") { Top41.subclasses }
module Mod41; end
class Inc41; include Mod41; end
t("module descendants") { Mod41.respond_to?(:descendants) ? Mod41.descendants : :none }

t("proc refined: no refinement") { proc { 1 }.respond_to?(:refined) }
t("hash new: unknown keyword") { Hash.new(foo: 1) }
t("hash new: capacity") { Hash.new(3, capacity: 10).then { |h| [h, h[:x]] } }
t("hash new: default and block") { Hash.new(1) { 2 } }

t("env: null in the name") { ENV["a\0b"] }
t("env: null in the value") { ENV["a"] = "b\0c" }
t("file: null byte") { File.read("a\0b") }
t("file: missing") { File.read("/nonexistent41") }
t("file: open for writing") { File.open("/nonexistent41/x", "w") }
t("file: size") { File.size("/nonexistent41") }
t("file: unlink") { File.unlink("/nonexistent41") }
t("file: rename") { File.rename("/nonexistent41", "/nonexistent42") }
t("dir: missing") { Dir.new("/nonexistent41") }
t("dir: entries") { Dir.entries("/nonexistent41") }
t("dir: chdir") { Dir.chdir("/nonexistent41") }
t("errno: no message") { Errno::ENOENT.new.message }
t("errno: nil") { Errno::ENOENT.new(nil).message }
t("errno: message") { Errno::ENOENT.new("x").message }
t("errno: where") { Errno::ENOENT.new("x", "y").message }

t("ord") { ["a", "é", "日", "\u{10ffff}", "\uFFFD"].map(&:ord) }
t("ord: empty") { "".ord }
t("ord: broken") { "\xff".ord }
t("ord: cut off") { "\xe3\x81".ord }
t("ord: binary") { "\xff".b.ord }

euc = "a,\xA4\xA2\n".dup.force_encoding("EUC-JP")
sjis = "\x83\x5C\\\x83\x5C,a".b.force_encoding("Shift_JIS")
u16 = "a b\u{3042}\u{1f600}".encode("UTF-16LE")
{ euc: euc, sjis: sjis }.each do |name, s|
  t("split #{name}: comma") { s.split(",").map { |x| [x.b, x.encoding] } }
  t("split #{name}: limit") { s.split(",", 2).map(&:b) }
  t("split #{name}: regexp") { s.split(/,/).map(&:b) }
  t("split #{name}: characters") { s.split("").map(&:b) }
  t("split #{name}: whitespace") { s.split.map(&:b) }
  t("split #{name}: backslash") { s.split("\\").map(&:b) }
end
t("split utf-16: characters") { u16.split("".encode("UTF-16LE")).map(&:b) }
t("split utf-16be: characters") { "a\u{1f600}".encode("UTF-16BE").split("".encode("UTF-16BE")).map(&:b) }
t("split sjis: broken") { "\x82,b".dup.force_encoding("Shift_JIS").split(",") }

t("unicode version") { RbConfig::CONFIG["UNICODE_VERSION"] }
t("regexp quote") { ["a.b", "日.", "\n", " "].map { |s| Regexp.quote(s) } }
t("regexp quote: broken") { Regexp.quote("\xff.") }
t("autoload: bad name") { Object.autoload(:zq, "b") }
t("autoload: spaces") { Object.autoload("a b", "b") }
t("autoload: empty path") { Object.autoload(:Zq41, "") }
t("autoload: nil path") { Object.autoload(:Zq41, nil) }
