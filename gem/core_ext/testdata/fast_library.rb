# encoding: utf-8
# Library methods with a fast path in C or Go (go-fast.c, go-string.c, gem/time,
# gem/digest), over the inputs that must take the Ruby definition too. The
# expected output (fast_library.txt) is MRI 4.1's:
#   TZ=Europe/Belgrade ruby -W0 fast_library.rb > fast_library.txt
$n=0
def r
  v = begin
    yield
  rescue Encoding::CompatibilityError
    "incompatible"
  rescue Exception => e
    "#{e.class}: #{e.message}"
  end
  puts "#{$n += 1} #{v.inspect}#{" #{v.encoding}#{" frozen" if v.frozen?}" if String === v}"
end
u="views"; a="ab".encode("US-ASCII"); e="é"; l="\xE9".dup.force_encoding("ISO-8859-1"); b="abc".b; bh="\xFF".b; af="x".dup.force_encoding("US-ASCII"); bad="\xC3".dup
vals=[u,a,e,l,b,bh,af,:s,:é,1,nil,true,1.5,"",[u,a],[],[[],a],[e,[bh]],[nil]]
vals.each{|x| vals.each{|y| ["",",",a,e,nil].each{|s| r{[x,y].join(s)}}; r{[x,[y,x]].join("-")} } ; r{[x].join}; r{[[x]].join("-")}}
c=[1];c<<c; r{c.join}; d=[[[c]]]; r{d.join(",")}
class AS<Array; def join(*) = "AS"; end; r{[AS[1,2],3].join("-")}
o=Object.new; def o.to_str = "TS"; r{[o,1].join(o)}; r{[1,2].join(1)}; class SS<String;end; r{[SS.new("q"),1].join("/").class}
deep=[1]; 40.times{deep=[deep]}; r{deep.join("x")}
# fetch
z=[1,2,[3]]
[0,2,3,-1,-3,-4,1.7,"a",nil].each{|i| r{z.fetch(i)}; r{z.fetch(i,:d)}; r{z.fetch(i){|q|[q,:b]}}; r{z.fetch(i,nil)} }
r{z.fetch(1,2,3)}; r{z.fetch(9,&:to_s)}; r{z.fetch(9,&->(q){q+1})}; r{z.fetch(9,&->(){1})}; r{z.fetch(9){break :br}}
def ret(z) = z.fetch(9){return :ret}
r{ret(z)}
h={a: 1,nil=>2,[1,2]=>3,"s"=>4,1.0=>5}; h.default=9
[:a,nil,[1,2],"s",1,1.0,:zz].each{|k| r{h.fetch(k)}; r{h.fetch(k,:d)}; r{h.fetch(k){|q|[q,:b]}}; r{h.fetch(k,nil)}}
r{h.fetch([5,6]){|p,q|[p,q]}}; r{h.fetch([5,6],&->(p){p})}; r{h.fetch(:q){break 7}}; hi={}.compare_by_identity; k="k"; hi[k]=1; r{hi.fetch("k",0)}; r{hi.fetch(k)}
class HK; def hash = 1; def eql?(o) = true; end; r{ {HK.new=>1}.fetch(HK.new) }
f=Fiber.new{ [1].fetch(5){ Fiber.yield(:y); :after } }; r{[f.resume,f.resume]}
f=Fiber.new{ {}.fetch(5){ Fiber.yield(:y); :after } }; r{[f.resume,f.resume]}
f=Fiber.new{ [1,2].flat_map{|x| Fiber.yield(x); [x,x]} }; r{[f.resume,f.resume,f.resume]}
# |
n=Float::NAN
[[1,1,2],[],[nil,false,nil],["a","a",:a],[1,1.0],[0.0,-0.0],[n,n],[[1],[1]],["é","é".b],["a","a".b,a]].each{|x| [[2,"a"],[],[n],[[1]],[1.0,nil],["é","a"]].each{|y| r{x|y}; r{x.union(y)}}}
s1="q";s2=(["q"]|[]); r{([s1]|[])[0].equal?(s1)}; r{[1]|nil}; r{AS[1,1]|[2]}; r{(AS[1,1]|[2]).class}; o2=Object.new; def o2.to_ary = [7]; r{[1]|o2}
big=(1..40).to_a; r{big|big|[41]}
# concat
q=[1]; r{q.concat(q)}; r{q.concat([2],[3])}; r{q.concat}; r{q.concat(nil)}; r{q.concat(o2)}; r{[1].freeze.concat([])}; r{[1].freeze.concat([2])}; r{AS[1].concat([2]).class}
# flat_map
r{[1,2].flat_map{|x|[x,[x]]}}; r{[1,nil].flat_map{|x|x}}; r{[[1,2],[3,4]].flat_map{|x,y|[y,x]}}; r{[[1,2]].flat_map{|x|x}}; r{[[1,2]].flat_map(&->(x){x})}; r{["a"].flat_map(&:upcase)}; r{[[1],[2]].flat_map(&:first)}
buf=[]; r{[1,2,3].flat_map{|x| buf<<x; buf}}; r{[1].flat_map{o2}}; o3=Object.new; def o3.to_ary = nil; r{[1].flat_map{o3}.size}; o4=Object.new; def o4.to_ary = 1; r{[1].flat_map{o4}}; r{[1,2].flat_map{break 5}}; r{[1].flat_map.class}; r{[1].flat_map.size}
w=[1,2,3]; r{w.flat_map{|x| w.pop; [x]}}; r{AS[1].flat_map{|x|[x]}.class}; r{[1,2].collect_concat{|x|[x]*2}}; mm=Class.new{def method_missing(n,*) = n==:to_ary ? [:mm] : super; def respond_to_missing?(n,p) = n==:to_ary}.new; r{[1].flat_map{mm}}
r{[1].flat_map{raise "x"}}; r{[1,2].flat_map{next}}
# hash consistency
[1,-1,2**62,2**63,2**80,1.5,-0.0,n,"s","é","é".b,"a".b,a,:s,nil,true,Object,[1,"s"],{a: "x"}].each{|x| r{[x.hash==x.hash,x.hash==x.dup.hash,[x].hash==[x].hash,Integer===x.hash]}}
r{0.0.hash==-0.0.hash}; r{["a"].hash==["a".b].hash}; r{"a".hash=="b".hash}; r{1.hash(1)}
class OH; def hash = 5; end; r{[OH.new].hash==[OH.new].hash}
# Data
P=Data.define(:x,:y)
r{P.new(1,2)}; r{P[1,2]}; r{P.new(x:1,y:2)}; r{P.new(y:1,x:2)}; r{P.new("x"=>1,"y"=>2)}; r{P.new(1)}; r{P.new(1,2,3)}; r{P.new}; r{P.new(x:1)}; r{P.new(x:1,y:2,z:3)}; r{P.new(x:1,z:3)}; r{P.new({x:1,y:2})}; r{P.new({x:1,y:2},3)}
r{P.new(1,2).frozen?}; r{P.new(nil,nil)}; r{P.new(1,2){}}; r{P.new(x:1,"y"=>2)}; r{P.new(**{})}; r{P.new(*[1,2])}
P0=Data.define; r{P0.new}; r{P0.new(a:1)}
class PI<Data.define(:a,:b); def initialize(a:,b: 5) = super(a: a.to_s,b:); end
r{PI.new(1)}; r{PI.new(1,2)}; r{PI.new(a:3)}; r{PI.new(b:3)}; r{PI.new(1,2,3)}; r{PI.new(1).with(b:7)}
class PS<P; end; r{PS.new(1,2)}; r{PS.new(x:1,y:2)}; r{PS.new(1)}
class PN<Data.define(:v); def self.new(v) = super(v:v*2); end; r{PN.new(4)}; r{PN[4]}
PB=Data.define(:v){def self.build = new(3); def hi = "hi#{v}"}; r{PB.build.hi}
r{P.new(1,2).send(:initialize,x:1,y:3)}; r{P.instance_method(:initialize).arity}; r{P.method(:new).arity}; r{P.new(1,2).with(y:9)}; r{P.new(1,2)==P.new(x:1,y:2)}; r{P.new(1,2).hash==P.new(1,2).hash}
PK=Data.define(*(1..40).map{|i|:"m#{i}"}); r{PK.new(*1..40).m40}; r{PK.new(**(1..40).to_h{|i|[:"m#{i}",i]}).m33}; r{Data.define(*(1..16).map{|i|:"m#{i}"}).new(*1..16).m16}
PA=Data.define(:x){def initialize(x:) = (super(x:x);@z=1)}; r{PA.new(1)}
class PM<Data.define(:x); prepend(Module.new{def initialize(**k) = super(**k.transform_values{_1.to_i+1})}); end; r{PM.new("4")}; r{PM.new(x:4)}
f=Fiber.new{ Data.define(:q){def initialize(q:) = (Fiber.yield(1);super)}.new(3) }; r{f.resume; f.resume.q}
# tr
H={"<"=>"\\u003c",">"=>"","&"=>"é","\u2028"=>"\\u2028"}
["","abc","a<b","<<>>","é<","\u2028x\u2029","é"*5,"<é&".b,a,"a<".encode("US-ASCII"),l].each{|s| r{t=s.dup; [t.tr!(H),t,t.encoding]}; r{s.tr(H)}; r{t=s.dup; [t.tr!("<>&","abc"),t]}; r{t=s.dup;[t.tr!("^a","b"),t]}; r{t=s.dup;[t.tr!("a-c",""),t]}; r{t=s.dup;[t.tr!("z","a-"),t]}; r{t=s.dup;[t.tr!("",""),t]}}
r{"a<".freeze.tr!(H)}; r{"a".freeze.tr!("z","y")}; r{"a<".tr({"<"=>1})}; r{"a<".tr({"<"=>"\xff".b})}; r{"a<".tr({})}; r{"a\0b".tr({"\0"=>"z"})}; r{SS.new("a<").tr(H).class}; r{t="a<".dup; t.ascii_only?; t.tr!(H); t.tr!("<","é"); [t,t.ascii_only?,t.length]}; r{t="a<".dup; t.ascii_only?; t.tr!({"<"=>"é"}); [t.ascii_only?,t.length]}
# encode
[u,a,e,l,b,bh,af,bad,"".b].each{|s| ["UTF-8",Encoding::UTF_8,"utf-8","US-ASCII",nil,"nope"].each{|t| r{s.encode(t)}}; r{s.encode}; r{s.encode("UTF-8",invalid: :replace)}; r{s.encode("UTF-8","BINARY")}}
r{SS.new("a").encode("UTF-8").class}; r{"a".freeze.encode("UTF-8").frozen?}
# Digest
require 'digest'; %w[MD5 SHA1 SHA256 SHA384 SHA512].each{|x| k=Digest.const_get(x); r{k.hexdigest("é")}; r{k.digest("a")}; r{k.base64digest("a")}; r{k.hexdigest(nil)}; r{k.hexdigest(1)}; r{k.hexdigest(o)}; r{k.hexdigest}; r{k.new.hexdigest("a")}}
class MS<Digest::SHA256; def update(x) = super(x+"!"); end; r{MS.hexdigest("a")}; r{Digest::SHA2.hexdigest("a")}; r{Digest::SHA2.new(512).hexdigest("a")[0,9]}

