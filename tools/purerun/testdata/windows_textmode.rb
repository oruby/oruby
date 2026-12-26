# Windows text mode of files and pipes. The results are Ruby 4.0.10's on
# Windows; the test turns the mode on elsewhere (cases_test.go).
require "tmpdir"
DIR = Dir.mktmpdir("oruby-textmode")
at_exit { Dir.children(DIR).each { |f| File.delete(File.join(DIR, f)) rescue nil }; Dir.rmdir(DIR) rescue nil }
P = File.join(DIR, "nltest.txt")
def raw = File.binread(P)
S = "a\nb\r\nc\n"
t("text File.write") { [File.write(P, S), raw] }
t("text open w") { File.open(P, "w") { |f| f.write(S); f.puts "x"; f << "y\n"; f.print "z\n"; f.printf("q\n") }; raw }
t("text open wb") { File.open(P, "wb") { |f| f.write(S) }; raw }
t("text open wt") { File.open(P, "wt") { |f| f.write(S) }; raw }
t("text open w binmode") { File.open(P, "w") { |f| f.binmode; f.write(S) }; raw }
t("text open a") { File.binwrite(P, "0\r\n"); File.open(P, "a") { |f| f.write("n\n") }; raw }
File.binwrite(P, "a\r\nb\nc\rd\r\n\r\ne\r\n")
t("text File.read") { File.read(P) }
t("text File.read 4") { File.read(P, 4) }
t("text IO.binread") { IO.binread(P) }
t("text open r") { File.open(P, "r") { |f| f.read } }
t("text open rb") { File.open(P, "rb") { |f| f.read } }
t("text open rt") { File.open(P, "rt") { |f| f.read } }
t("text read n") { File.open(P) { |f| [f.read(2), f.read(3), f.pos] } }
t("text gets") { File.open(P) { |f| [f.gets, f.pos, f.gets, f.pos, f.gets] } }
t("text gets rb") { File.open(P, "rb") { |f| [f.gets, f.gets] } }
t("text readlines") { File.readlines(P) }
t("text readlines chomp") { File.readlines(P, chomp: true) }
t("text readlines para") { File.readlines(P, "") }
t("text readlines rb") { File.readlines(P, mode: "rb") }
t("text foreach") { File.foreach(P).to_a }
t("text each_line") { File.open(P) { |f| f.each_line.to_a } }
t("text each_char") { File.open(P) { |f| f.each_char.to_a.join } }
t("text getc") { File.open(P) { |f| [f.getc, f.getc, f.getc, f.pos] } }
t("text each_byte") { File.open(P) { |f| f.each_byte.to_a.size } }
t("text readpartial") { File.open(P) { |f| f.readpartial(5) } }
t("text sysread") { File.open(P) { |f| f.sysread(5) } }
t("text seek") { File.open(P) { |f| f.gets; f.seek(3); f.read } }
t("text binmode?") { File.open(P) { |f| f.binmode? } }
File.binwrite(P, "ab\r\nc\x1ade\r\n")
t("text ctrl-z read") { File.read(P) }
t("text ctrl-z rb") { File.open(P, "rb") { |f| f.read } }
t("text ctrl-z gets") { File.open(P) { |f| [f.gets, f.gets, f.gets] } }
t("text pipe") { r, w = IO.pipe; w.write("a\nb\r\n"); w.close; r.read }
require "stringio"
R = "a\r\nb\nc\rd\r\n\r\ne\r\n"
W = "0\n1\r\n2"
File.binwrite(P, R)
OPENS = [[], ["r"], ["rt"], ["rb"], ["r+"], ["r:utf-8"], ["r:utf-16le:utf-8"], ["r:iso-8859-1:utf-8"], ["r:iso-8859-1"], ["rb:utf-8"], [{encoding: "utf-8"}], [{encoding: "iso-8859-1:utf-8"}], [{external_encoding: "utf-8"}], [{mode: "r"}], [{mode: "rb"}], [{mode: "rt"}], [{binmode: true}], [{textmode: true}], [{binmode: false}], [{textmode: false}], [{newline: :universal}], [{newline: :lf}], [{newline: :crlf}], [{universal_newline: true}], [{crlf_newline: true}], ["r", {perm: 0644}], [File::RDONLY], ["r:bom|utf-8"], [{autoclose: true}], ["r", {encoding: nil}]]
OPENS.each_with_index do |o, i|
  a = o.dup; kw = a.last.is_a?(Hash) ? a.pop : {}
  t("text o#{i} read") { File.open(P, *a, **kw) { |f| [f.read, f.binmode?, f.external_encoding.to_s, f.internal_encoding.to_s] } }
  t("text o#{i} gets") { File.open(P, *a, **kw) { |f| [f.gets, f.pos, f.gets, f.pos, f.gets, f.pos] } }
  t("text o#{i} chomp") { File.open(P, *a, **kw) { |f| f.readlines(chomp: true) } }
  t("text o#{i} readn") { File.open(P, *a, **kw) { |f| [f.read(3), f.pos, f.getc, f.pos, f.read] } }
  next if a[0].is_a?(String) && a[0] != "r+" && !a[0].start_with?("r") || a[0].is_a?(Integer)
  t("text o#{i} File.read") { File.read(P, **(a[0] ? {mode: a[0]} : {}), **kw) }
  t("text o#{i} File.readlines") { File.readlines(P, **(a[0] ? {mode: a[0]} : {}), **kw) }
  t("text o#{i} File.foreach") { File.foreach(P, **(a[0] ? {mode: a[0]} : {}), **kw).to_a }
