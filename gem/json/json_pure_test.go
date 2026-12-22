//go:build oruby_pure

package json

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	oruby "github.com/oruby/oruby/rt"
)

func evalJSONPure(t *testing.T, code string) {
	t.Helper()
	mrbc, err := filepath.Abs("../../mruby/build/host/bin/mrbc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	rb := filepath.Join(dir, "t.rb")
	out := filepath.Join(dir, "t.mrb")
	if err := os.WriteFile(rb, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command(mrbc, "-o", out, rb).CombinedOutput(); err != nil {
		t.Fatalf("mrbc: %v\n%s", err, b)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatalf("%v\ncode:\n%s", err, code)
	}
}

func TestJSONPure(t *testing.T) {
	evalJSONPure(t, `
require "json"
h = JSON.parse('{"a":1,"b":[true,null,"hi"]}')
raise "parse" unless h["a"] == 1 && h["b"] == [true, nil, "hi"]
hs = JSON.parse('{"a":1}', symbolize_names: true)
raise "sym" unless hs[:a] == 1
s = JSON.generate({x: [1, 2], ok: true})
raise "gen" unless s == '{"x":[1,2],"ok":true}'
raise "to_json" unless [1, "a"].to_json == '[1,"a"]'
bad = false
begin
  JSON.parse("{bad")
rescue JSON::ParserError
  bad = true
end
raise "err" unless bad
u = JSON.parse('{"ch":"\u0041","em":"\uD83D\uDE00","f":1.5}')
raise "uni" unless u["ch"] == "A" && u["em"] == "😀" && u["f"] == 1.5
trailing = false
begin
  JSON.parse('1 2')
rescue JSON::ParserError
  trailing = true
end
raise "trailing" unless trailing
raise "version" unless JSON::VERSION.to_i >= 2 # multi_json reads it
`)
}

func TestJSONPureFloatRepresentation(t *testing.T) {
	evalJSONPure(t, `
require "json"
floats = [3.0, -0.0, 3.5, 1e6, 1e15, 1e-9, 1e-10]
json = '[3.0,-0.0,3.5,1000000.0,1e+15,0.000000001,1e-10]'
raise JSON.generate(floats) unless JSON.generate(floats) == json
raise "Float type lost" unless JSON.parse(JSON.generate(3.0)).is_a?(Float)
raise "nested Float" unless {a: 3.0}.to_json == '{"a":3.0}'
`)
}

// TestJSONPureGenerateKeywords: generate(obj, opts = nil) has no keyword
// parameters, so keywords alone are the object (MRI 4.1, json 2.21).
func TestJSONPureGenerateKeywords(t *testing.T) {
	evalJSONPure(t, `
require "json"
raise "generate" unless JSON.generate(meta: {a: 1}) == '{"meta":{"a":1}}'
raise "pretty_generate" unless JSON.pretty_generate(a: 1) == "{\n  \"a\": 1\n}"
raise "opts" unless JSON.generate([1], indent: "  ").start_with?("[")
`)
}

// JSON.load as json's on MRI 4.1: String, #read, nil and "", the proc that
// replaces each value depth first, NaN (ActiveSupport::Messages' codec)
func TestJSONLoadPure(t *testing.T) {
	evalJSONPure(t, `require "json"
src = Object.new
def src.read = "[1,2]"
out = []
out << JSON.load('{"a":[1,2,{"b":null}],"c":"x"}')
out << JSON.load(nil) << JSON.load("")
out << JSON.load(src)
seen = []
out << JSON.load("[1,[2,3],{\"k\":4}]", ->(x) { seen << x.inspect; x })
out << JSON.load("[1,{\"k\":2}]", ->(x) { x.is_a?(Integer) ? x * 10 : x })
out << seen
out << JSON.load("NaN").nan? << JSON.load("[-Infinity]")
out << (begin; JSON.load("{bad"); rescue JSON::ParserError => e; e.class; end)
out << JSON.load('"str"') << JSON.parse("[NaN]", allow_nan: true)[0].nan?
want = '[{"a" => [1, 2, {"b" => nil}], "c" => "x"}, nil, nil, [1, 2], [1, [2, 3], {"k" => 4}], [10, {"k" => 20}], ["1", "2", "3", "[2, 3]", "\\"k\\"", "4", "{\\"k\\" => 4}", "[1, [2, 3], {\\"k\\" => 4}]"], true, [-Infinity], JSON::ParserError, "str", true]'
raise "got #{out.inspect}" unless out.inspect == want
`)
}

// to_json lives in JSON::GeneratorMethods, included into Object (json 3.0):
// a module included into Hash or Object later overrides it, as
// ActiveSupport's encoder does
func TestJSONGeneratorMethodsPure(t *testing.T) {
	evalJSONPure(t, `
require "json"
raise "owner" unless Object.instance_method(:to_json).owner == JSON::GeneratorMethods
raise "hash owner" unless Hash.instance_method(:to_json).owner == JSON::GeneratorMethods
module Enc
  def to_json(*) = "enc"
end
class Hash; include Enc; end
class Object; include Enc; end
raise "hash enc #{({a: 1}.to_json)}" unless({a: 1}.to_json == "enc")
raise "object enc" unless Object.new.to_json == "enc"
raise "generate" unless JSON.generate([1, {"a" => nil}]) == '[1,{"a":null}]'
`)
}

// JSON::State and to_json(state): generate calls an object's to_json with a
// State, which ActiveSupport's to_json tells apart from its options (MRI 4.1)
func TestJSONStateToJSONPure(t *testing.T) {
	evalJSONPure(t, `require "json"
class Pt
  def initialize(x) = @x = x
  def to_json(*a) = {pt: @x}.to_json(*a)
end
class Plain
  def to_s = "plain!"
end
module Enc
  def to_json(options = nil)
    options.is_a?(::JSON::State) ? super(options) : "AS(#{self.class})"
  end
end
[Object, Hash, Array, String].each { |k| k.include(Enc) }
out = []
out << JSON.generate([Pt.new(1), {"k" => Pt.new(2)}]) << JSON.generate([Plain.new])
out << {a: 1}.to_json << [1].to_json << "s".to_json << Plain.new.to_json << 5.to_json
out << JSON::State.new.is_a?(JSON::State) << (JSON::State == JSON::Ext::Generator::State)
out << JSON::State.new(indent: "  ").indent << JSON::State.new.to_h.is_a?(Hash) << JSON::State.new(max_nesting: 3).max_nesting
out << JSON.generate({"a" => [Plain.new, nil, true]})
want = '["[{\\"pt\\":1},{\\"k\\":{\\"pt\\":2}}]", "[\\"plain!\\"]", "AS(Hash)", "AS(Array)", "AS(String)", "AS(Plain)", "AS(Integer)", true, true, "  ", true, 3, "{\\"a\\":[\\"plain!\\",null,true]}"]'
raise "got #{out.inspect}" unless out.inspect == want
`)
}
