package regexp_test

// subBangProgram: sub! and gsub! search their String in place and make
// nothing when they find no match. The expected answers are MRI 4.1's.
const subBangProgram = `r = []
t = ->(&b) { begin; b.call; rescue Exception => e; [e.class, e.message]; end }
s = +"hello"
"x" =~ /x/
r << s.sub!(/z/, "y") << $~ << s
"x" =~ /x/
r << s.gsub!(/z/, "y") << $~ << s
r << s.sub!(/z/) { raise "no" } << s.gsub!(/z/) { raise "no" }
r << s.sub!(/z/, "l" => "L") << s.gsub!(/z/, "l" => "L")
r << s.sub!(/l/, "L") << s << $~[0] << $~.pre_match
r << s.gsub!(/[lo]/, "l" => "1", "o" => "0") << s
r << s.gsub!(/\d/) { |d| "<#{d}#{$~.begin(0)}>" } << s << $~.string
r << t.() { s.sub!(/z/, 1) } << t.() { s.gsub!(/z/, nil) } << t.() { s.sub!(/z/) }
r << t.() { "a".freeze.sub!(/z/, "y") }.first << t.() { "a".freeze.gsub!(/z/, "y") }.first
o = Object.new
def o.to_str = "conv"
r << (+"abc").sub!(/z/, o) << (+"abc").sub!(/b/, o) << (+"abab").gsub!(/b/, o)
def o.to_str = 5
r << t.() { (+"abc").sub!(/z/, o) }
u = +"zażółć"
r << u.sub!(/q/, "ł") << u.sub!(/ó/, "o") << u.encoding.to_s << u.gsub!(/[żć]/, "_") << u
w = +"aaa"
v = w.dup
r << w.gsub!(/a/, w) << w << v << (+"").sub!(/z/, "") << (+"").sub!(/$/, "e") << (+"ab").gsub!(//, "-")
r << t.() { x = +"ab"; x.sub!(/a/) { x << "long"; "c" } }
b = +"a\xffb".b
r << b.sub!(/z/n, "y") << b.sub!(/b/n, "c") << b << b.encoding.to_s
r << t.() { (+"a\xff").sub!(/z/, "y") }
r << (+"abc").gsub!(/z/).class.to_s
200.times { |i| c = +"word#{i}"; c.sub!(/zz/, ""); c << "s"; r << c if i % 50 == 0 }
r.map { |x| x.inspect }.join("\n")
`

const subBangWant = `nil
nil
"heL<13><04>"
nil
nil
"heL<13><04>"
nil
nil
nil
nil
"heL<13><04>"
"heL<13><04>"
"l"
"he"
"heL<13><04>"
"heL<13><04>"
"heL<13><04>"
"heL<13><04>"
"heL10"
[TypeError, "no implicit conversion of Integer into String"]
[TypeError, "no implicit conversion of nil into String"]
[ArgumentError, "wrong number of arguments (given 1, expected 2)"]
FrozenError
FrozenError
nil
"aconvc"
"aconvaconv"
[TypeError, "can't convert Object into String (Object#to_str gives Integer)"]
nil
"za_oł_"
"UTF-8"
"za_oł_"
"za_oł_"
"aaaaaaaaa"
"aaaaaaaaa"
"aaa"
nil
"e"
"-a-b-"
[RuntimeError, "string modified"]
nil
"a\xFFc"
"a\xFFc"
"ASCII-8BIT"
[ArgumentError, "invalid byte sequence in UTF-8"]
"Enumerator"
"word0s"
"word50s"
"word100s"
"word150s"`
