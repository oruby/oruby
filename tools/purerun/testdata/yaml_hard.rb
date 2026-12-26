require "yaml"
require "date"

# --- Scalars ---
t("safe_load: plain string") { YAML.safe_load("hello world") }
t("safe_load: single-quoted string with escaped quote") { YAML.safe_load("'it''s ok'") }
t("safe_load: double-quoted string escapes") { YAML.safe_load('"a\nb\tc"') }
t("safe_load: double-quoted unicode escape") { YAML.safe_load('"\u00e9"') }
t("safe_load: decimal integer") { YAML.safe_load("42") }
t("safe_load: negative integer") { YAML.safe_load("-17") }
t("safe_load: hex integer") { YAML.safe_load("0x10") }
t("safe_load: octal integer") { YAML.safe_load("0o10") }
t("safe_load: underscore integer") { YAML.safe_load("1_000_000") }
t("safe_load: float") { YAML.safe_load("3.14") }
t("safe_load: scientific float") { YAML.safe_load("1.5e2") }
t("safe_load: .inf and -.inf") { [YAML.safe_load(".inf").infinite?, YAML.safe_load("-.inf").infinite?] }
t("safe_load: .nan") { YAML.safe_load(".nan").nan? }
t("safe_load: booleans") { [YAML.safe_load("true"), YAML.safe_load("false")] }
t("safe_load: nulls") { [YAML.safe_load("null"), YAML.safe_load("~"), YAML.safe_load("a:")] }
t("safe_load: empty string returns nil") { YAML.safe_load("") }
t("safe_load: whitespace and comment returns nil") { YAML.safe_load("# just a comment\n   ") }
t("safe_load: fallback option on empty doc") { YAML.safe_load("", fallback: :empty) }

# --- Collections ---
t("safe_load: block sequence") { YAML.safe_load("- a\n- b\n- c\n") }
t("safe_load: flow sequence") { YAML.safe_load("[1, 2, 3]") }
t("safe_load: block mapping") { YAML.safe_load("a: 1\nb: 2\n") }
t("safe_load: flow mapping") { YAML.safe_load("{a: 1, b: 2}") }
t("safe_load: empty array and hash") { [YAML.safe_load("[]"), YAML.safe_load("{}")] }
t("safe_load: nested structure") {
  YAML.safe_load("items:\n  - name: one\n    count: 1\n  - name: two\n    count: 2\n")
}
t("safe_load: non-string mapping keys") { YAML.safe_load("1: one\ntrue: yes\n") }
t("safe_load: UTF-8 string value") { YAML.safe_load("greeting: héllo 🌍\n") }

# --- Block scalars ---
t("safe_load: literal block scalar keeps trailing newline") {
  YAML.safe_load("s: |\n  line1\n  line2\n")
}
t("safe_load: literal strip |- drops trailing newline") {
  YAML.safe_load("s: |-\n  line1\n  line2\n")
}
t("safe_load: literal keep |+ keeps extra newlines") {
  YAML.safe_load("s: |+\n  line1\n\n")
}
t("safe_load: folded block scalar >") {
  YAML.safe_load("s: >\n  line1\n  line2\n")
}
t("safe_load: folded strip >-") {
  YAML.safe_load("s: >-\n  line1\n  line2\n")
}
t("safe_load: literal with indentation indicator |2") {
  YAML.safe_load("s: |2\n    indented\n  normal\n")
}

# --- Anchors / aliases / merge keys ---
t("safe_load: alias with aliases true") {
  YAML.safe_load("a: &x [1, 2]\nb: *x\n", aliases: true)
}
t("safe_load: alias rejected when aliases false") {
  YAML.safe_load("a: &x [1, 2]\nb: *x\n")
}
t("safe_load: merge key <<: *a") {
  YAML.safe_load("base: &b\n  a: 1\n  b: 2\nderived:\n  <<: *b\n  b: 3\n  c: 4\n", aliases: true)["derived"]
}

