# Hard cases for Regexp (no # class: header)

# --- Constructors / compile / escape / union / try_convert ---
t("new: basic string source") { Regexp.new("abc").source }
t("new: IGNORECASE flag") { Regexp.new("abc", Regexp::IGNORECASE).match?("ABC") }
t("new: EXTENDED flag ignores whitespace and comments") {
  r = Regexp.new("a # comment\n b", Regexp::EXTENDED)
  r.match?("ab")
}
t("new: MULTILINE flag lets dot match newline") {
  Regexp.new("a.b", Regexp::MULTILINE).match?("a\nb")
}
t("new: combined flags") {
  r = Regexp.new("a . b", Regexp::IGNORECASE | Regexp::EXTENDED | Regexp::MULTILINE)
  r.match?("A\nB")
}
t("new: from existing Regexp") { Regexp.new(/foo/i).casefold? }
t("new: invalid syntax raises RegexpError") { Regexp.new("[unclosed") }
t("compile: alias for new") { Regexp.compile("ab+").match?("abbb") }
t("escape: escapes metacharacters") { Regexp.escape("a.b+c*d?e[f](g)^h$i\\j") }
t("quote: alias for escape") { Regexp.quote("a+b") == Regexp.escape("a+b") }
t("union: empty args never matches") { [Regexp.union.match?(""), Regexp.union.match?("a")] }
t("union: single string escapes it") { Regexp.union("a+b").match?("a+b") }
t("union: multiple strings and regexps") {
  r = Regexp.union("a.b", /\d+/, /xyz/i)
  [r.match?("a.b"), r.match?("axb"), r.match?("42"), r.match?("XYZ")]
}
t("union: array argument") { Regexp.union(["foo", "bar"]).match?("bar") }
t("try_convert: regexp returns self") { r = /a/; Regexp.try_convert(r).equal?(r) }
t("try_convert: string returns nil") { Regexp.try_convert("abc") }
t("try_convert: nil returns nil") { Regexp.try_convert(nil) }

# --- match / match? / =~ / === / ~ ---
t("match: returns MatchData") { /b/.match("abc").to_s }
t("match: nil input returns nil") { /b/.match(nil) }
t("match: symbol input") { /\d+/.match(:foo42).to_s }
t("match: positive offset") { /a/.match("abca", 1).begin(0) }
t("match: negative offset") { /a/.match("abca", -2).begin(0) }
t("match: UTF-8 char offset") { /é/.match("aébé", 2).begin(0) }
t("match: with block returns block value") { /(\d+)/.match("x42y") { |m| m[1].to_i * 2 } }
t("match: with block not called on miss") {
  called = false
  r = /\d+/.match("abc") { called = true }
  [r, called]
}
t("match?: true and false") { [/a/.match?("abc"), /z/.match?("abc")] }
t("match?: does not overwrite $~") {
  /(\d+)/.match("123")
  /([a-z]+)/.match?("abc")
  $1
}
t("match?: with offset") { [/a/.match?("aba", 1), /a/.match?("ab", 1)] }
t("=~: returns index or nil") { [/\d+/ =~ "abc42", /\d+/ =~ "abc"] }
t("=~: sets $~ and $& and pre/post") {
  /\d+/ =~ "ab42cd"
  [$&, $`, $']
}
t("=~: nil returns nil") { /a/ =~ nil }
t("===: case matching") {
  case "hello123"
  when /^\d+$/ then :num
  when /\d+/ then :mixed
  else :other
  end
}
t("===: non-string returns false") { /1/ === 1 }

# --- Named captures & backreferences ---
t("names: lists capture group names") { /(?<a>\d+)-(?<b>[a-z]+)/.names }
t("named_captures: maps name to group indices") { /(?<a>\d+)-(?<b>[a-z]+)/.named_captures }
t("named_captures: duplicate group names") { /(?<a>\d)|(?<a>[a-z])/.named_captures }
t("backref: numbered backreference") { /(\w+)-\1/.match?("ha-ha") }
t("backref: named backreference") { /(?<w>\w+)-\k<w>/.match?("go-go") }
t("backref: fails when different") { /(\w+)-\1/.match?("ha-ho") }

# --- Lookahead / lookbehind / quantifiers / atomic ---
t("lookahead: positive") { /\w+(?=\d)/.match("a1 b c2").to_s }
t("lookahead: negative") { /\b[a-z]+\b(?!\d)/.match("a1 foo b2").to_s }
t("lookbehind: positive") { /(?<=\$)\d+/.match("price $42").to_s }
t("lookbehind: negative") { /(?<!\$)\b\d+/.match("$10 20").to_s }
t("non-greedy: *? matches shortest") { /<.*?>/.match("<a><b>").to_s }
t("non-greedy: +? matches shortest") { /a+?/.match("aaaa").to_s }
t("non-greedy: ?? matches zero first") { /a??/.match("aaa").to_s }
t("non-greedy: {1,3}? matches 1") { /a{1,3}?/.match("aaa").to_s }
t("atomic: prevents backtracking") { /(?>a+)a/.match?("aaa") }
t("possessive: ++ prevents backtracking") { /a++a/.match?("aaa") }

# --- Character classes & inline modifiers & anchors ---
t("unicode: \\p{Alpha} matches accented letters") { /\p{Alpha}+/.match("123héllo456").to_s }
t("posix: [[:digit:]]+") { /[[:digit:]]+/.match("abc987def").to_s }
t("char_class: intersection [a-z&&[^aeiou]]") { /[a-z&&[^aeiou]]+/.match("aeioubcdfg").to_s }
t("inline: (?i:...) case insensitive group") { /a(?i:b)c/.match?("aBc") }
t("inline: (?-i:...) disables casefold") { /(?-i:a)b/i.match?("AB") }
t("anchor: \\A and \\z strict string bounds") { [/\Afoo\z/.match?("foo\n"), /\Afoo\Z/.match?("foo\n")] }
t("anchor: ^ and $ match line bounds") { /^bar$/.match?("foo\nbar\nbaz") }
t("anchor: \\b word boundary") { /\bcat\b/.match?("the cat sat") }
t("anchor: \\B non-word boundary") { /\Bcat\B/.match?("scatter") }

# --- Flags / inspection / equality / encoding ---
t("casefold?: true vs false") { [/a/i.casefold?, /a/.casefold?] }
t("options: bitmask") { /a/im.options == (Regexp::IGNORECASE | Regexp::MULTILINE) }
t("source: preserves pattern string") { /a+b/i.source }
t("inspect: literal format") { /a+b/i.inspect }
t("to_s: embeds options") { /a+b/i.to_s }
t("==: same pattern and options equal") { /abc/i == /abc/i }
t("==: same pattern different options not equal") { /abc/i == /abc/ }
t("hash: equal regexps share hash") { /abc/i.hash == /abc/i.hash }
t("fixed_encoding?: ASCII vs UTF-8") { [/abc/.fixed_encoding?, /é/.fixed_encoding?] }
t("frozen?: regex literals are frozen") { /abc/.frozen? }
t("encoding: UTF-8 literal encoding") { /é/.encoding.name }
