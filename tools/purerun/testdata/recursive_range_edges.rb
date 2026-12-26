def t(n)
  r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end
  puts "#{n} => #{r[0,300]}"
end
def rec(*r) = (a=[]; a.concat(r.map{|x| x==:me ? a : x}); a)
p1=[rec(:me),rec(:me,5),rec(:me,2,3),rec(1,:me),rec(1,:me,2),rec(:me,:me),[1],[[1]]]
p1.each_with_index{|a,i| p1.each_with_index{|b,j| t([i,j]){[a==b,a.eql?(b),a<=>b]} } }
t(1){a=rec(:me);b=rec(:me); a.hash==b.hash}; t(2){a=[1];a<<{k: a}; b=[1]; b<<{k: b}; [a==b,a.eql?(b),a.hash==b.hash]}
St=Struct.new(:a,:b); D=Data.define(:a)
t(3){x=St.new(1);x.b=x;y=St.new(1);y.b=y;[x==y,x.eql?(y),x.hash==y.hash]}
t(4){h={};h[:a]=h;g={};g[:a]=g;[h==g,h.eql?(g),h.hash==g.hash]}
t(5){a=rec(1,:me); h={a=>1}; [h[a],h.key?(a),h[rec(1,:me)]]}
t(6){[[1,2],[1,2]].uniq}; t(7){[1,2].hash==[1,2].hash && [1,2].hash!=[2,1].hash}; t(8){[1].eql?([1.0])}; t(9){[Float::NAN]==[Float::NAN]};t(10){x=Float::NAN;[x].eql?([x])};t(11){[0.0].eql?([-0.0])}; t(12){[0.0]==[-0.0]}
class K; attr_reader :v; def initialize(v)=@v=v; def hash = [@v].hash; def eql?(o)=o.is_a?(K)&&@v==o.v; def ==(o)=eql?(o); end
t(13){{K.new(1)=>2}[K.new(1)]}; t(14){{[K.new(1),2]=>3}[[K.new(1),2]]}; t(15){[K.new(1),K.new(1)].uniq.size}; t(16){[[K.new(1)],[K.new(1)]].uniq.size}; t(17){[K.new(1)].hash==[K.new(1)].hash}
class B; def hash = raise("boom"); end; t(18){[B.new].hash}; t(19){[1,B.new].hash}; t(20){{a: B.new}.hash}; t(21){St.new(B.new,1).hash}; 
class Bn; def hash = 2**100; end; t(26){{Bn.new=>1}.size}; t(27){[Bn.new].hash.class}; class Bs; def hash = "x"; end; t(28){[Bs.new].hash}; 
class E1; def eql?(o)=raise("eq"); def ==(o)=raise("eq2"); def hash = 1; end; t(30){[E1.new].eql?([E1.new])}; t(31){[E1.new]==[E1.new]}; 
t(34){a=rec(:me); (a<=>a)}; t(35){[1,2]<=>[1,"a"]}; t(36){[1]<=>5}; t(37){[]<=>[]}; o=Object.new; def o.to_ary = [1,2]; def o.==(x)=x==[1,2]; t(38){[1,2]<=>o}; t(39){[1,2]==o}
class A2<Array; def eql?(o)=true; def hash = 5; end; t(40){[A2[1]].eql?([[2]])}; 
t(43){["a"].hash=="a".b.then{|x|[x].hash}}; t(44){[1,[2,[3,{a: [4]}]]].hash==[1,[2,[3,{a: [4]}]]].hash}; t(45){[1,2].hash==[1,2].dup.hash}
class M1; attr_accessor :arr; def ==(o); arr.clear; true; end; end; t(46){m=M1.new;a=[m,1,2];m.arr=a; a==[M1.new.tap{_1.arr=[]},1,2]}
t(47){[1].hash.is_a?(Integer)}; t(48){St.new(1,2).hash==St.new(1,2).hash}; t(49){St.new(1,2).hash==[St,1,2].hash}; t(50){D.new([D.new(1)])==D.new([D.new(1)])}
t(51){a=[];40.times{a=[a,a]};b=[];20.times{b=[b,b]}; 1}
# ranges
R=[(1..5),(1...5),(5..1),(1...1),(1.0...1),(5.0...1),(5...1.5),(1..3.5),(1...3.5),(1.5..3),(1.5...3),(..5),(...5),(1..),("a".."e"),("a"..."e"),("e".."a"),("a"..."a"),(:a..:e),(:a...:e),(:aa..:ad),(..."c"),(.."c"),(nil..nil),(1..2**64),(2**64..2**64+3),(2**64...2**64),(Rational(1,2)..3),(1..Rational(7,2)),(1..Float::INFINITY),(-Float::INFINITY..3),("08".."11"),(1.0..2.0),(-2**62..-2**62+2)]
R.each{|r|
 t([r,:max]){r.max}; t([r,:min]){r.min}; t([r,:max0]){next :skip if r.end==2**64||r.end==Float::INFINITY; r.max(0)}; t([r,:max2]){next :skip if r.end==2**64||r.end==Float::INFINITY; r.max(2)}; t([r,:maxneg]){next :skip if r.end==2**64||r.end==Float::INFINITY; r.max(-1)}
 t([r,:maxblk]){next :skip if r.end==2**64||r.end==Float::INFINITY||r==(1..); r.max{|a,b|b<=>a}}
 t([r,:rev]){next :skip if r.end==Float::INFINITY; x=[]; r.reverse_each{|v| x<<v; break if x.size>4}; x}
 t([r,:revsize]){r.reverse_each.size}; t([r,:first0]){r.first(0)}; t([r,:first2]){r.first(2)}; t([r,:first]){r.first}; t([r,:firstneg]){r.first(-1)}
 t([r,:revret]){next :skip if r.begin.nil?||r.end.nil?||r.end==2**64||r.end==Float::INFINITY; r.reverse_each{}.equal?(r)}
 t([r,:to_set]){next :skip if r.end==2**64||r.end==Float::INFINITY; r.to_set}; t([r,:to_a]){next :skip if r.end==2**64||r.end==Float::INFINITY; r.to_a}
 t([r,:minmax]){next :skip if r.end==2**64;r.minmax}; t([r,:count]){next :skip if r.end==Float::INFINITY||r.end==2**64||(r.begin||0)==-Float::INFINITY;r.count}; t([r,:step]){r.step(2).first(2)}; t([r,:last2]){next :skip if r.end==2**64||r.end==Float::INFINITY; r.last(2)}
}
t(60){(1..3).to_set{|x|x*2}}; t(61){(1..3).max(nil)}; t(62){(1..3).max("a")}; t(63){(:a..:c).each_slice(2).to_a}; t(64){(:a..:c).include?(:bb)}; t(65){(:a..:c)===:b};t(66){(:a..).first(3)};t(67){("a"..).first(3)};t(68){(:a..:c).each_with_index.to_a};t(69){(:"1"..:"12").to_a.size}; t(70){(1..3).each_entry.to_a}; t(71){r=(1..3).reverse_each; [r.next,r.next,r.next,(r.next rescue 1)]}