end
t("text File.read n") { [File.read(P, 5), File.read(P, 5, 1), File.read(P, nil, 3)] }
t("text File.readlines chomp") { File.readlines(P, chomp: true) }
t("text File.foreach chomp") { File.foreach(P, chomp: true).to_a }
WOPENS = [["w"], ["wt"], ["wb"], ["w+"], ["w:utf-8"], ["w:utf-16le"], ["wb:utf-8"], ["w", {encoding: "utf-8"}], ["w", {binmode: true}], ["w", {textmode: true}], ["w", {newline: :lf}], ["w", {newline: :crlf}], ["w", {newline: :cr}], ["w", {newline: :universal}], ["w", {crlf_newline: true}], ["w", {universal_newline: true}], [{mode: "w"}], [{mode: "wb"}], [File::WRONLY | File::CREAT | File::TRUNC], ["w", 0644]]
WOPENS.each_with_index do |o, i|
  a = o.dup; kw = a.last.is_a?(Hash) ? a.pop : {}
  t("text w#{i} write") { n = File.open(P, *a, **kw) { |f| [f.write(W), f.pos, f.write("é\n", "x\n"), (f << "q\n"; f.pos), f.binmode?] }; [n, raw] }
  t("text w#{i} syswrite") { n = File.open(P, *a, **kw) { |f| f.syswrite(W) }; [n, raw] }
  t("text w#{i} putc") { File.open(P, *a, **kw) { |f| f.putc("\n"); f.putc(10); f.putc("a") }; raw }
  t("text w#{i} binary str") { File.open(P, *a, **kw) { |f| f.write(W.b) }; raw }
  next unless (a[0].nil? || a[0].is_a?(String)) && a[1].nil?
  t("text w#{i} File.write") { [File.write(P, W, **(a[0] ? {mode: a[0]} : {}), **kw), raw] }
end
t("text binwrite") { [File.binwrite(P, W), raw] }
t("text write default kw") { [File.write(P, W, perm: 0644), raw] }
t("text write offset") { File.binwrite(P, "0123456789"); [File.write(P, "a\nb", 2), raw] }
t("text r+ mix") { File.binwrite(P, R); File.open(P, "r+") { |f| f.gets; f.write("Z\n"); f.flush; x = f.gets; [x, f.pos] } + [raw] }
t("text a+ mix") { File.binwrite(P, R); File.open(P, "a+") { |f| f.write("Z\n"); f.rewind; f.read } }
File.binwrite(P, R)
t("text ungetc") { File.open(P) { |f| f.gets; f.ungetc("\n"); [f.gets, f.pos, f.gets, f.pos] } }
t("text ungetbyte pos") { File.open(P) { |f| f.getc; f.ungetbyte(65); [f.pos, f.read] } }
t("text eof seek") { File.open(P) { |f| f.read; [f.eof?, f.pos, f.seek(-3, IO::SEEK_END), f.read, f.pos] } }
t("text seek cur") { File.open(P) { |f| f.gets; f.seek(1, IO::SEEK_CUR); [f.pos, f.read] } }
t("text pos=") { File.open(P) { |f| f.gets; f.pos = 1; [f.getc, f.pos, f.gets, f.pos] } }
t("text binmode later") { File.open(P) { |f| f.gets; f.binmode; [f.pos, f.read] } }
t("text readbyte") { File.open(P) { |f| 5.times.map { f.readbyte } + [f.pos] } }
t("text pread") { File.open(P) { |f| f.pread(5, 0) } }
t("text read buf") { File.open(P) { |f| b = +"x"; [f.read(4, b), b, f.read(nil, b), b] } }
t("text read0") { File.open(P) { |f| [f.read(0), f.pos] } }
t("text readpartial twice") { File.open(P) { |f| [f.readpartial(2), f.pos, f.readpartial(100), f.pos] } }
t("text sysread cr") { File.open(P) { |f| [f.sysread(2), f.sysread(2)] } }
t("text dup") { File.open(P) { |f| g = f.dup; r = [g.gets, g.gets]; g.close; r } }
t("text for_fd") { File.open(P) { |f| g = IO.for_fd(f.fileno, autoclose: false); g.gets } }
t("text IO.new rb") { fd = IO.sysopen(P); g = IO.new(fd, "rb"); r = g.gets; g.close; r }
t("text IO.new r") { fd = IO.sysopen(P); g = IO.new(fd, "r"); r = g.gets; g.close; r }
t("text copy_stream") { File.open(P) { |f| File.open(P + "2", "w") { |g| IO.copy_stream(f, g) } }; r = File.binread(P + "2"); File.delete(P + "2"); r }
t("text copy_stream path") { n = IO.copy_stream(P, P + "2"); r = File.binread(P + "2"); File.delete(P + "2"); [n, r] }
t("text copy io to path") { n = File.open(P) { |f| f.gets; IO.copy_stream(f, P + "2") }; r = File.binread(P + "2"); File.delete(P + "2"); [n, r] }
["x" * 8190 + "\r\n" + "y\r\n", "x" * 8191 + "\r\n" + "y\r\n", "x" * 8191 + "\ry", "x\r\n" * 6000, "\r\r\n\r", "\r"].each_with_index do |s, i|
  File.binwrite(P, s)
  t("text big#{i} read") { v = File.read(P); [v.size, v[-4..], v.hash == s.gsub("\r\n", "\n").hash] }
  t("text big#{i} gets") { File.open(P) { |f| l = f.gets; [l.size, l[-3..], f.pos, f.gets, f.pos] } }
  t("text big#{i} readlines") { v = File.readlines(P); [v.size, v[-1][-3..]] }
