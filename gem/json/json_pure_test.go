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
