# Plain scalars, tags, syntax errors and safe_load_stream
ENV["TZ"] = "UTC"
require "yaml"; require "date"
S = %w[yes Yes YES no No on On off OFF true TRUE True false y n Y N ~ null Null NULL nil none truex 0 -0 +1 -1 007 08 09 0777 0o10 0b101 0b12 0x1F 0xg -0x1f 1_000 1,000 1,00,0 1_ 1__0 _1 +12 12abc 1.5 1.5e2 1.5e+2 1.5E-2 1e3 1e+3 .5 -.5 +.5 1. 1.e+3 . .. ... -. +. 1,000.5 1_0.5 .inf .Inf .INF +.inf -.inf -.Inf .nan .NaN .NAN inf nan 1:30 1:30:15 -1:30 1:60 1:5 190:20:30 1:30.5 190:20:30.15 12:30:45 2024-01-02 2024-1-2 2024-13-01 2024-02-30 2024-01-32 24-01-02 -2024-01-02 2024-01-02T03:04:05Z 2024-01-02t03:04:05.5Z 2024-01-02T03:04:05+02:00 2024-01-02T03:04:05-0530 2024-01-02T3:04:05 :a :a_b :"q" :'q' :"a :1 :: a:b http://x.y/z 9223372036854775807 9223372036854775808 -9223372036854775809 123456789012345678901234567890 4611686018427387904 a-b -a a.b 1.2.3 1-2 100% $5 (a) <a> =a = ==  ^ \\ / +a + - -- é 1é 😀 = 0x 0b 00 0_7 0,7 0x_f 1.5_5 1e 1.5e 12e03 685.230_15e+03 0.0 -0.0]
S.each { |s| t("plain #{s}") { YAML.unsafe_load("- #{s}\n")[0] } }
["2024-01-02 03:04:05", "2024-01-02 03:04:05 Z", "2024-01-02 03:04:05.123 +02:00", "2024-01-02  03:04:05 -5", "2024-01-02 25:04:05", "yes no", "a\n  b", "1\n  2", ": a", "1 2", "null x"].each { |s| t("spaced #{s.dump}") { YAML.unsafe_load("- #{s}\n")[0] } }
S.each { |s| t("round #{s}") { [YAML.unsafe_load(YAML.dump(s)) == s, YAML.unsafe_load(YAML.dump({s => [s]})) == {s => [s]}] } }
t("quoted") { YAML.load(%q(["yes", '1', "null", "~", ":a", '2024-01-02'])) }
t("tags") { YAML.load("- !!str yes\n- !!str 1\n- !!int 7\n- !!float 1\n- !!null x\n- ! 12\n- !!bool yes") }
t("literal") { YAML.load("a: |\n  yes\nb: >\n  1\n") }
t("keys") { YAML.load("yes: 1\n1: 2\n~: 3\n1.5: 4\nno: 5\n") }
t("merge") { YAML.load("a: &a\n  x: 1\nb:\n  <<: *a\n  y: yes\n", aliases: true) }
t("anchor scalar") { YAML.load("a: &x yes\nb: *x\n", aliases: true) }
t("strict") { YAML.load("- 1,000\n- 1_000\n", strict_integer: true) }
t("parse_symbols") { YAML.load("- :a\n", parse_symbols: false) }
t("safe sym") { YAML.safe_load("- :a\n") }
t("safe date") { YAML.safe_load("- 2024-01-02\n") }
t("safe time") { YAML.safe_load("- 2024-01-02 03:04:05\n") }
t("safe bad date") { YAML.safe_load("- 2024-02-30\n", permitted_classes: [Date]) }
bad = ["a:\n\tb: 1", "[1, 2", "'abc", "\"abc", "- a\n b: c", "a: b: c", "{a: 1", "{a: 1]", "- *x", "&", "*", "a: *", "%YAML 3.0\n---\na", "%FOO\n", "a: \"\\q\"", "a: \"\\x4\"", "!<", "!<abc", "a: !x!y z", "a\nb: c", "a: 1\n- b", "- a\nb: 1", "]", "}", ",", "@a", "`a", "a: |x\n b", "a: |0\n b", "? a\n: b\n c", "--- a\nb: c\n--- [", "a: 'b\n---\n", "a: 1\n  b: 2", "\u0001", "a: \u0001", "%YAML 1.1\n%YAML 1.1\n---\n", "a: &x &y 1", "key: [a, b\nother: 1", "x: {a: b, c", "- - -\n -", "a: \"b\" c", "'a' 'b'"]
bad.each { |s| t("bad #{s.dump}") { YAML.load(s) } }
t("error attrs") { begin; YAML.load("a: [1", filename: "f.yml"); rescue Psych::SyntaxError => e; [e.file, e.line, e.column, e.problem, e.context, e.message]; end }
t("stream") { YAML.safe_load_stream("--- 1\n--- yes\n---\n--- a\n...\n") }
t("stream block") { a = []; [YAML.safe_load_stream("--- 1\n--- 2\n") { |x| a << x }, a] }
t("stream sym") { YAML.safe_load_stream("--- :a\n") }
t("stream permitted") { YAML.safe_load_stream("--- :a\n", permitted_classes: [Symbol]) }
t("stream alias") { YAML.safe_load_stream("- &a 1\n- *a\n") }
t("stream aliases") { YAML.safe_load_stream("- &a 1\n- *a\n", aliases: true) }
t("stream bad") { a = []; begin; YAML.safe_load_stream("--- 1\n--- [\n") { |x| a << x }; rescue Psych::SyntaxError => e; [a, e.message]; end }
t("load_stream") { YAML.load_stream("--- :a\n--- 1\n") }
t("tags 2") { YAML.load("- !foo 12\n- !foo yes\n- !foo '12'\n- !!null ''\n- !!bool 'yes'\n- !!int '7'\n- !!float '1.5'\n- !!null\n- !!str\n- !!int 0x1f\n- !!int 1,000\n") }
t("anchor") { YAML.load("- *x\n", aliases: true) }
t("bad times") { YAML.unsafe_load("- 2024-13-02 01:02:03\n- 2024-02-30 01:02:03\n- 2024-01-02 24:00:00 Z\n- 2024-01-02 23:59:60 Z\n- 2024-01-02 01:02:03.\n") }
t("time vals") { YAML.unsafe_load("- 2024-07-02 01:02:03.123456789 -03:30\n- 2024-07-02 01:02:03.5\n").map { |x| [x.nsec, x.utc_offset, x.to_i, x.utc?] } }
