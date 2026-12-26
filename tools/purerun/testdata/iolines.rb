# Reading lines: separators, limits, chomp, lineno and break
P = "/tmp/zz-io-#{$$}"
def w(s)=File.binwrite(P,s)
w("a\nb\r\nc\n\n\n\nd\r\n\r\ne")
t("io lines 1"){IO.readlines(P,"")}
t("io lines 2"){IO.readlines(P,"",chomp:true)}
t("io lines 3"){IO.readlines(P,chomp:true)}
t("io lines 4"){File.open(P){|f|f.readlines("")}}
t("io lines 5"){File.open(P){|f|f.readlines(chomp:true)}}
t("io lines 6"){File.open(P){|f|f.each_line(chomp:true).to_a}}
t("io lines 7"){File.open(P){|f|a=[];while l=f.gets("",chomp:true);a<<l;end;[a,f.lineno]}}
t("io lines 8"){File.open(P){|f|a=[];while l=f.gets("");a<<l;end;a}}
t("io lines 9"){IO.foreach(P,chomp:true).to_a}
t("io lines 10"){IO.foreach(P,"").to_a}
t("io lines 11"){File.open(P){|f|f.each_line{|l|break l}}}
t("io lines 12"){File.open(P){|f|f.each_char{|l|break l}}}
t("io lines 13"){File.open(P){|f|f.each_byte{|l|break l}}}
t("io lines 14"){File.open(P){|f|f.each_codepoint{|l|break l}}}
t("io lines 15"){IO.foreach(P){|l|break l}}
t("io lines 16"){File.open(P){|f|[f.lineno,f.readlines.size,f.lineno]}}
t("io lines 17"){File.open(P,"w"){|f|f.lineno}}
t("io lines 18"){File.open(P,"w"){|f|f.lineno=3}}
w("a\nb\r\nc\n\n\n\nd\r\n\r\ne")
t("io lines 19"){f=File.open(P);f.close;f.lineno}
t("io lines 20"){f=File.open(P);f.close;f.lineno=1}
t("io lines 21"){File.open(P){|f|f.lineno="x"}}
t("io lines 22"){File.open(P){|f|f.lineno=2.7;[f.lineno,f.gets,f.lineno,$.]}}
t("io lines 23"){IO.readlines(P,"\n",chomp:true)}
t("io lines 24"){IO.readlines(P,"b",chomp:true)}
t("io lines 25"){IO.readlines(P,nil)}
t("io lines 26"){IO.readlines(P,3)}
t("io lines 27"){IO.readlines(P,"",4)}
t("io lines 28"){IO.readlines(P,3,chomp:true)}
t("io lines 29"){IO.readlines(P,0)}
w("\n\n\na\n\n")
t("io lines 30"){IO.readlines(P,"")}
t("io lines 31"){IO.readlines(P,"",chomp:true)}
w("aé€\n"); 
t("io lines 32"){File.open(P){|f|f.each_codepoint.to_a}}
t("io lines 33"){File.open(P){|f|f.each_line{}.equal?(f)}}
t("io lines 34"){r,wr=IO.pipe;wr<<"x\ny\r\n";wr.close;[r.lineno,r.each_line(chomp:true).to_a,r.lineno]}
t("io lines 35"){r,wr=IO.pipe;wr<<"a\n\n\nb";wr.close;[r.gets(""),r.gets(""),r.gets("")]}
t("io lines 36"){File.open(P){|f|f.each_line(0){}}}
t("io lines 37"){File.open(P){|f|f.each_line("é").to_a}}
t("io lines 38"){$stdin.lineno}
File.delete(P)
