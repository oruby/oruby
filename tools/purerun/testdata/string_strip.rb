# String#strip, lstrip, rstrip (and bang variants) with and without selectors

# Default whitespace + NUL
p ["   hello   ".strip, " \x00 goodbye \x00 ".strip]
p ["\x00 \x00hello\x00 \x00".lstrip, "\x00 \x00hello\x00 \x00".rstrip]

# Intersection of selectors
p ["  hello  ".strip(" "), "llo".strip("lo", "l"), "llo".strip("o", "lo"), "hello".strip("ho", "h"), "hell yeah".strip("")]
p ["  hello  ".lstrip(" "), "llo".lstrip("lo", "l"), "hello".lstrip("ho", "h"), "hell yeah".lstrip("")]
p ["  hello  ".rstrip(" "), "llo".rstrip("o", "lo"), "hell yeah".rstrip("")]

# Negation
p ["ello".strip("aeiou", "^e"), "hello".strip("^o"), "ello".lstrip("aeiou", "^e"), "hello".lstrip("^o")]
p ["ello".rstrip("aeiou", "^o"), "hello".rstrip("^h"), "^a^".strip("^")]

# Ranges and hyphens
p ["hello".strip("l-o"), "hello".strip("e-h"), "hel-lo".strip("h-"), "hel-lo".strip("-o")]
p ["abcdefgh".strip("a-ce-fh"), "abcdefgh".strip("he-fa-c"), "abcde".strip("ac-e"), "abcde".strip("^ac-e")]
p ["abcdefgh".lstrip("a-ce-fh"), "abcdefgh".rstrip("a-ce-fh")]

# Multibyte UTF-8
p ["四月".strip("月"), "四月".strip("四"), "哥哥我倒".strip("哥"), "四月".lstrip("四"), "四月".rstrip("月")]

# Backslash escapes
p ["a-b".strip("a\\-b"), "^".strip("\\^"), "\\".strip("\\\\"), "a\\".strip("\\")]

# Bang variants with selectors
s = "---goodbye---".dup
p [s.strip!("-"), s, "hello".dup.strip!("-"), "----".dup.strip!("-"), "".dup.strip!("-")]
p ["---hi---".dup.lstrip!("-"), "---hi---".dup.rstrip!("-"), "hi".dup.lstrip!("-"), "hi".dup.rstrip!("-")]

# to_str coercion
class StrLike
  def initialize(s); @s = s; end
  def to_str; @s; end
end
p ["hello world".strip(StrLike.new("h"), StrLike.new("he")), "hello world".rstrip(StrLike.new("d"), StrLike.new("ld"))]

# Errors: invalid range, TypeError, FrozenError
[
  -> { "hello".strip("h-e") },
  -> { "hello".strip("^h-e") },
  -> { "hello".lstrip("h-e") },
  -> { "hello".rstrip("h-e") },
  -> { "hello".strip(100) },
  -> { "hello".lstrip([]) },
  -> { "hello".rstrip(nil) },
  -> { "hello".freeze.strip!("-") },
  -> { "hello".freeze.lstrip!("-") },
  -> { "hello".freeze.rstrip!("-") },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Exception => e
    puts "#{e.class}"
  end
end