# Time.new(string)
def rt
  r do
    # the class alone: some of MRI's messages are more exact
    t = begin
      yield
    rescue ArgumentError, RuntimeError
      ArgumentError
    end
    Time === t ? [t.inspect, t.utc?, t.zone, t.utc_offset, t.nsec, t.subsec, t.to_r, t.class] : t
  end
end
strs=["2026-12-30 14:20:11","2026-12-30T14:20:11","2026-12-30 14:20:11.5","2026-12-30 14:20:11.123456789","2026-12-30 14:20:11.1234567891","2026-12-30 14:20:11Z","2026-12-30 14:20:11 UTC","2026-12-30 14:20:11 +09:00","2026-12-30 14:20:11.5+0900","2026-12-30 14:20:11-00:00","2026-12-30 14:20:11 -03:30","2026-12-30 14:20:11   +01:00","2026-12-30 14:20:11 ","2026-12-30 14:20:11 +25:00","2026-12-30 14:20:11 A","2026-12-30 14:20:11 foo","2026-02-30 00:00:00","2026-13-01 00:00:00","2026-00-01 00:00:00","2026-01-00 00:00:00","2026-01-01 24:00:00","2026-01-01 24:00:01","2026-01-01 25:00:00","2026-01-01 23:60:00","2026-01-01 23:59:61","2026-01-01","2026-01-01 10:10","02026-01-01 10:10:10","12026-01-01 10:10:10","2026-01-01  10:10:10"," 2026-01-01 10:10:10","2026-01-01 10:10:10\n","2026-01-01\t10:10:10","2026-07-01 10:10:10","2026-03-29 02:30:00","2026-10-25 02:30:00","2026","","x","2026-01-01 1a:10:10","２026-01-01 10:10:10","2026-01-01 10:10:10.5 Z","2026-01-01 10:10:10.5\0"]
class TS<Time; def self.find_timezone(n)=n=="foo" ? nil : raise("tz #{n}"); end
strs.each{|s| rt{Time.new(s)}; rt{Time.new(s,in:"UTC")}; rt{Time.new(s,in:"+02:00")}; rt{Time.new(s,in:"-00:00")}; rt{Time.new(s,in:3600)}; rt{Time.new(s,in:nil)}; rt{Time.new(s,precision:3)}; rt{Time.new(s,in:"Z",precision:3)}; rt{TS.new(s,in:"UTC")}}
s=strs[0]; rt{Time.new(s,in:"bad")}; rt{Time.new(s,in: :UTC)}; rt{Time.new(s,nil,nil,nil,nil,nil,"UTC",in:"UTC")}; rt{Time.new(s,foo:1)}; rt{Time.new(s.encode("UTF-16LE"))}; rt{Time.new(s.b)}; rt{Time.new(s)+1}; rt{Time.new(s).frozen?}; rt{TS.new(s,in:"foo")}; rt{Time.new(s,in:"é")}
