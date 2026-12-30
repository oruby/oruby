# an exception, throw, return and break out of the block of each method that
# takes one: "[ArgumentError, 5, 6, 8]"
require "tempfile"; require "tmpdir"; require "socket"; require "zlib"; require "stringio"; require "open3"; require "csv"; require "timeout"
f=Dir.tmpdir+"/blk-#{$$}"; File.write(f,"a\nb\n"); File.write(f+".gz", Zlib.gzip("a\nb\n")); srv=TCPServer.new("127.0.0.1",0); pt=srv.addr[1]; Dir.mkdir(f+".d"); File.write(f+".d/x","")
L={
 "IO.pipe"=>->(&b){IO.pipe(&b)}, "File.open"=>->(&b){File.open(f,&b)}, "IO.popen"=>->(&b){IO.popen("cat #{f}",&b)}, "Dir.open"=>->(&b){Dir.open(f+".d",&b)}, "Dir.chdir"=>->(&b){Dir.chdir(f+".d",&b)}, "Dir.mktmpdir"=>->(&b){Dir.mktmpdir(&b)},
 "Tempfile.create"=>->(&b){Tempfile.create("x",&b)}, "Tempfile.open"=>->(&b){Tempfile.open("x",&b)}, "File.foreach"=>->(&b){File.foreach(f,&b)}, "each_line"=>->(&b){File.open(f){|i| i.each_line(&b)}}, "each_byte"=>->(&b){File.open(f){|i| i.each_byte(&b)}}, "each_char"=>->(&b){File.open(f){|i| i.each_char(&b)}},
 "Dir.each_child"=>->(&b){Dir.each_child(f+".d",&b)}, "Dir.foreach"=>->(&b){Dir.foreach(f+".d",&b)}, "Dir.glob"=>->(&b){Dir.glob(f+"*",&b)}, "Kernel.open"=>->(&b){open(f,&b)}, "IO.open"=>->(&b){IO.open(IO.sysopen(f),&b)},
 "TCPSocket.open"=>->(&b){TCPSocket.open("127.0.0.1",pt,&b)}, "Socket.tcp"=>->(&b){Socket.tcp("127.0.0.1",pt,&b)}, "TCPServer.open"=>->(&b){TCPServer.open("127.0.0.1",0,&b)}, "UNIXSocket.pair"=>->(&b){UNIXSocket.pair(&b)},
 "GzipReader.open"=>->(&b){Zlib::GzipReader.open(f+".gz",&b)}, "GzipWriter.open"=>->(&b){Zlib::GzipWriter.open(f+"2.gz",&b)}, "GzipReader.wrap"=>->(&b){Zlib::GzipReader.wrap(StringIO.new(Zlib.gzip("a")),&b)}, "StringIO.open"=>->(&b){StringIO.open("a",&b)}, "StringIO.each"=>->(&b){StringIO.new("a\nb").each_line(&b)},
 "popen3"=>->(&b){Open3.popen3("true",&b)}, "CSV.open"=>->(&b){CSV.open(f,&b)}, "CSV.foreach"=>->(&b){CSV.foreach(f,&b)}, "Timeout"=>->(&b){Timeout.timeout(2,&b)}, "Mutex"=>->(&b){Mutex.new.synchronize(&b)}, "umask"=>->(&b){Signal.list.each(&b)}, "ENV.each"=>->(&b){ENV.each(&b)}, "ObjectSpace"=>->(&b){Array.new(2,&b)},"flock"=>->(&b){File.open(f){|x| x.each_with_index(&b)}}, "Hash.new"=>->(&b){Hash.new(&b)[1]}, "Process.clock"=>->(&b){Integer.sqrt(4).then(&b)}, "Comparable"=>->(&b){[3,1].sort(&b)}, "gsub"=>->(&b){"aa".gsub(/a/,&b)}, "scan"=>->(&b){"aa".scan(/a/,&b)}, "define_method"=>->(&b){Class.new(&b)}, "instance_exec"=>->(&b){1.instance_exec(2,&b)}, "File.write open"=>->(&b){File.open(f+"w","w",&b)},
}
L.each{|n,l| r=[(l.call{|*| raise ArgumentError,"in"} rescue $!.class), (catch(:t){l.call{|*| throw :t,5}; :no})]; m=begin; def z(l)=l.call{|*| return 6}; z(l); rescue Exception; $!.class; end; r << m << (l.call{|*| break 8} rescue $!.class); puts "#{n} #{r}" }
Dir.glob(f+"*").each{|x| File.directory?(x) ? (Dir.children(x).each{|y| File.delete(x+"/"+y)}; Dir.rmdir(x)) : File.delete(x)}
def ex_a = 1.instance_exec(2){|x| return 5}
p((ex_a rescue $!.class))
def ex_b = 1.instance_eval{ return 5}
p((ex_b rescue $!.class))
def ex_c = Class.new{ return 5}
p((ex_c rescue $!.class))
def ex_d(&k) = 1.instance_exec(&k)
def ex_e = ex_d{ return 6}
p((ex_e rescue $!.class))
def ex_f = String.class_eval{ return 7}
p((ex_f rescue $!.class))
def ex_g = String.class_exec(1){ return 7}
p((ex_g rescue $!.class))
l=->(&k){1.instance_exec(&k)}
def ex_h(l) = l.call{ return 8 }
p((ex_h(l) rescue $!.class))
def ex_i = [1].each{ 1.instance_exec{ return 9 } }
p((ex_i rescue $!.class))
def ex_j = Struct.new(:a){ return 1 }
p((ex_j rescue $!.class))
def ex_m = Module.new{ return 1 }
p((ex_m rescue $!.class))
p((IO.pipe{|r,w| raise "a"} rescue $!.message)); x=[1].each{ IO.pipe{|r,w| break 3 } }; p x; def m = IO.pipe{|r,w| return 7}; p m; p IO.pipe{|a,b| 9}; p((IO.pipe{|r,w| begin; 1; ensure; raise "b"; end} rescue $!.message)); p catch(:q){IO.pipe{throw :q, 4}}
