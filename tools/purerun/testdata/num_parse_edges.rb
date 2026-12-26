def q(s) = puts("#{s}: #{begin; yield.inspect; rescue => e; "#{e.class}: #{e.message}"; end}")
[["1", 1], ["+", 1], [" ", 37], ["", 37], ["1", 37], ["1", -1], ["09", -1], ["-1", -1], ["0x1", -37], ["1", -37], ["08", -10], ["0x1f", 16], ["0x1f", 8], ["0_8"], ["0b_1"], ["1__0"], ["_1"], ["1_"], ["- 1"], [" \n12\t "]].each { |a| q("Integer#{a}") { Integer(*a) } }
q("radix with exception: false") { Integer("1", 1, exception: false) }
q("sign with exception: false") { Integer("+", 1, exception: false) }
o = Object.new
def o.to_int = raise("to_int")
def o.to_i = 3
q("to_int raises") { Integer(o) }
q("unknown keyword") { Integer("1", foo: 1) }
q("UTF-16") { Integer("1".encode("UTF-16LE")) }
q("UTF-16 Float") { Float("1".encode("UTF-16LE")) }
q("Float({})") { Float({}) }
%w[.5 .5i 1+.5i -.1i .1/3 1. . 5e2i].each { |s| q("Complex(#{s})") { Complex(s) }; q("to_c #{s}") { s.to_c } }
bad = "\xFFaa"
[["a", "x"], ["^a", "x"], ["", "x"], ["a", ""]].each { |f, t| %i[tr tr_s tr!].each { |m| q("#{m} #{f}") { bad.dup.send(m, f, t) } }; %i[count delete squeeze].each { |m| q("#{m} #{f}") { bad.send(m, f) }; q("#{m} #{f} binary") { bad.b.send(m, f) } } }
q("tr broken to") { "aab".tr("a", "\xFF") }
