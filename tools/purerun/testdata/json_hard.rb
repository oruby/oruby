require "json"

class JsonCustom
  def initialize(v); @v = v; end
  def to_json(*args); { custom: @v }.to_json(*args); end
end

class JsonNoToJson
  def to_s; "plain_obj"; end
end

# --- JSON.parse primitives & numbers ---
t("parse: object") { JSON.parse('{"a":1,"b":"two"}') }
t("parse: array") { JSON.parse('[1, "two", true, false, null]') }
t("parse: empty object and array") { [JSON.parse('{}'), JSON.parse('[]')] }
t("parse: negative zero") { JSON.parse('-0.0').to_s }
t("parse: scientific notation") { [JSON.parse('1e3'), JSON.parse('1.5e-2')] }
t("parse: big integer 2**64") { JSON.parse((2**64).to_s) }
t("parse: very big integer 2**100") { JSON.parse((2**100).to_s) }
t("parse: leading zero raises ParserError") { JSON.parse('01') }
t("parse: trailing dot raises ParserError") { JSON.parse('1.') }
t("parse: leading plus raises ParserError") { JSON.parse('+1') }
t("parse: duplicate key keeps last") { JSON.parse('{"a":1,"a":2}') }

# --- Strings & escapes ---
t("parse: standard escapes") { JSON.parse('"\\"\\\\\\/\\b\\f\\n\\r\\t"') }
t("parse: unicode escape BMP") { JSON.parse('"\\u0041\\u00e9"') }
t("parse: UTF-16 surrogate pair emoji") { JSON.parse('"\\uD83D\\uDE00"') }
t("parse: UTF-8 literal preserved") { JSON.parse('"héllo 🌍"') }
t("parse: unescaped control char raises ParserError") { JSON.parse("\"a\x01b\"") }
t("parse: invalid escape raises ParserError") { JSON.parse('"\\x"') }
t("parse: lone high surrogate raises ParserError") { JSON.parse('"\\uD83D"') }

# --- JSON.parse options ---
t("parse: symbolize_names true") { JSON.parse('{"a":1,"b":{"c":2}}', symbolize_names: true) }
t("parse: allow_nan true parses NaN") { JSON.parse('NaN', allow_nan: true).nan? }
t("parse: allow_nan true parses Infinity") { JSON.parse('Infinity', allow_nan: true).infinite? }
t("parse: allow_nan true parses -Infinity") { JSON.parse('-Infinity', allow_nan: true).infinite? }
t("parse: allow_nan false rejects NaN") { JSON.parse('NaN') }
t("parse: allow_nan false rejects Infinity") { JSON.parse('Infinity') }
t("parse: max_nesting exceeded raises NestingError") { JSON.parse('[[[1]]]', max_nesting: 2) }
t("parse: max_nesting false allows deep nesting") { JSON.parse('[[[[1]]]]', max_nesting: false) }
t("parse: create_additions false leaves raw hash") {
  JSON.parse('{"json_class":"Range","a":[1,2,false]}', create_additions: false)
}

# --- JSON.parse syntax errors ---
t("parse: empty string raises ParserError") { JSON.parse('') }
t("parse: whitespace only raises ParserError") { JSON.parse('   ') }
t("parse: trailing comma in array raises ParserError") { JSON.parse('[1, 2,]') }
t("parse: trailing comma in object raises ParserError") { JSON.parse('{"a":1,}') }
t("parse: single quotes raises ParserError") { JSON.parse("{'a':1}") }
t("parse: unquoted key raises ParserError") { JSON.parse('{a:1}') }
t("parse: truncated object raises ParserError") { JSON.parse('{"a":1') }
t("parse: extra trailing token raises ParserError") { JSON.parse('{} 1') }
t("parse: comment raises ParserError") { JSON.parse('/* c */ {}') }
t("load: alias parses JSON string") { JSON.load('{"k":[1,2]}') }
t("parse!: parses NaN by default") { JSON.parse!('NaN').nan? }

# --- JSON.generate / pretty_generate / fast_generate / dump ---
t("generate: primitives") { [JSON.generate(nil), JSON.generate(true), JSON.generate(42), JSON.generate("hi")] }
t("generate: empty hash and array") { [JSON.generate({}), JSON.generate([])] }
t("generate: symbol keys become strings") { JSON.generate({ a: 1, b: :two }) }
t("generate: escapes quotes backslash newline") { JSON.generate("a\"b\\c\nd") }
t("generate: escapes control chars") { JSON.generate("\x00\x01\x1f") }
t("generate: preserves UTF-8 by default") { JSON.generate("héllo 🌍") }
t("generate: ascii_only true escapes non-ASCII") { JSON.generate("é", ascii_only: true) }
t("generate: allow_nan false rejects NaN") { JSON.generate(Float::NAN) }
t("generate: allow_nan false rejects Infinity") { JSON.generate(Float::INFINITY) }
t("generate: allow_nan true emits NaN") { JSON.generate(Float::NAN, allow_nan: true) }
t("generate: allow_nan true emits Infinity") { JSON.generate(Float::INFINITY, allow_nan: true) }
t("generate: custom indent and space") {
  JSON.generate({ a: [1, 2] }, indent: "  ", space: " ", object_nl: "\n", array_nl: "")
}
t("generate: space_before option") {
  JSON.generate({ a: 1 }, space_before: " ", space: " ")
}
t("generate: max_nesting exceeded raises NestingError") {
  JSON.generate([[[1]]], max_nesting: 2)
}
t("generate: circular array raises NestingError") {
  a = []
  a << a
  JSON.generate(a)
}
t("generate: circular hash raises NestingError") {
  h = {}
  h[:self] = h
  JSON.generate(h)
}
t("pretty_generate: formats nested hash") {
  JSON.pretty_generate({ a: 1, b: [2] })
}
t("fast_generate: emits compact JSON") {
  JSON.fast_generate({ a: 1, b: [2, 3] })
}
t("dump: basic hash") { JSON.dump({ a: 1 }) }
t("dump: limit exceeded raises ArgumentError") { JSON.dump([[1]], nil, 1) }

# --- to_json & custom objects ---
t("to_json: custom object") { JsonCustom.new(99).to_json }
t("generate: array with custom to_json object") { JSON.generate([JsonCustom.new("ok")]) }
t("generate: object without to_json uses to_s") { JSON.generate(JsonNoToJson.new) }
t("to_json: hash and array") { [{ a: 1 }.to_json, [1, 2].to_json] }

# --- Round-trip ---
t("roundtrip: complex nested structure") {
  data = {
    "str" => "héllo\n\"world\"\\",
    "num" => 42,
    "flt" => 3.14,
    "bools" => [true, false, nil],
    "nested" => { "arr" => [1, { "x" => [] }] }
  }
  JSON.parse(JSON.generate(data)) == data
}
t("roundtrip: JSON[] dispatches parse and generate") {
  [JSON['[1,2]'], JSON[[1, 2]]]
}
t("exceptions: hierarchy under JSON::JSONError") {
  [JSON::ParserError < JSON::JSONError, JSON::GeneratorError < JSON::JSONError, JSON::NestingError < JSON::GeneratorError]
}
