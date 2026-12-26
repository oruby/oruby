# Neighbours of the *_hard cases, compared with Ruby 4.1 (2026-12-26).
S=Struct.new(:a,:b)
t("va neg"){S.new(1,2).values_at(-3)}
t("va range"){S.new(1,2).values_at(0..1, 0..3)}
t("va range2"){S.new(1,2).values_at(3..4)}
t("va range2b"){S.new(1,2).values_at(-4..1)}
t("va str"){S.new(1,2).values_at("a")}
t("va float"){S.new(1,2).values_at(1.5)}
t("each_pair size"){S.new(1,2).each_pair.size}
t("select size"){S.new(1,2).select.size}
t("frozen []="){S.new(1,2).freeze[:a]=1}
t("anon rec"){s=Struct.new(:a).new; s.a=s; s.inspect.gsub(/0x\h+/,"0x")}
t("rec hash"){s=S.new(1); s.b=s; s.hash.is_a? Integer}
t("rec to_s arr"){s=S.new(1); s.b=[s]; s.to_s}
D=Data.define(:x)
t("data rec"){a=[]; d=D.new(a); a<<d; d.inspect}
t("anon data"){Data.define.new.inspect}
t("anon data1"){Data.define(:x).new(x:1).inspect}
t("empty struct"){Struct.new("Foo0").new.inspect}
t("data mem="){Data.define(:"a=")}
t("rescue nonmodule"){begin; raise "x"; rescue Object.new; 1; end}
t("rescue str"){begin; raise "x"; rescue "x"; 1; end}
class M1; def self.===(e); raise "inner"; end; end
t("rescue raising ==="){begin; raise "x"; rescue M1; 1; end}
module Mx; def self.===(e); true; end; end
t("rescue module"){begin; raise "x"; rescue Mx; 1; end}
t("rescue splat"){begin; raise "x"; rescue *[Mx]; 1; end}
t("nm kw"){NoMethodError.new("m",:a,[1],receiver:3).receiver}
t("nm pc default"){NoMethodError.new("m",:a,[1]).private_call?}
t("nm priv self"){ begin; self.nope_x(1); rescue NoMethodError; $!.private_call?; end }
t("nm priv fcall"){ begin; nope_x(1); rescue NoMethodError; [$!.private_call?,$!.args]; end }
t("nm priv obj"){ begin; 3.nope_x(1); rescue NoMethodError; $!.private_call?; end }
t("unc catch"){ catch(:x){ throw :y, 9 } }
t("unc obj"){ begin; catch(:x){ throw :y, 9 }; rescue UncaughtThrowError; [$!.tag,$!.value,$!.to_s,$!.message]; end }
t("Integer(nil,exc)"){Integer(nil, exception: false)}
t("Integer(nil,10)"){Integer(nil,10)}
t("Rational nil"){Rational(nil)}
t("Rational nil ef"){Rational(nil, exception:false)}
t("Rational 1,bad"){Rational(1,"bad", exception:false)}
t("Rational obj ef"){Rational(Object.new, exception:false)}
t("Rational 1/0 ef"){Rational(1,0, exception:false)}
t("cyc self"){m=Module.new; m.include(m)}
t("cyc prep"){m=Module.new; m.prepend(m)}
t("cyc prep2"){m=Module.new;n=Module.new; m.prepend(n); n.prepend(m)}
class A; CC=1; def a;end; private def pv;end; protected def pr;end; end
class B<A; end
t("cg"){B.const_get(:CC,false)}
t("cg str"){B.const_get("CC",false)}
t("cg path"){Object.const_get("B::CC",false)}
t("cg inv"){B.const_get("cc")}
t("cg inv2"){B.const_get("CC::")}
t("cg obj"){B.const_get(:String)}
t("cg obj f"){B.const_get(:String,false)}
t("cs str"){B.const_set("Xy z",1)}
t("cs non"){B.const_set(1,1)}
t("cd inv"){B.const_defined?("cc")}
t("pim"){A.public_instance_method(:pr)}
t("pim missing"){A.public_instance_method(:zz)}
t("im mod"){Comparable.instance_method(:zz)}
t("pim mod"){Kernel.public_instance_method(:puts)}
t("frozen class cs"){Class.new.freeze.const_set(:A,1)}
t("frozen class dm"){Class.new.freeze.define_method(:a){}}
class FA; freeze; end
t("frozen named dm"){FA.define_method(:a){}}
t("frozen named def"){class FA; def x;end; end}
t("frozen named attr"){FA.attr_reader(:q)}
t("frozen named alias"){FA.alias_method(:q,:to_s)}
t("frozen named remove"){FA.remove_method(:q)}
t("frozen include"){FA.include(Comparable)}
t("frozen const"){class FA; Q=1; end}
t("frozen cvar"){FA.class_variable_set(:@@a,1)}
t("frozen ivar"){FA.instance_variable_set(:@a,1)}
t("frozen singleton def"){def FA.x;end}
t("dm um"){Class.new{define_method(:q,A.instance_method(:a))}}
t("dm um sub"){Class.new(A){define_method(:q,A.instance_method(:a))}}
t("dm into mod"){Module.new{define_method(:q,A.instance_method(:a))}}
t("dm singleton"){o=Object.new; def o.z;end; Class.new{define_method(:q,o.method(:z))}}
t("dm nil"){Class.new{define_method(:q,3)}}
t("proc<<obj"){o=Object.new; def o.call(x)=x+1; (proc{|x|x*2} << o).call(3)}
t("proc>>1"){proc{} >> 1}
t("meth>>1"){1.method(:+) >> 1}
t("sym proc insp"){:a.to_proc.inspect.gsub(/0x\h+/,"0x")}
t("method miss mod"){Comparable.method(:zz)}
t("method miss sing"){o=Object.new; def o.z;end; o.method(:zz)}
t("method miss nil"){nil.method(:zz)}
t("method nameerr"){begin; 3.method(:zz); rescue NameError; [$!.class,$!.name,$!.receiver]; end}
t("singmeth"){3.singleton_method(:zz)}
t("bt loc"){e=RuntimeError.new;e.set_backtrace(caller_locations(0)); e.backtrace.class}
t("bt []"){e=RuntimeError.new;e.set_backtrace([])}
t("exc no arg frozen"){e=RuntimeError.new("a").freeze; e.exception.equal? e}
class C1; include Comparable; attr_reader :v; def initialize(v)=@v=v; def <=>(o)=@v; end
t("cmp== nil"){C1.new(nil)==3}
t("cmp== float"){C1.new(0.0)==3}
t("cmp== str"){C1.new("x")==3}
t("cmp > nil"){C1.new(nil)>3}
t("cmp > str"){C1.new("x")>3}
t("cmp clamp"){C1.new(nil).clamp(1,2)}
t("btw"){C1.new(nil).between?(1,2)}
t("btw nil"){C1.new(nil).between?(nil,2)}
t("btw int"){1.between?("a",2)}
t("clamp int"){1.clamp("a",2)}
t("clamp int2"){1.clamp(1,"a")}
t("clamp true"){1.clamp(true)}
t("clamp 1"){1.clamp(1)}
t("clamp s"){1.clamp("a")}
t("clamp obj"){1.clamp(Object)}
t("wi off size"){[1,2].each.with_index(1).size}
t("each_with_index size"){[1,2].each.each_with_index.size}
t("wi nil"){[1,2].select.with_index.size}
t("ewo"){[1,2].each.each_with_object([]).size}
t("loop wi"){loop.with_index.size}
t("lz zip size"){(1..3).lazy.zip(1..2).size}
t("lz zip bad"){(1..3).lazy.zip(3)}
t("lz zip eobj"){o=Object.new; def o.each; yield 7; yield 8,9; end; (1..3).lazy.zip(o).to_a}
t("lz zip twice"){z=(1..3).lazy.zip(4..6); [z.to_a,z.to_a]}
t("lz take twice"){z=(1..3).lazy.take(2); [z.to_a,z.to_a]}
t("lz drop twice"){z=(1..3).lazy.drop(2); [z.to_a,z.to_a]}
t("lz dw twice"){z=(1..3).lazy.drop_while{|x|x<2}; [z.to_a,z.to_a]}
t("lz uniq twice"){z=[1,1,2].lazy.uniq; [z.to_a,z.to_a]}
t("lz sizes"){l=(1..10).lazy; [l.size,l.take(20).size,l.drop(20).size,l.zip(1..2).size,l.with_index.size,l.flat_map{}.size,l.compact.size,l.take_while{}.size,l.each_slice(3).size,l.each_with_index.size,l.collect{}.size,l.eager.size,l.tap_each{}.size,(1..).lazy.take(3).size,(1..).lazy.drop(3).size]}
t("lz insp"){(1..3).lazy.map{}.zip(1..2).take(2).inspect}
t("lz wi blk"){(1..3).lazy.with_index{|x,i|}.to_a}
t("lz ewi"){(1..3).lazy.each_with_index.map{|a,b|a*b}.to_a}
t("lz wi nil"){(1..3).lazy.with_index(nil).to_a}
t("lz eager insp"){(1..3).lazy.eager.inspect}
t("lz classes"){l=(1..3).lazy; [l.each_slice(2),l.chunk_while{},l.slice_when{},l.each_entry,l.with_index,l.zip([1]),l.each_with_index].map(&:class)}
t("lz with_object"){(1..3).lazy.with_object([]).class}
class AL; def x; [__method__,__callee__]; end; alias y x; alias_method :z,:x; end
t("callee"){[AL.new.y,AL.new.z,AL.new.send(:y),AL.new.method(:z).call]}
t("um=="){AL.instance_method(:x)==AL.instance_method(:z)}
t("m eql"){a=AL.new;[a.method(:x).eql?(a.method(:y)),a.method(:x).hash==a.method(:y).hash]}
t("full bottom"){e=RuntimeError.new("boom\nx"); e.set_backtrace(["a.rb:1:in 'foo'","b.rb:2"]); [e.full_message(highlight:false,order: :bottom),e.full_message(highlight:false,order: :top),e.full_message(highlight:true),e.full_message(highlight:false)]}
t("full bad"){RuntimeError.new("").full_message(order: :x)}
t("full bad2"){RuntimeError.new("").full_message(highlight:3)}
t("full cause"){begin; begin; raise "a"; rescue; raise "b"; end; rescue; $!.set_backtrace(["q:1"]); $!.cause.set_backtrace(["z:1","z:2"]); $!.full_message(highlight:false); end}
t("more 1"){[1,2].values_at(-4..1)}
t("more 2"){[1,2].values_at(3..4)}
t("more 3"){[1,2].values_at(0..5,1...)}
t("more 4"){Struct.new.new.inspect}
t("more 5"){Struct.new("Foo0").new.inspect}
t("more 6"){[1,2].values_at(3..1)}
t("more 7"){(Enumerator.instance_methods-Enumerator::Chain.instance_methods).sort}
t("more 8"){Comparable.const_get(:String,false)}
t("more 9"){Comparable.const_get(:String)}
t("more 10"){Comparable.const_defined?("String::")}
t("more 11"){Object.const_get("comparable")}
t("more 12"){Object.const_get("Foo::bar")}
t("more 13"){Object.const_get("")}
t("more 14"){Object.const_get(:"Comparable::X")}
t("more 15"){Class.new.const_get(:lower)}
class P0; def method_missing(n,*a)= super; def respond_to_missing?(*)=false; private def pv;end; end
t("more 16"){P0.new.pv}
t("more 17"){P0.new.send(:zz)}
t("more 18"){ begin; P0.new.pv; rescue NoMethodError; [$!.args,$!.name,$!.private_call?]; end }
t("more 19"){1.dup.frozen?}
D=Data.define(:x); t("more 20"){d=D.new(1); [d.dup.frozen?, d.dup.equal?(d), d.clone(freeze:false).frozen?]}
t("more 21"){ p=proc{}; [p.dup==p,p.clone==p,p.dup.equal?(p),p.dup.class, p.clone.equal?(p), p.eql?(p.dup), p.hash==p.dup.hash]}
class PP<Proc;end
t("more 22"){PP.new{1}.dup.class}
t("more 23"){pr=proc{}; pr.instance_variable_set(:@a,1); pr.dup.instance_variable_get(:@a)}
t("more 24"){ (:a.to_proc << 1) }
t("more 25"){ m=1.method(:+); m << nil }
t("more 26"){ Class.new{ attr_accessor :a,:b }.then{|c| [c.instance_method(:a)==c.instance_method(:b), c.new.then{|o|o.method(:a)==o.method(:b)}]}}
t("more 27"){ Struct.new(:a,:b).then{|c| [c.instance_method(:a)==c.instance_method(:b)]}}
def mk(bt=nil, cbt=nil, ccbt: 0, hl: false, order: :top)
  begin
    begin
      begin; raise "c"; rescue; $!.set_backtrace(ccbt) if ccbt!=0; raise "a" ; end if ccbt!=0
      raise "a"
    rescue; $!.set_backtrace(cbt); raise "b"; end
  rescue; $!.set_backtrace(bt); $!.full_message(highlight: hl, order: order); end
