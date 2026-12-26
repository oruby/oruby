# json: parse errors, options and the generator, beyond json_hard
require "json"; require "bigdecimal"; require "stringio"

srcs = ['', '[', '[1', '[1,', '[1 2]', '{', '{"a"', '{"a":', '{"a":1,', '{"a" 1}', '{"a":1,"b" 2}', '{"a":1,b}', '"abc', '"ab\\', '"ab\\"', '"ab\\uD83D"', '"ab\\uD83Dxyzxyz"', '"ab\\n\\uD83D\\u0041"', '"\\u12"', '"\\u12zz"', '"ab\\uDE00"', "\"a\nb c\"", "\"a\tb\"", "[1,\n2,\n  x]", "[1,\n2,\n", 'nul', 'nulx', 'truefalse', '-', '-x', '1.5.2', '1e', '1e5', '-01', '1E+2', '[1]x', "\u00e9", "[\"\u00e9\"\u00e9\u00e9 ]", "x"*50, "x\u00e9"*20, '-Infinity', '1e400', '-0', '[NaN]', "\0", "[1]\0", '123456789012345678901234567890', '-9223372036854775809', '9223372036854775807','1.0','0.1e-5', '{"a":{"b":[{"c":[]}]}}', "\t[ 1 , 2 ]\r\n", '[1,,2]', '{,}', '[,]', '{"a":1 "b":2}']
srcs.each { |s| t("parse #{s.dump}") { JSON.parse(s) } }
t("line") { begin; JSON.parse("[1,\n x]"); rescue JSON::ParserError => e; [e.line, e.column]; end }
t("trailing") { JSON.parse('[1,2,]', allow_trailing_comma: true) }
t("trailing obj") { JSON.parse('{"a":1,}', allow_trailing_comma: true) }
t("freeze") { x = JSON.parse('{"a":["b"]}', freeze: true); [x.frozen?, x["a"].frozen?, x["a"][0].frozen?] }
t("decimal") { JSON.parse('[1.5,2]', decimal_class: BigDecimal).map(&:class) }
t("ctl") { JSON.parse("\"a\nb\"", allow_control_characters: true) }
t("esc") { JSON.parse('"a\\qb"', allow_invalid_escape: true) }
t("on_load") { JSON.parse('{"a":[1,2.5,null]}', on_load: ->(x) { x.is_a?(Integer) ? x + 1 : x }) }
class OC < Hash; end; class AC < Array; end
t("object_class") { x = JSON.parse('{"a":[1]}', object_class: OC, array_class: AC); [x.class, x["a"].class, x] }
t("nest100") { JSON.parse("[" * 100 + "]" * 100).flatten }
t("nest101") { JSON.parse("[" * 101 + "1" + "]" * 101).flatten }
t("dupok") { JSON.parse('{"a":1,"a":2}', allow_duplicate_key: true) }
t("dupno") { JSON.parse('[{"a":1,"a":2}]', allow_duplicate_key: false) }
t("commentsok") { JSON.parse("/* a */ [1, // x\n 2]", allow_comments: true) }
t("commentsno") { JSON.parse("[1, // x\n 2]", allow_comments: false) }
t("cbad") { JSON.parse("[1, /* x", allow_comments: true) }
t("nil") { JSON.parse(nil) }
t("load sym") { JSON.load('{"a":1}', symbolize_names: true) }
t("load io") { JSON.load(StringIO.new("[1]")) }
t("load nil") { JSON.load(nil) }
t("load proc") { JSON.load('{"a":[1]}', proc { |x| x.is_a?(Integer) ? 9 : x }) }
class C; def initialize(x)=@x=x; def to_json(*a)={"c"=>@x}.to_json(*a); end
class P2; def to_s = "p2\u00e9"; end
class H < Hash; def to_json(*) = '"H"'; end
class S < String; end
objs = { "h"=>{a: [1,{b: []}], "c"=>{}}, "c"=>[C.new([1,C.new(2)])], "p"=>{x: P2.new}, "big"=>[2**70, -2**64], "f"=>[1.0,1e20,1e-7,100.5,-0.0,1.0e15], "sub"=>[H.new, S.new("s")], "keys"=>{1=>2, nil=>3, 1.5=>4, C=>5, :s=>6}, "s"=>"</script>/\u2028\u{1F600}\u007f\e", "sym"=>:"a\"b", "nilv"=>nil, "rat"=>[1r, 1i], "range"=>(1..2) }
objs.each do |k, o|
  t("gen #{k}") { JSON.generate(o) }
  t("pretty #{k}") { JSON.pretty_generate(o) }
  t("to_json #{k}") { o.to_json }
  t("ascii #{k}") { JSON.generate(o, ascii_only: true) }
  t("script #{k}") { JSON.generate(o, script_safe: true) }
  t("both #{k}") { JSON.generate(o, script_safe: true, ascii_only: true) }
  t("odd #{k}") { JSON.generate(o, indent: "\t", space_before: " ", array_nl: "\n") }
  t("strict #{k}") { JSON.generate(o, strict: true) }
  t("dump #{k}") { JSON.dump(o) }
end
t("sort") { JSON.generate({"b"=>1,"a"=>{"d"=>1,"c"=>2}}, sort_keys: true) }
t("bad utf8") { JSON.generate("a\xff") }
t("bad key") { JSON.generate({"a\xff" => 1}) }
t("latin1") { JSON.generate("\xe9".dup.force_encoding("ISO-8859-1")) }
t("utf16") { JSON.generate("h\u00e9".encode("UTF-16LE")) }
t("bin bad") { JSON.generate("\xff".b) }
t("bin ascii") { JSON.generate("abc".b) }
t("invalid_object") { begin; JSON.generate([1, Float::NAN]); rescue JSON::GeneratorError => e; e.invalid_object; end }
t("dump io") { s = StringIO.new; r = JSON.dump([1], s); [r.equal?(s), s.string] }
t("dump nan") { JSON.dump(Float::NAN) }
t("dump limit") { JSON.dump([[[1]]], 2) }
t("max nil") { JSON.generate([[1]], max_nesting: nil) }
t("max 0") { a = 1; 150.times { a = [a] }; JSON.generate(a, max_nesting: 0).size }
t("max default") { a = 1; 101.times { a = [a] }; JSON.generate(a).size }
t("max empty") { JSON.generate([[]], max_nesting: 1) }
t("state") { s = JSON::State.new(indent: "  ", object_nl: "\n"); [s.generate({a: 1}), JSON.generate({a: 1}, s), {a: {b: 1}}.to_json(s)] }
t("state=") { s = JSON::State.new; s.indent = " "; s.array_nl = "\n"; [s.indent, s.generate([1,[2]])] }
t("[]") { [JSON['{"a":1}', symbolize_names: true], JSON[{a: 1}, space: " "]] }
t("consts") { [JSON::NaN.nan?, JSON::Infinity, JSON::MinusInfinity] }
t("anc") { [JSON::NestingError.superclass, JSON::GeneratorError.superclass] }

io = StringIO.new("x\ny\n"); e = io.each_line; t("enum") { [e.next, e.next, e.rewind.next, io.pos] }
t("rational to_s") { [1r.to_s, "#{2r}", Rational(1, 2).to_s] }
