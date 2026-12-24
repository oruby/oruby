package pure

import "testing"

// keyOfSeen caches "#hash is identity" per class (RClass.identHash); a
// #hash or eql? defined later, on the class, a superclass, an included
// module or an object's singleton class, takes over.
func TestHashIdentityCacheFollowsRedefinition(t *testing.T) {
	out, err := run(t, `
class K; attr_reader :v; def initialize(v) = @v = v; end
a, b = K.new(1), K.new(1)
h = { a => :a }
r = [h[a].inspect, h[b].inspect]
class K
  def hash = @v.hash
  def eql?(o) = o.is_a?(K) && o.v == @v
end
h2 = { a => :a }
r << h2[b].inspect
class L; end
l1, l2 = L.new, L.new
h3 = { l1 => 1 }
r << h3[l2].inspect
module SameHash; def hash = 7; def eql?(o) = true; end
class Object; include SameHash; end
r << { l1 => 1 }[l2].inspect
s = Object.new
r << { s => 1 }[Object.new].inspect
puts r.join(",")
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := ":a,nil,:a,nil,1,1\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
