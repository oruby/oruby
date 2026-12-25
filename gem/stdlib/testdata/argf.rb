# ARGF and the Kernel methods that read it; argf.txt is what Ruby 4.1.0 prints.
require "tmpdir"
ARGV = [] unless defined?(ARGV)
def t(label)
  r = begin
    yield.inspect
  rescue StandardError => e
    e.class.to_s
  end
  puts "#{label}: #{r}"
end
t("respond_to gets") { ["", 1, Object.new].map { |o| o.respond_to?(:gets) } }
Dir.mktmpdir do |dir|
  names = ["a\nb\n", "c\nd", "é\n"].each_with_index.map { |s, i| "#{dir}/f#{i}".tap { |f| File.write(f, s) } }
  ARGV.replace(names)
  t("gets") { [gets, ARGV.size, gets(chomp: true)] }
  t("filename") { ARGF.filename.delete_prefix(dir) }
  t("readline") { [readline, ARGF.filename.delete_prefix(dir), ARGF.lineno] }
  t("getc") { [respond_to?(:getc, true), 1.respond_to?(:readbyte, true)] }
  t("readlines") { readlines }

  other = ->(*fs) { ARGF.class.new(*(fs.empty? ? names : fs)) }
  t("each_line") { other[].each_line.to_a }
  t("each_line chomp") { other[].each_line(chomp: true).to_a }
  t("read") { other[].read }
  t("read n") { a = other[names[0]]; [a.read(3), a.read(3)] }
  t("map") { other[].map(&:chomp) }
  t("bytes") { a = other[]; [a.getbyte, a.getc, a.readchar, a.readbyte] }
  t("eof") { a = other[names[0]]; a.gets; [a.eof?, a.gets, a.eof?] }
  t("lineno") { a = other[]; 3.times { a.gets }; a.lineno }
end
t("after ARGF, respond_to gets") { ["", 1, Object.new].map { |o| o.respond_to?(:gets) } }
t("private") { Object.new.gets }
t("Kernel private") { Kernel.private_method_defined?(:gets) }
t("inspect") { [ARGF.inspect, ARGF.equal?(ARGF)] }
