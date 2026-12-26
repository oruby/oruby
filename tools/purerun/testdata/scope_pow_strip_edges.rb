def q(s); r=begin; yield.inspect; rescue => e; "#{e.class}: #{e.message}"; end; puts "#{s} => #{r}"; end
[[-9,2],[3,39],[3,40],[-2,61],[-2,62],[-2,63],[2,61],[2,62],[2,63],[-1,2**61],[46341,4],[3037000500,2],[-3037000500,2],[7,22],[1,2**61],[0,5],[-2**61,2],[10,18],[10,19]].each{|x,y| q("pow #{x} #{y}"){x**y}}
["%f","%.0f","%#.0f","%+.3f","%012.2f","%-12.1f|","% f","%.50f"].each{|f| [1,-1,0,2**80,-10**25,Rational(1,3),Rational(-1,8),Rational(5,2),Rational(-1,1000000000),Rational(7,2)].each{|v| q("#{f} #{v.inspect}"){f % v}}}
["a\xffb ","\xff"," \xff"].each{|s| [[],["a"],["b "],["^a"]].each{|a| %i[strip rstrip lstrip rstrip!].each{|m| q([s,a,m]){s.dup.send(m,*a)}}}}
q(:u){[0xd800,0x110000,0x7fffffff,0x7ff,0x800,0xffff,0x10000].map{|c|[c].pack("U").b}}; q(:u2){[2**31].pack("U")}; q(:u3){[-1].pack("U")}
q(:l){(1..10**15).last(3)}; q(:l2){(1...4).last(10)}; q(:l3){(5..1).last(2)}; q(:l4){(1..3).last(0)}; q(:l5){(..-2**62).last(2)}
module EvA; def self.a; eval("class Kq; def z = 1; end; Cq=5; def dq = 7"); end; def b; eval("class Kb;end; Cb=1; def db = 2"); end; a; end
class EvB; include EvA; end; EvB.new.b
q(:ev){[EvA.constants.sort,EvA.instance_methods.sort,EvB.constants(false),Object.const_defined?(:Kq,false)]}
def topm; eval("class Tk;end; Tc=1; def td = 9"); end; topm; q(:ev2){[Object.const_defined?(:Tk,false),Tc,td]}
o=Object.new; def o.s; eval("Oc=1; def od = 3"); end; o.s;
Zc=Class.new{ eval("def cz = 4; Zd=6"); }; q(:ev4){[Zc.new.cz,Zd]}
EvB.class_eval{ eval("def ce = 5; Ze=7") }; q(:ev5){[EvB.new.ce,Object.const_defined?(:Ze,false)]}
EvB.class_eval("eval('def cs = 6; Zf=8')"); q(:ev6){[EvB.new.cs,EvB.const_defined?(:Zf,false),Object.const_defined?(:Zf,false)]}
o2=Object.new; o2.instance_eval{ eval("def ie = 1") }; q(:ev7){o2.singleton_methods}
class EvC; def self.bn = binding; def bi = binding; class << self; def sb = binding; end; end
EvC.bn.eval("def viab = 1; Vb=1"); EvC.new.bi.eval("def viai = 1; Vi2=1"); EvC.sb.eval("def vias = 1; Vs=1"); q(:ev8){[EvC.instance_methods(false).sort,EvC.constants(false).sort,EvC.singleton_methods.sort,EvC.singleton_class.constants(false)]}
class EvD; define_method(:dd){ eval("def dde = 1; Dd=1") }; end; EvD.new.dd; q(:ev9){[EvD.instance_methods(false),EvD.constants]}
q(:lg){[[1000,10],[8,2],[125,5],[10**15,10],[2**3000,2],[1024,2]].map{|a| Math.log(*a)}}
q(:vis){[Module.new{private :puts}.private_instance_methods(false),Module.new{public :to_s}.instance_methods(false),(Module.new{private :nope} rescue $!.message[0,31])]}
q(:cn){caller(nil)}; q(:cn2){caller_locations(1..,nil).class}
