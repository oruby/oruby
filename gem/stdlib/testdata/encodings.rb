# String encodings against MRI: encodings.txt is what Ruby 4.1.0 prints.
def t(name)
  r = begin; v = yield; v.is_a?(String) ? [v.bytes, v.encoding.name] : v; rescue Exception => e; "#{e.class}: #{e.message}"; end
  puts "#{name} => #{r.inspect}"
end
U = "é"; B = "é".b; A = "a"; AB = "a".b; L = "é".encode("ISO-8859-1"); E = ""; EB = "".b
{ "U"=>U, "B"=>B, "A"=>A, "AB"=>AB, "L"=>L, "E"=>E, "EB"=>EB }.each do |n, x|
  { "U"=>U, "B"=>B, "A"=>A, "AB"=>AB, "L"=>L, "E"=>E, "EB"=>EB }.each do |m, y|
    t("#{n}+#{m}") { x + y }
    t("#{n}<<#{m}") { x.dup << y }
    t("#{n}.concat #{m}") { x.dup.concat(y, y) }
    t("#{n}.prepend #{m}") { x.dup.prepend(y) }
    t("#{n}.insert #{m}") { x.dup.insert(0, y) }
    t("#{n}[0]=#{m}") { s = x.dup; s[0, 0] = y; s }
    t("interp #{n}#{m}") { "#{x}#{y}" } unless x.ascii_only? && y.ascii_only? # MRI: binary for "a".b
    t("#{n}==#{m}") { [x == y, x.eql?(y), x === y, x != y, x.hash == y.hash, [x] == [y], [x].include?(y), [x].index(y), ([x] & [y]).size, [x, y].uniq.size, ({ x => 1 })[y], ({ x => 1, 1 => 2 })[y], ({ [x] => 1 })[[y]]] }
    t("#{n}<=>#{m}") { [x <=> y, x.casecmp(y), x.casecmp?(y)] }
    t("#{n}.include #{m}") { [x.include?(y), x.index(y), x.rindex(y)] }
    t("#{n}.start #{m}") { [x.start_with?(y), x.end_with?(y)] }
    t("join #{n}#{m}") { [x, y].join }
    t("join, #{n}#{m}") { [x, x].join(y) }
    t("bytesplice #{n}#{m}") { s = x.dup; s.bytesplice(0, 0, y); s }
    t("replace #{n}#{m}") { x.dup.replace(y) }
    t("sub #{n}#{m}") { x.sub("a", y) }
    t("compat #{n}#{m}") { [Encoding.compatible?(x, y)&.name] }
    t("case #{n}#{m}") { case x when y then 1 else 2 end }
    t("append_as_bytes #{n}#{m}") { x.dup.append_as_bytes(y) }
  end
end
big = {}; 40.times { |i| big["k#{i}"] = i }; big[U] = :u
t("big") { [big[B], big[U], big["k3".b], big.key?(B)] }
big[B] = :b
t("big2") { [big[B], big[U], big.size, big.delete(B), big[U], big.size] }
%w[UTF-16BE UTF-16LE UTF-32BE UTF-32LE UTF-16 UTF-32].each do |e|
  t("enc #{e}") { "aé€😀".encode(e) }
  t("enc-err #{e}") { "a\xff".encode(e) }
  t("enc-rep #{e}") { "a\xffb".encode(e, invalid: :replace) }
  t("enc-latin #{e}") { L.encode(e) }
  next if e.size < 8
  w = "aé€😀".encode(e)
  t("back #{e}") { w.encode("UTF-8") }
  t("len #{e}") { [w.length, w.size, w.bytesize, w.valid_encoding?, w.ascii_only?, w.chars.map(&:bytes), w[1].bytes, w[1, 2].bytes, w[1..].bytes, w.reverse.encode("UTF-8"), w.codepoints, w.ord, w.inspect] }
  t("eq #{e}") { [w == w.dup, w == "aé€😀", "a".encode(e) == "a", "".encode(e) == ""] }
  t("plus #{e}") { w + "a" }
  t("plus0 #{e}") { w + "" }
  t("0plus #{e}") { "" + w }
  t("plusself #{e}") { (w + w).encode("UTF-8") }
  t("force #{e}") { [w.b.force_encoding(e) == w, w.b.force_encoding(e).encoding.name] }
  t("trunc #{e}") { w.b[0, 3].force_encoding(e).valid_encoding? }
  t("trunc-enc #{e}") { w.b[0, 3].force_encoding(e).encode("UTF-8") }
  t("to latin #{e}") { "é".encode(e).encode("ISO-8859-1") }
  t("euro latin #{e}") { "€".encode(e).encode("ISO-8859-1") }
  t("3arg #{e}") { w.b.encode("UTF-8", e) }
  t("dummy #{e}") { Encoding.find(e).ascii_compatible? }
end
t("lone") { "\xD8\x00".b.force_encoding("UTF-16BE").encode("UTF-8") }
t("lone-rep") { "\xD8\x00\x00a".b.force_encoding("UTF-16BE").encode("UTF-8", invalid: :replace) }
t("bin->utf8") { B.encode("UTF-8") }
t("bin->utf8 ascii") { AB.encode("UTF-8") }
t("bin->utf8 rep") { B.encode("UTF-8", invalid: :replace, undef: :replace) }
t("bin->utf8 inv only") { B.encode("UTF-8", invalid: :replace) }
t("bin->utf8 rep ?") { B.encode("UTF-8", undef: :replace, replace: "?") }
t("bin->utf8 3") { B.encode("UTF-8", "BINARY", invalid: :replace, undef: :replace, replace: "") }
t("utf8->bin") { U.encode("BINARY") }
t("utf8->bin a") { A.encode("BINARY") }
t("utf8->bin rep") { U.encode("BINARY", undef: :replace) }
t("utf8->bin inv") { "\xff".encode("BINARY") }
t("utf8->ascii") { U.encode("US-ASCII") }
t("utf8->ascii rep") { U.encode("US-ASCII", undef: :replace).bytes }
t("utf8->ascii rep ''") { "aé\xffb".encode("US-ASCII", "UTF-8", invalid: :replace, undef: :replace, replace: "").bytes }
t("utf8->ascii fallback") { U.encode("US-ASCII", fallback: ->(c) { "<#{c}>" }).bytes }
t("utf8->ascii xml") { "<é>".encode("US-ASCII", xml: :text).bytes }
t("utf8 xml") { "<é>\"&".encode(xml: :attr) }
t("crlf") { "a\r\nb\rc\n".encode(universal_newline: true) }
t("bin->latin") { B.encode("ISO-8859-1") }
t("latin->bin") { L.encode("BINARY") }
t("unknown") { "a".encode("NOPE") }
t("force unknown") { "a".dup.force_encoding("NOPE") }
t("same enc") { "\xff".encode("UTF-8").bytes }
