# StringIO: lines, paragraphs, limits and chomp
require "stringio"
["a\r\n\n\nb","a\r\n\r\nb\r\n","\n\na\n\n\n\nb\n","a\n\n","a\r\n\n","a\r","a\nb\r\nc\r","","\n\n\n","a\r\r\n\nb"].each_with_index do |s,i|
  [["",{chomp: true}],["",{}],["\n",{chomp: true}],[nil,{chomp: true}],["\r\n",{chomp: true}],["b",{chomp: true}]].each_with_index do |(sep,kw),j|
    t("#{i}.#{j} readlines"){io=StringIO.new(s);[io.readlines(sep,**kw),io.lineno,io.pos]}
    t("#{i}.#{j} gets"){io=StringIO.new(s);[io.gets(sep,**kw),io.pos]}
    t("#{i}.#{j} each"){io=StringIO.new(s);a=[];io.each_line(sep,**kw){|l|a<<l};a}
    t("#{i}.#{j} limit"){io=StringIO.new(s);[io.gets(sep,3,**kw),io.pos]}
  end
  t("#{i} default"){StringIO.new(s).readlines(chomp: true)}
end
["é€\n\nü","\n\né€\r\n\r\n\n\nü","\r\n\r\na\n\nb"].each_with_index do |s,i|
  (1..12).each{|n| [true,false].each{|c| t("u#{i}.#{n} #{c}"){io=StringIO.new(s);a=[];while l=io.gets("",n,chomp:c);a<<[l,io.pos];end;a}; t("b#{i}.#{n} #{c}"){io=StringIO.new(s.b);a=[];while l=io.gets("",n,chomp:c);a<<[l,io.pos];end;a}; t("l#{i}.#{n} #{c}"){io=StringIO.new(s);a=[];while l=io.gets(n,chomp:c);a<<[l,io.pos];end;a}}}
end
