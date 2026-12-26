require "shellwords"

# --- Shellwords.split / shellwords ---
t("split: empty string returns []") { Shellwords.split("") }
t("split: whitespace only returns []") { Shellwords.split("   \t  \n  ") }
t("split: simple words") { Shellwords.split("a b c") }
t("split: multiple spaces and tabs") { Shellwords.split("  a\t\tb   c  ") }
t("split: single quoted spaces") { Shellwords.split("'a b' c") }
t("split: single quoted double quote") { Shellwords.split(%q{'a"b'}) }
t("split: single quoted backslash is literal") { Shellwords.split(%q{'a\b'}) }
t("split: double quoted spaces") { Shellwords.split('"a b" c') }
t("split: double quoted escaped quote") { Shellwords.split(%q{"a\"b"}) }
t("split: double quoted escaped backslash") { Shellwords.split(%q{"a\\b"}) }
t("split: double quoted escaped dollar") { Shellwords.split(%q{"a\$b"}) }
t("split: double quoted escaped backtick") { Shellwords.split(%q{"a\`b"}) }
t("split: double quoted backslash-n stays literal") { Shellwords.split(%q{"a\nb"}) }
t("split: double quoted single quote is literal") { Shellwords.split(%q{"a'b"}) }
t("split: unquoted escaped space") { Shellwords.split(%q{a\ b c}) }
t("split: unquoted escaped double quote") { Shellwords.split(%q{a\"b}) }
t("split: unquoted escaped single quote") { Shellwords.split(%q{a\'b}) }
t("split: unquoted escaped backslash") { Shellwords.split(%q{a\\b}) }
t("split: line continuation backslash newline") { Shellwords.split("a\\\nb c") }
t("split: adjacent unquoted and quoted concat") { Shellwords.split(%q{foo"bar"'baz'}) }
t("split: empty double quotes produce empty token") { Shellwords.split('""') }
t("split: empty single quotes produce empty token") { Shellwords.split("''") }
t("split: empty quotes between words") { Shellwords.split('a "" b') }
t("split: UTF-8 multibyte words") { Shellwords.split("héllo '🌍 world'") }
t("split: newline separates unquoted words") { Shellwords.split("a\nb\nc") }
t("split: newline inside quotes preserved") { Shellwords.split("'a\nb' \"c\nd\"") }
t("split: unmatched single quote raises ArgumentError") { Shellwords.split("'unclosed") }
t("split: unmatched double quote raises ArgumentError") { Shellwords.split('"unclosed') }
t("split: trailing unescaped backslash") { Shellwords.split("abc\\") }
t("shellwords: alias matches split") { Shellwords.shellwords("a 'b c' d") }

# --- Shellwords.escape / shellescape ---
t("escape: empty string becomes two single quotes") { Shellwords.escape("") }
t("escape: safe ASCII chars untouched") { Shellwords.escape("AZaz09_@%+=:,./-") }
t("escape: space escaped") { Shellwords.escape("hello world") }
t("escape: single quote escaped") { Shellwords.escape("a'b") }
t("escape: double quote escaped") { Shellwords.escape('a"b') }
t("escape: backslash escaped") { Shellwords.escape('a\b') }
t("escape: dollar and backtick escaped") { Shellwords.escape("a$b`c") }
t("escape: semicolon pipe ampersand") { Shellwords.escape("a;b|c&d") }
t("escape: glob chars * ? [ ]") { Shellwords.escape("a*b?c[d]") }
t("escape: parens and angle brackets") { Shellwords.escape("(a)<b") }
t("escape: newline wrapped in single quotes") { Shellwords.escape("a\nb") }
t("escape: tab escaped") { Shellwords.escape("a\tb") }
t("escape: UTF-8 multibyte") { Shellwords.escape("héllo 🌍") }
t("escape: integer calls to_s") { Shellwords.escape(123) }
t("escape: symbol calls to_s") { Shellwords.escape(:foo) }
t("escape: tilde escaped") { Shellwords.escape("~user") }
t("escape: hash comment char escaped") { Shellwords.escape("#comment") }
t("escape: exclamation mark escaped") { Shellwords.escape("!hi") }
t("shellescape: alias matches escape") { Shellwords.shellescape("a b") }

# --- Shellwords.join / shelljoin ---
t("join: empty array returns empty string") { Shellwords.join([]) }
t("join: simple words") { Shellwords.join(["echo", "hello", "world"]) }
t("join: words with spaces and empty") { Shellwords.join(["a b", "", "c"]) }
t("join: non-string elements coerced via to_s") { Shellwords.join([1, :two, "three four"]) }
t("join: words with quotes") { Shellwords.join(["a'b", 'c"d']) }
t("shelljoin: alias matches join") { Shellwords.shelljoin(["a", "b c"]) }

# --- Round-trips ---
t("roundtrip: spaces quotes backslashes newlines empty") {
  arr = ["hello world", "it's", 'say "hi"', 'a\b', "line1\nline2", "", "plain"]
  Shellwords.split(Shellwords.join(arr)) == arr
}
t("roundtrip: shell metacharacters") {
  arr = ["$HOME", "`id`", "a;b", "c|d", "e&f", "*.rb", "a(b)", "<in >out"]
  Shellwords.split(Shellwords.join(arr)) == arr
}
t("roundtrip: UTF-8 multibyte") {
  arr = ["héllo", "🌍 world", "日本語"]
  Shellwords.split(Shellwords.join(arr)) == arr
}
t("roundtrip: single empty string element") {
  Shellwords.split(Shellwords.join([""]))
}
t("roundtrip: whitespace only element") {
  Shellwords.split(Shellwords.join(["   ", "\t"]))
}

# --- String / Array core extensions ---
t("String#shellsplit: matches Shellwords.split") { "a 'b c' d".shellsplit }
t("String#shellescape: matches Shellwords.escape") { "a b$c".shellescape }
t("Array#shelljoin: matches Shellwords.join") { ["ls", "-la", "my dir"].shelljoin }
t("chain: shelljoin shellsplit roundtrip") {
  ["cmd", "--flag=a b", "it's ok"].shelljoin.shellsplit
}
