def q(s); r=begin; yield.inspect; rescue => e; "#{e.class}: #{e.message}"; end; puts "#{s} => #{r}"; end
["x!4a x!4 a","a x!4 a","a@!4a","aaX!2","a x!*","a@5@!3","a2 @!4 @!1a","a@!4_a","a@!*a","aX!*","a3X!2a","a@!0","a@!a","ax!","a@3!a","aX!4a","@!","@*a","a@_3","a@<3","ax_2a","x!16a","X!1","ax!3x!3a","X!0"].each{|f| q("P #{f}"){["a","b","c"].pack(f)}; q("U #{f}"){"abcdefghijklmnopqrst".unpack(f)}; q("O #{f}"){"abcdefghijklmnopqrst".unpack(f,offset: 1)}}
q("e"){"abc".unpack("a x!4 a")}; q("e2"){"abcdef".unpack("a5 X!4 a")}; q("e3"){"abcdef".unpack("a5 @!4 a")};q("e4"){"abc".unpack("@2a@3a@4a")};q("e5"){"abc".unpack("@1a",offset:2)};q("e6"){"abc".unpack("@2a",offset:2)}
q("u1"){"abc def\n".unpack("u")};q("u2"){"#86)C\n#86".unpack("u")};q("u3"){"#86)C".unpack("ua*")};q("u4"){"&86)C\n#86)C\n".unpack("u")}; q("u5"){"\n#86)C\n".unpack("u")}; q("u6"){"#86)C\n\n#86)C\n".unpack("u")}; q("u7"){"a#86)C\n".unpack("u")};q("u8"){"#86)Cxx\n#86)C\n".unpack("u")};q("u9"){"#86)C\r\n#86)C\r\nzz".unpack("ua*")}
q("m1"){"#86)".unpack("m")};q("m2"){"YW-Jj".unpack("m")};q("m3"){"YWJ".unpack("m")};q("m4"){"YQ==YQ==".unpack("ma*")};q("m5"){"YQ".unpack("m0")};q("m6"){"YWJj\n".unpack("m0")};q("m7"){"YWJj".unpack("m0")};q("m8"){"Y".unpack("m")};q("m9"){"YR==".unpack("m0")};q("m10"){"Y=WJj".unpack("m")};q("m11"){"".unpack("m0")}
["\xc3","\xc3a","\x80","\xe3\x81","\xf8\x88\x80\x80\x80","\xc0\x80","\xed\xa0\x80","é","\xf4\x90\x80\x80","\xffa"].each{|s| q("U8 #{s.b.inspect}"){s.unpack("U*")}}
q("n1"){[0].pack("C99999999999999999999")}; q("n2"){"ab".unpack("Cx9223372036854775807C")}; q("n3"){"ab".unpack("C99999999999999999999")}
q("b1"){x=[]; r="abc".unpack("C*"){|c| x << c}; [r,x]}
q("v1"){["\x80\x80".unpack("w"),"\x80\x80".unpack("r"),"".unpack("R3"),"\xff\xff\x7f\x05".unpack("R*"),"\x81\x00".unpack("w")]}
q("v2"){[2**200,-2**200,-1,0,63,64,-64,-65].map{|n| [n].pack("r").unpack1("r")==n}}
q("c1"){[0xd800,0x7fffffff,0x7ff,0x800,0xffff,0x10000].map{|c| [c].pack("U").b}}; q("c2"){[2**31].pack("U")}; q("c3"){[-1].pack("U")}
q("f1"){"a".unpack1("Ca")}; q("f2"){"".unpack1("Ca*")}
