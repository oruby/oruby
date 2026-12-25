# class: IO
require "tmpdir"

def with_tmp
  Dir.mktmpdir do |d|
    yield d
  end
end

t("<<: write") { with_tmp { |d| p = "#{d}/a"; File.open(p, "w") { |f| f << "hi" << 33 }; File.read(p) } }
t("binmode: basic") { with_tmp { |d| p = "#{d}/a"; File.open(p, "w") { |f| f.binmode; [f.binmode?, f.write("ab")] }.last } }
t("binmode?: basic") { with_tmp { |d| File.open("#{d}/a", "wb") { |f| f.binmode? } } }
t("binread: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "hello\nworld"); [IO.binread(p, 5), IO.binread(p, 5, 6)] } }
t("binwrite: basic") { with_tmp { |d| p = "#{d}/a"; n = IO.binwrite(p, "abc"); [n, IO.binread(p)] } }
t("close: and closed?") { with_tmp { |d| f = File.open("#{d}/a", "w"); a = f.closed?; f.close; [a, f.closed?] } }
t("closed?: basic") { with_tmp { |d| f = File.open("#{d}/a", "w"); f.close; f.closed? } }
t("copy_stream: basic") { with_tmp { |d| s = "#{d}/s"; t = "#{d}/t"; IO.binwrite(s, "xyz"); [IO.copy_stream(s, t), IO.binread(t)] } }
t("each: lines") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "a\nb\n"); File.open(p) { |f| f.each.to_a } } }
t("each_byte: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "AB"); File.open(p, "rb") { |f| f.each_byte.to_a } } }
t("each_char: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "aé"); File.open(p, "r:UTF-8") { |f| f.each_char.to_a } } }
t("each_codepoint: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "aé"); File.open(p, "r:UTF-8") { |f| f.each_codepoint.to_a } } }
t("each_line: chomp") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "a\nb\n"); File.open(p) { |f| f.each_line(chomp: true).to_a } } }
t("eof: and eof?") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "x"); File.open(p) { |f| a = f.eof?; f.read; [a, f.eof, f.eof?] } } }
t("eof?: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, ""); File.open(p) { |f| f.eof? } } }
t("fileno: int") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.fileno.is_a?(Integer) } } }
t("flush: returns self") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.flush.equal?(f) } } }
t("foreach: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "1\n2\n"); r = []; IO.foreach(p) { |l| r << l }; r } }
t("getbyte: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "A"); File.open(p, "rb") { |f| [f.getbyte, f.getbyte] } } }
t("getc: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "ab"); File.open(p) { |f| [f.getc, f.getc, f.getc] } } }
t("gets: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "one\ntwo\n"); File.open(p) { |f| [f.gets, f.gets, f.gets] } } }
t("lineno: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "a\nb\n"); File.open(p) { |f| f.gets; a = f.lineno; f.lineno = 10; [a, f.lineno] } } }
t("lineno=: basic") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.lineno = 5; f.lineno } } }
t("pipe: basic") { r, w = IO.pipe; w.write("ok"); w.close; s = r.read; r.close; s }
t("pos: and seek") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "abcd"); File.open(p) { |f| f.read(2); a = f.pos; f.pos = 1; [a, f.pos, f.read(2)] } } }
t("pos=: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "xyz"); File.open(p) { |f| f.pos = 2; f.read } } }
t("print: basic") { with_tmp { |d| p = "#{d}/a"; File.open(p, "w") { |f| f.print("a", "b") }; File.read(p) } }
t("printf: basic") { with_tmp { |d| p = "#{d}/a"; File.open(p, "w") { |f| f.printf("%s=%d", "k", 3) }; File.read(p) } }
t("putc: basic") { with_tmp { |d| p = "#{d}/a"; File.open(p, "w") { |f| f.putc(65); f.putc("BC") }; File.read(p) } }
t("puts: basic") { with_tmp { |d| p = "#{d}/a"; File.open(p, "w") { |f| f.puts("a", "b") }; File.read(p) } }
t("read: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "hello"); File.open(p) { |f| [f.read(2), f.read, f.read] } } }
t("readbyte: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "A"); File.open(p, "rb") { |f| f.readbyte } } }
t("readchar: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "A"); File.open(p) { |f| f.readchar } } }
t("readline: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "x\ny\n"); File.open(p) { |f| [f.readline, f.readline] } } }
t("readlines: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "x\ny\n"); File.open(p) { |f| f.readlines } } }
t("readpartial: basic") { r, w = IO.pipe; w.write("hi"); w.close; s = r.readpartial(10); r.close; s }
t("reopen: missing check") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.respond_to?(:reopen) } } }
t("rewind: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "ab"); File.open(p) { |f| f.read; f.rewind; f.read } } }
t("seek: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "abcd"); File.open(p) { |f| f.seek(2, IO::SEEK_SET); f.read } } }
t("select: pipe ready") { r, w = IO.pipe; w.write("x"); res = IO.select([r], nil, nil, 0.1); ready = !res.nil? && res[0] == [r]; r.close; w.close; ready }
t("set_encoding_by_bom: missing check") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.respond_to?(:set_encoding_by_bom) } } }
t("stat: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "abc"); File.open(p) { |f| f.stat.size } } }
t("sync: basic") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.sync = true; f.sync } } }
t("sync=: basic") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.sync = false; f.sync } } }
t("tell: alias") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "abc"); File.open(p) { |f| f.read(1); f.tell } } }
t("timeout: missing check") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.respond_to?(:timeout) } } }
t("timeout=: missing check") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.respond_to?(:timeout=) } } }
t("to_i: alias") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.to_i == f.fileno } } }
t("to_io: self") { with_tmp { |d| File.open("#{d}/a", "w") { |f| f.to_io.equal?(f) } } }
t("ungetbyte: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "bc"); File.open(p, "rb") { |f| f.ungetbyte(65); f.read } } }
t("ungetc: basic") { with_tmp { |d| p = "#{d}/a"; IO.binwrite(p, "bc"); File.open(p) { |f| f.ungetc("a"); f.read } } }
t("write: basic") { with_tmp { |d| p = "#{d}/a"; n = File.open(p, "w") { |f| f.write("hello") }; [n, File.read(p)] } }