end
t("trace 4"){mk(["q:1","q:2","q:3"],["z:1","z:2"],order: :bottom)}
t("trace 5"){mk(["q:1","q:2","q:3"],["z:1","z:2"],order: :bottom,hl:true)}
t("trace 6"){mk(["q:1","q:2","q:3"],["z:1","z:2"],hl:true)}
t("trace 7"){mk((1..12).map{|i|"q:#{i}"},["z:1"],order: :bottom)}
t("trace 8"){mk(["q:1"],["z:1","z:2"],ccbt:["w:1"])}
t("trace 9"){mk(["q:1"],["z:1","z:2"],ccbt:["w:1"],order: :bottom)}
t("trace 10"){e=ArgumentError.new("");e.set_backtrace(["a:1"]);e.full_message(highlight:false)}
t("trace 11"){e=ArgumentError.new("x\n");e.set_backtrace(["a:1"]);e.full_message(highlight:false)}
t("trace 12"){e=ArgumentError.new("x\n\ny");e.set_backtrace(["a:1"]);e.full_message(highlight:true)}
class E1<StandardError; def detailed_message(highlight:, **o)= "DM #{highlight} #{o}"; end
t("trace 13"){e=E1.new("x");e.set_backtrace(["a:1"]);e.full_message(highlight:false,foo:1)}
t("trace 14"){e=E1.new("x");e.set_backtrace(["a:1"]);e.full_message}
t("trace 15"){e=RuntimeError.new("x");e.set_backtrace(["a:1"]);e.full_message(order: nil)}
t("trace 16"){e=RuntimeError.new("x");e.set_backtrace(["a:1"]);e.full_message(1)}
t("trace 18"){e=RuntimeError.new("x");e.set_backtrace(["a"]);[e.backtrace,e.backtrace_locations]}
t("trace 19"){e=RuntimeError.new("x");e.set_backtrace([caller_locations(0)[0],"a"])}
t("trace 20"){RuntimeError.new("x").freeze.set_backtrace(3)}
class E2<StandardError; def message; "mm"; end; end
t("trace 21"){e=E2.new("x");e.set_backtrace(["a:1"]);e.full_message(highlight:false)}
t("trace 22"){A9.x}
