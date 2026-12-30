# Matching, splitting, slicing and re-tagging ASCII text, in UTF-8 and BINARY:
# the paths in C and Go that answer without a call into Ruby
def e(v) = case v when String then [v,v.encoding.to_s] when Array then v.map{|x|e(x)} when MatchData then [e(v.to_a),e(v.pre_match),e(v.post_match)] else v end
def r(n) = puts("#{n}: #{(begin; e(yield); rescue Exception; [$!.class,$!.message]; end).inspect}")
S=["GET /x HTTP/1.1","a:b:c::","  a  b c  ","",":::"]
S.each_with_index{|s0,i| [s0,s0.b].each_with_index{|s,j| k="#{i}#{j}"
 [/[:\/ ]/,/[:\/ ]/n,/(\w)(:)?/,/(?<q>b)/,/é/,//].each_with_index{|re,q|
  r("#{k} m#{q}"){re.match(s)}; r("#{k} ===#{q}"){[re===s, $~ && [$~[0],$~.pre_match,$1]]}; r("#{k} =~#{q}"){[s=~re,$&,$']}; r("#{k} ?#{q}"){re.match?(s)}; r("#{k} to_s#{q}"){re.match(s)&.named_captures}
  [nil,-1,0,1,2,3].each{|l| r("#{k} sp#{q} #{l}"){l ? s.split(re,l) : s.split(re)}}
  r("#{k} scan#{q}"){s.scan(re)}; r("#{k} sub#{q}"){s.gsub(re,"_")}; r("#{k} sub#{q}"){s.sub(re,"é")}
 }
 [":"," ","::",":".b,"é","é".b,nil].each{|p| [nil,-2,0,1,2,3,99].each{|l| r("#{k} ss#{p.inspect} #{l}"){l ? s.split(p,l) : s.split(p)}}
  next unless p; r("#{k} bi#{p}"){s.byteindex(p)}; r("#{k} i#{p}"){s.index(p,1)}; r("#{k} inc"){s.include?(p)}; r("#{k} cc"){s.casecmp?(p)}; r("#{k} sw"){[s.start_with?(p),s.end_with?(p)]}; r("#{k} rj"){s.rjust(20,p)} }
 [[0],[1],[-1],[99],[-99],[0,2],[1,0],[1,99],[2,-1],[-2,1],[0..1],[1..],[..1],[5..9],[99..],[-2..-1],[0...0],["b"],[/b/]].each{|a| r("#{k} sl#{a}"){t=s.dup; [t.slice!(*a),t]}}
 [Encoding::UTF_8,Encoding::BINARY,Encoding::ASCII_8BIT,Encoding::US_ASCII,Encoding::ISO_8859_1,"UTF-8","binary",nil,3].each{|x| r("#{k} fe#{x}"){t=s.dup.force_encoding(x); [t,t.valid_encoding?,t.ascii_only?,t.length]}}
}}
["0","12","-12","+7","012","1_000"," 12 ","","-","--1","9"*18,"9"*19,"-"+"9"*18,"0x1f","1.5","1a","1\0","-0","00"].each{|s| [[],[10],[16],[2],[nil]].each{|a| r("Int #{s.inspect} #{a}"){Integer(s,*a)}}; r("x"){Integer(s,exception:false)}}
[1,1.9,nil,:a,2**70,Object.new.tap{|o|def o.to_int() = 5}].each{|v| r("Int"){Integer(v)}}; r("priv"){begin; 1.Integer("2"); rescue NoMethodError; :private; end}; r("K"){Kernel.Integer("12")}
r("fz"){"a".freeze.force_encoding("BINARY")}; r("fz"){"abc".freeze.slice!(0)}; r("utf"){t="aéb"; [t.slice!(1),t]}; r("$;"){"a b".b.split}
class SS<String;end; r("sub"){t=SS.new("abc"); [t.slice!(0).class,t.split("b").map(&:class)]}

[2**31 - 1, 2**31, -2**31, -2**31 - 1].each { |l| r("limit #{l}") { ["a,b".split(",", l), "a,b".split(/,/, l)] } }
p String.instance_method(:dedup) == String.instance_method(:-@), "ab".dup.dedup.equal?("ab".dup.dedup)