# --- safe_load security & options ---
t("safe_load: symbolize_names true") {
  YAML.safe_load("a: 1\nb:\n  c: 2\n", symbolize_names: true)
}
t("safe_load: permitted_classes allows Symbol") {
  YAML.safe_load(":hello", permitted_classes: [Symbol])
}
t("safe_load: disallowed Symbol raises DisallowedClass") {
  YAML.safe_load(":hello")
}
t("safe_load: freeze true freezes loaded strings") {
  res = YAML.safe_load("a: hello\n", freeze: true)
  [res.frozen?, res["a"].frozen?]
}
t("safe_load: date with permitted_classes [Date]") {
  d = YAML.safe_load("2025-01-02", permitted_classes: [Date])
  [d.class, d.year, d.month, d.day]
}
t("safe_load: timestamp with permitted_classes [Time]") {
  tm = YAML.safe_load("2025-01-02T03:04:05Z", permitted_classes: [Time])
  [tm.class, tm.utc.to_i]
}
t("safe_load: disallowed Date raises DisallowedClass") {
  YAML.safe_load("2025-01-02")
}

# --- Multi-document streams ---
t("load_stream: returns array of documents") {
  YAML.load_stream("---\n1\n---\n2\n---\n3\n")
}
t("load_stream: with block yields each document") {
  out = []
  YAML.load_stream("---\na\n---\nb\n") { |d| out << d }
  out
}
t("safe_load_stream: parses multiple docs") {
  YAML.safe_load_stream("---\na: 1\n---\nb: 2\n")
}
t("safe_load_stream: empty stream returns empty array") {
  YAML.safe_load_stream("")
}

# --- Syntax errors ---
t("safe_load: tab indentation raises SyntaxError") {
  YAML.safe_load("a:\n\tb: 1\n")
}
t("safe_load: unclosed flow sequence raises SyntaxError") {
  YAML.safe_load("[1, 2")
}
t("safe_load: unclosed single quote raises SyntaxError") {
  YAML.safe_load("'unterminated")
}
t("safe_load: mapping inside sequence bad indent") {
  YAML.safe_load("a: 1\n  b: 2\n")
}

# --- YAML.dump / YAML.dump_stream / round-trips ---
t("dump: roundtrip hash with primitives") {
  h = { "a" => 1, "b" => 2.5, "c" => true, "d" => false, "e" => nil, "f" => "hi" }
  YAML.safe_load(YAML.dump(h)) == h
}
t("dump: roundtrip empty hash and array") {
  [YAML.safe_load(YAML.dump({})), YAML.safe_load(YAML.dump([]))]
}
t("dump: roundtrip symbol keys and values") {
  h = { foo: :bar, num: 1 }
  YAML.safe_load(YAML.dump(h), permitted_classes: [Symbol]) == h
}
t("dump: roundtrip string looking like number") {
  YAML.safe_load(YAML.dump("123"))
}
t("dump: roundtrip string looking like boolean") {
  YAML.safe_load(YAML.dump("true"))
}
t("dump: roundtrip empty string") {
  YAML.safe_load(YAML.dump(""))
}
t("dump: roundtrip string with colon and hash") {
  s = "a: b # comment"
  YAML.safe_load(YAML.dump(s)) == s
}
t("dump: roundtrip multiline string") {
  s = "line1\nline2\nline3\n"
  YAML.safe_load(YAML.dump(s)) == s
}
t("dump: roundtrip UTF-8 string") {
  s = "héllo 🌍"
  YAML.safe_load(YAML.dump(s)) == s
}
t("dump: roundtrip Infinity and NaN") {
  res = YAML.safe_load(YAML.dump([Float::INFINITY, -Float::INFINITY, Float::NAN]))
  [res[0].infinite?, res[1].infinite?, res[2].nan?]
}
t("dump: shared reference uses alias roundtrip") {
  shared = [1, 2]
  dumped = YAML.dump([shared, shared])
  loaded = YAML.safe_load(dumped, aliases: true)
  [loaded, loaded[0].equal?(loaded[1])]
}
t("dump_stream: roundtrip multiple docs") {
  s = YAML.dump_stream(1, "two", [3, 4])
  YAML.load_stream(s)
}
t("to_yaml: works on hash") {
  YAML.safe_load({ "k" => "v" }.to_yaml)
}
t("module: YAML equals Psych") { YAML == Psych }
t("exceptions: Psych::SyntaxError < StandardError") { Psych::SyntaxError < StandardError }
