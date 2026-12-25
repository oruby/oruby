# class: Regexp
R = /(?<word>\w+)-(?<num>\d+)/i

t("==: equal") { [/abc/ == /abc/, /abc/ == /abc/i, /abc/ == "abc"] }
t("===: case eq") { [/abc/ === "xabcy", /abc/ === "xyz", /abc/ === nil] }
t("=~: match pos") { [/b+/ =~ "abbc", /z/ =~ "abc"] }
t("casefold?: basic") { [/a/.casefold?, /a/i.casefold?] }
t("compile: alias") { Regexp.compile("ab", Regexp::IGNORECASE).match?("AB") }
t("encoding: basic") { /a/.encoding.name }
t("eql?: basic") { [/abc/.eql?(/abc/), /abc/.eql?(/abc/i)] }
t("escape: basic") { Regexp.escape("a.b*c?d[e]") }
t("fixed_encoding?: basic") { [/a/.fixed_encoding?, /é/.fixed_encoding?] }
t("hash: stable") { [/abc/i.hash == /abc/i.hash, /abc/.hash.is_a?(Integer)] }
t("inspect: basic") { [/abc/.inspect, /abc/im.inspect] }
t("last_match: basic") { "hi-42" =~ R; [Regexp.last_match[0], Regexp.last_match(1), Regexp.last_match(:num)] }
t("linear_time?: basic") { [/abc/.linear_time?, /(a)\1/.linear_time?] }
t("match: basic") { m = R.match("hi-42"); [m[0], m[:word], R.match("nope"), R.match("hi-42", 1)[0]] }
t("match?: basic") { [R.match?("hi-42"), R.match?("nope"), R.match?("hi-42", 3)] }
t("named_captures: basic") { R.named_captures }
t("names: basic") { R.names }
t("options: basic") { [/a/.options, /a/i.options & Regexp::IGNORECASE != 0] }
t("quote: alias") { Regexp.quote("a+b") }
t("source: basic") { R.source }
t("timeout: basic") { Regexp.timeout.nil? || Regexp.timeout.is_a?(Float) }
t("timeout=: basic") { old = Regexp.timeout; Regexp.timeout = 1.5; v = Regexp.timeout; Regexp.timeout = old; v }
t("to_s: basic") { [/abc/.to_s, /abc/i.to_s] }
t("try_convert: basic") { [Regexp.try_convert(/a/), Regexp.try_convert("a")] }
t("union: basic") { [Regexp.union("a", "b").match?("b"), Regexp.union([/x/, /y/]).match?("y"), Regexp.union.match?("")] }
t("~: basic") { $_ = "abbc"; /b+/.~ }
