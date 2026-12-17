package pure

import "testing"

// An Array key holding objects (a user #hash/eql?, or identity) finds an
// equal Array: Rails' query cache keys on [sql, binds] with fresh bind
// objects per query, and missed every lookup before.
func TestHashArrayKeyWithObjects(t *testing.T) {
	out, err := run(t, `
class Attr
  attr_reader :name, :value
  def initialize(n, v); @name = n; @value = v; end
  def ==(o); self.class == o.class && name == o.name && value == o.value; end
  alias eql? ==
  def hash; [self.class, name, value].hash; end
end
h = {}
h[["SELECT 1", [Attr.new("id", 1)]]] = :hit
puts h[["SELECT 1", [Attr.new("id", 1)]]].inspect
puts h[["SELECT 1", [Attr.new("id", 2)]]].inspect
puts [Attr.new("x", 1)].hash == [Attr.new("x", 1)].hash
puts [Attr.new("x", 1)].hash == [Attr.new("x", 2)].hash
o = Object.new
g = {[1, o] => :same}
puts g[[1, o]].inspect
puts g[[1, Object.new]].inspect
r = [1]
r << r
puts({r => :rec}[r].inspect)
puts [1, "a", :b].hash == [1, "a", :b].hash
`)
	if err != nil {
		t.Fatal(err)
	}
	want := ":hit\nnil\ntrue\nfalse\n:same\nnil\n:rec\ntrue\n"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}
