# IO#reopen: onto a path, in the IO's own mode or a given one, and onto
# another IO; children see a reopened standard stream.
require "tmpdir"
require "fcntl"

Dir.mktmpdir do |dir|
  a, b, c = %w[a b c].map { |n| File.join(dir, n) }
  t("path in its own mode") do
    f = File.open(a, "w")
    f.print "one"
    fd = f.fileno
    r = f.reopen(b)
    same = f.fileno == fd
    f.print "two"
    f.close
    [r.equal?(f), same, File.basename(f.path), File.read(a), File.read(b)]
  end
  t("append mode") { f = File.open(a, "a"); f.reopen(b); f.print "+"; f.close; File.read(b) }
  t("read mode") { f = File.open(a); f.read; r = [f.eof?, f.reopen(b).eof?, f.lineno, f.gets]; f.close; r }
  t("read mode, no file") { File.open(a) { |f| f.reopen(c) rescue [$!.class, File.exist?(c)] } }
  t("another mode") { File.open(a, "w+") { |f| f.reopen(b, "r"); [f.read, (f.write("y") rescue $!.class)] } }
  t("the given mode stays") { File.open(a, "w") { |f| f.reopen(b, "r"); (f.reopen(c) rescue $!.class) } }
  t("mode: and flags") { File.open(a) { |f| f.reopen(c, mode: "a"); f.fcntl(Fcntl::F_GETFL) & File::APPEND == File::APPEND } }
  t("encodings") do
    File.open(b) do |f|
      r = [f.reopen(b, "r:iso-8859-1").external_encoding, f.binmode?]
      r << f.reopen(b, "rb").external_encoding << f.binmode?
      r << f.reopen(b, "r", encoding: "utf-16le:utf-8").external_encoding << f.internal_encoding
    end
  end
  t("byte order mark") { File.open(b) { |f| f.reopen(c, "r:BOM|utf-8").external_encoding } }
  t("a closed one") { f = File.open(a); f.close; f.reopen(b, "r"); r = [f.closed?, f.read]; f.close; r }
  t("another IO") do
    File.write(c, "l1\nl2\n")
    o = File.open(c)
    o.gets
    f = IO.new(IO.sysopen(a), "r")
    f.reopen(o)
    r = [f.class, f.gets, File.basename(f.path), f.close_on_exec?]
    o.close
    f.close
    r
  end
  t("closed IOs") { f = File.open(a); g = File.open(b); g.close; [(f.reopen(g) rescue $!.message), (g.reopen(f) rescue $!.message)] }
  t("to_io, to_path") do
    g = File.open(c)
    x = Object.new
    x.define_singleton_method(:to_io) { g }
    y = Object.new
    y.define_singleton_method(:to_path) { b }
    File.open(a) { |f| [f.reopen(x).gets, f.reopen(y).gets] }
  end
  t("arguments") { File.open(a) { |f| [[], [1], [nil], [b, "r", 3], [b, "zz"]].map { |x| f.reopen(*x) rescue $!.class } } }
  t("frozen") { File.open(a) { |f| f.freeze.reopen(b) } rescue $!.class }
  t("a pipe's end") { r, w = IO.pipe; w.reopen(a); w << "p"; w.close; [File.read(a), r.read] }
  t("STDOUT for children") do
    saved = STDOUT.dup
    STDOUT.flush
    STDOUT.reopen(a, "w")
    STDOUT.puts "ruby"
    STDOUT.flush
    system("echo child")
    STDOUT.reopen(saved)
    saved.close
    [File.read(a), STDOUT.fileno]
  end
end
