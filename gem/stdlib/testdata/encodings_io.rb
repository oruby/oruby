# What is read and written (encodings, $stdout), and Array#index, Thread#backtrace,
# WeakKeyMap: encodings_io.txt is what Ruby 4.1.0 prints.
require "tmpdir"
DIR = Dir.mktmpdir
require "socket"; require "net/http"; require "stringio"
s = TCPServer.new("127.0.0.1", 0); port = s.addr[1]
def one(s, port, data = "é\n"); c = TCPSocket.new("127.0.0.1", port); a = s.accept; a.write data; a.close; r = yield c; c.close; r; end
def p2(n) puts "#{n} => #{(yield rescue "#{$!.class}: #{$!.message}"[0,90]).inspect}" end
p2("read"){one(s,port){|c| c.read.encoding.name}}
p2("readn"){one(s,port){|c| c.read(2).encoding.name}}
p2("gets"){one(s,port){|c| c.gets.encoding.name}}
p2("rp"){one(s,port){|c| c.readpartial(9).encoding.name}}
p2("nb"){one(s,port){|c| sleep 0.05; c.read_nonblock(9).encoding.name}}
p2("recv"){one(s,port){|c| c.recv(9).encoding.name}}
p2("sysread"){one(s,port){|c| c.sysread(9).encoding.name}}
p2("rpbuf"){one(s,port){|c| b=+""; c.readpartial(9,b); b.encoding.name}}
p2("http"){t=Thread.new{a=s.accept; while (l=a.gets) && l!="\r\n"; end; a.write "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nX-A: b\r\n\r\né"; a.close}; r=Net::HTTP.get_response(URI("http://127.0.0.1:#{port}/")); [r.body.encoding.name, r["x-a"].encoding.name]}
p2("pipeb"){r,w=IO.pipe; w.binmode; w.write "é"; w.close; r.binmode; r.read.encoding.name}
File.write(DIR + "/zz_e","é\nb")
p2("each_line rb"){r=nil; File.open(DIR + "/zz_e","rb"){|f| f.each_line{|l| r||=l.encoding.name}}; r}
p2("readline rb"){File.open(DIR + "/zz_e","rb"){|f| f.readline.encoding.name}}
p2("readlines rb"){File.open(DIR + "/zz_e","rb"){|f| f.readlines.first.encoding.name}}
p2("getc rb"){File.open(DIR + "/zz_e","rb"){|f| f.getc.encoding.name}}
p2("readchar rb"){File.open(DIR + "/zz_e","rb"){|f| f.readchar.bytes}}
p2("each_char"){File.open(DIR + "/zz_e"){|f| f.each_char.first.encoding.name}}
p2("foreach"){File.foreach(DIR + "/zz_e", mode: "rb").first.encoding.name}
p2("read0"){File.open(DIR + "/zz_e","rb"){|f| f.read; f.read.encoding.name}}
p2("read lat"){File.read(DIR + "/zz_e", encoding: "ISO-8859-1:UTF-8").bytes}
p2("bom"){File.write(DIR + "/zz_f","\uFEFFab"); File.read(DIR + "/zz_f", encoding: "bom|utf-8").bytes}
p2("setenc"){File.open(DIR + "/zz_e"){|f| f.set_encoding("BINARY"); f.read.encoding.name}}
p2("extenc"){File.open(DIR + "/zz_e","rb"){|f| f.external_encoding.to_s}}
p2("marshalf"){Marshal.load(File.open(DIR + "/zz_m","wb+"){|f| Marshal.dump(["é","é".b,:é],f); f.rewind; f.read}).map{|x| x.to_s.encoding.name}}
p2("sio r"){StringIO.new("é".b).each_line.first.encoding.name}
p2("sio enc"){i=StringIO.new; i.set_encoding("BINARY"); i.write("é"); i.string.encoding.name}
p2("sio wbin"){i=StringIO.new(+"é",'a+'); i.write("é".b); i << "é"; i.print("é".b); i.puts("é".b); i.string.bytes.size}
p2("sio def"){StringIO.new.string.encoding.name}
p2("sio wbin"){i=StringIO.new(+"é",'a+'); i.write("é".b); [i.string.bytes.size, i.string.encoding.name]}
p2("sio def"){i=StringIO.new; i << "é".b; [i.string.encoding.name,i.string.bytes.size]}
p2("sio bin"){i=StringIO.new("".b); i << "é"; [i.string.encoding.name,i.string.bytes.size]}
p2("sio lat"){i=StringIO.new; i << "é".encode("ISO-8859-1"); [i.string.encoding.name,i.string.bytes]}
p2("sio over"){i=StringIO.new(+"éab"); i.write("é".b); i.write("é".b); [i.string.encoding.name,i.string.bytes]}
p2("sio over2"){i=StringIO.new(+"éab"); i.write("x"); [i.string.encoding.name,i.string.bytes]}
p2("euro"){i=StringIO.new("".encode("ISO-8859-1")); i << "é€"; [i.string.encoding.name,i.string.bytes]}
p2("idx"){[3,4,5].index.with_index{|x,i| i==1}}
p2("ridx"){[3,4,5].rindex.each{|x| x<5}}
p2("find_index"){[3,4].find_index.class}
def bt; Thread.current.backtrace; end
p2("bt n"){[bt.size-Thread.current.backtrace(1).size, Thread.current.backtrace(0,1).size, Thread.current.backtrace(500)]}
p2("bl"){Thread.current.backtrace_locations.first.lineno.class}
def slp; Thread.stop; end
t=Thread.new{slp}; sleep 0.05
p2("other"){t.backtrace.any?{|l| l.include?("slp")}}
p2("status"){t.status}
t.wakeup; t.join
p2("dead"){[t.backtrace, t.backtrace_locations]}
m=ObjectSpace::WeakKeyMap.new
k=+"key"; m[k]=1
p2("wk"){[m["key"],m.getkey("key").equal?(k),m.key?("no"),m["no"],m.inspect=~/WeakKeyMap.*size=1/ ? 1 : 0]}
p2("wk2"){m[+"key"]=2; [m["key"],m.getkey("key").equal?(k)]}
p2("wkarr"){a=[1,2]; m[a]=:a; [m[[1,2]],m.getkey([1,2]).equal?(a)]}
S=Struct.new(:a); p2("wks"){s=S.new(1); m[s]=5; m[S.new(1)]}
p2("wkdel"){[m.delete("key"),m.delete("key"),m.delete("zz"){|x| x*2},m["key"]]}
p2("wkclr"){m.clear.equal?(m) && m[[1,2]]}
p2("wkm"){(ObjectSpace::WeakKeyMap.instance_methods(false)-[:inspect]).sort}
o=Object.new; w=ObjectSpace::WeakMap.new; w["a".dup]=1; p2("wm"){[w["a".dup], w.size]}
o=$stdout; $stdout=StringIO.new; puts "a",[1,[2]]; print "b",1; p :c, "d"; pp({a: 1}); putc "x"; $stdout << "y"; printf("%d",3); "é".display; s=$stdout.string; $stdout=o; p s
class W; def initialize; @a=[]; end; attr_reader :a; def write(*x) @a.concat(x); x.sum{|q| q.to_s.size}; end; end
w=W.new; $stdout=w; puts "a"; print "b"; p 1; $stdout=o; p w.a.join
begin; $stdout=Object.new; rescue TypeError=>e; $stdout=o; p e.message; end
o=$>; $>=StringIO.new; puts 1; s=$>.string; $>=o; p s
pp({a: [1]*30, b: "x"*70})
require "fileutils"; FileUtils.rm_rf(DIR)