end
["a\r\n\x1a", "\x1aabc", "a\x1a\r\nb\r\n\x1ac"].each_with_index do |s, i|
  File.binwrite(P, s)
  t("text z#{i}") { File.open(P) { |f| [f.read, f.eof?, f.pos, f.read, f.gets] } }
  t("text z#{i} r+") { File.open(P, "r+") { |f| f.read } }
  t("text z#{i} lines") { File.readlines(P) }
  t("text z#{i} rt") { File.open(P, "rt") { |f| f.read } }
  t("text z#{i} sysread") { File.open(P) { |f| f.sysread(20) } }
  t("text z#{i} File.read enc") { File.read(P, encoding: "utf-8") }
  t("text z#{i} a+") { File.open(P, "a+") { |f| f.write("!") }; raw }
end
t("text pipe raw") { r, w = IO.pipe; r.binmode; w.write("a\nb\r\n"); w.close; r.read }
t("text pipe wbin") { r, w = IO.pipe; w.binmode; w.write("a\nb\r\n\x1az\r\n"); w.close; [r.gets, r.binmode?, w.closed?, r.read] }
t("text pipe rb wb") { r, w = IO.pipe; w.binmode; r.binmode; w.write("a\nb\r\n"); w.close; r.read }
t("text pipe block") { IO.pipe { |r, w| w << "é\r\n"; w.close; [r.read, r.external_encoding.to_s] } }
require "tempfile"
t("text tempfile") { f = Tempfile.new("x"); f.write("a\n"); f.close; r = File.binread(f.path); f.unlink; r }
t("text tempfile bin") { f = Tempfile.new("x", binmode: true); f.write("a\n"); f.close; r = File.binread(f.path); f.unlink; r }
t("text Kernel#open") { File.binwrite(P, R); open(P) { |f| f.read } }
t("text IO.readlines") { IO.readlines(P) }
t("text load crlf") { File.binwrite("#{DIR}/zz_l.rb", "$zz = <<X\r\na\r\nX\r\n"); load("#{DIR}/zz_l.rb"); File.delete("#{DIR}/zz_l.rb"); $zz }
File.delete(P)
def pp2(s, rb: false, wb: true)
  r, w = IO.pipe
  w.binmode if wb
  r.binmode if rb
  w.write(s)
  w.close
  yield r
end
S2 = "a\r\nb\rc\n\x1ad\r\ne"
t("text pipe2 read"){pp2(S2){|r| r.read}}
t("text pipe2 read n"){pp2(S2){|r| [r.read(4), r.read]}}
t("text pipe2 readpartial"){pp2(S2){|r| [r.readpartial(5), r.readpartial(100)]}}
t("text pipe2 sysread"){pp2(S2){|r| r.sysread(100)}}
t("text pipe2 gets"){pp2(S2){|r| [r.gets,r.gets,r.gets]}}
t("text pipe2 getc"){pp2(S2){|r| 5.times.map{r.getc}}}
t("text pipe2 each_byte"){pp2(S2){|r| r.each_byte.to_a.size}}
t("text pipe2 write text"){pp2("a\nb",rb:true,wb:false){|r| r.read}}
t("text pipe2 puts text"){r,w=IO.pipe; r.binmode; w.puts "a"; w << "b\n"; w.close; r.read}
