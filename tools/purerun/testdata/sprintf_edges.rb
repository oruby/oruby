["%","%+","%-5","%\n","%-\n","%\0","%-\0","%y","%5y","%é","%1$","%1 ","%.3#","%5#d","%1$%","%-%","%<a>","%<a>%","%<a","%5","% ","%5\n","%.","%.\n","a%\nb","%5+s","%.2-s","%1$-s","%*+d","%<a>+d","%-<a>5d","%5<a>d","%<a>-s","%.2<a>s","%<a>5{b}","%<a><b>d","%1$<a>d","%{a}%s","%s%{a}","%<a>1$s","%1$2$s","%5 5s","%.2.2s","%**d","%.2 5s","%0+5d","%50$s","%.99999999999d","%99999999999d","%99999999999$d"].each{|f| [[1,2],[{a: 1,b: 2}],[]].each{|a| r=begin; format(f,*a).inspect; rescue =>e; "#{e.class}: #{e.message.inspect}"; end; puts "#{f.inspect} #{a} => #{r}"}}
def q(s); r=begin; yield.inspect; rescue => e; "#{e.class}: #{e.message}"; end; puts "#{s} => #{r}"; end
q(1){format("%*d",2**40,1)}; q(2){format("%.*f",2**40,1.0)}; q(3){format("%*d",-2**63,1)}; q(4){format("%*d",2**64,1)}
q(5){"%d" % Float::INFINITY}; q(6){"%x" % -Float::INFINITY}; q(7){"%d" % Float::NAN}; q(8){"%f" % nil}; q(9){"%f" % [{a: 1}]}; q(10){"%x" % [{a: 1}]}
q(11){format("%c",-1)}; q(12){format("%c",0x110000)}; q(13){format("%c",2**70)}; q(14){"%s".encode("UTF-16LE") % 1}
$DEBUG=true; q(15){"%d" % [1,2]}; $DEBUG=false
["%f","%.0f","%#.0f","%+.3f","%012.2f","%-12.1f|","% f","%.50f"].each{|f| [1,-1,0,2**80,-10**25,Rational(1,3),Rational(-1,8),Rational(5,2),Rational(-1,1000000000),Rational(7,2)].each{|v| q("#{f} #{v.inspect}"){f % v}}}
q(16){[Float(nil,exception: false),(Float(nil) rescue $!.message),(Float(true) rescue $!.message)]}
[1.5,:a,nil,"s",[],true].each{|v| q([:&,v]){5 & v}; q([:+,v]){v.is_a?(Float) || 5+v}; q([:**,v]){v.is_a?(Float) || 5**v}}
