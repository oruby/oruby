require "socket"
a, b = UNIXSocket.pair
p a.class, b.class
a.write "hello\n"
p b.gets
b.puts "back"
p a.readpartial(10)
p a.addr, a.peeraddr, b.addr, b.peeraddr, a.path
p a.fileno.is_a?(Integer), a.fileno != b.fileno
p b.read_nonblock(5, exception: false)
begin; b.read_nonblock(5); rescue => e; p e.class, e.message; end
p IO.select([b], nil, nil, 0)
a.write "x"
p IO.select([b], nil, nil, 1) == [[b], [], []]
p b.recv(10)
a.shutdown(Socket::SHUT_WR)
p b.read
b.write "after"
p a.readpartial(9)
a.close
p a.closed?
begin; b.write "z"; b.write "z"; rescue => e; p e.class, e.message; end
b.close
r = UNIXSocket.pair { |x, y| x.write "q"; x.close; $x, $y = x, y; y.read }
p r, $x.closed?, $y.closed?
c, d = UNIXSocket.socketpair
t = Thread.new { d.gets }
c.puts "threaded"
p t.value
p c.close, d.close
a, b = UNIXSocket.pair(Socket::SOCK_DGRAM)
a.send "one", 0
a.send "twotwo", 0
p b.recv(100), b.recv(3)
[a, b].each(&:close)
a, b = UNIXSocket.pair(:STREAM, 0)
a.send "m", 0
p b.recvfrom(10)
a.close_write
p b.read
a.close; b.close
a, b = UNIXSocket.pair("DGRAM"); p a.class; a.close; b.close
begin; UNIXSocket.pair(:FOO); rescue Exception => e; p e.class, e.message; end
begin; UNIXSocket.pair("SOCK_FOO"); rescue Exception => e; p e.class, e.message; end
begin; UNIXSocket.pair(1, 77); rescue Exception => e; p e.class, e.message; end
begin; UNIXSocket.pair(1, 2, 3); rescue Exception => e; p e.class, e.message; end
class Sub < UNIXSocket; end
a, b = Sub.pair; p a.class; a.close; b.close
a,b=UNIXSocket.pair; a.close_read; begin; a.read 1; rescue => e; p e.class,e.message;end; a.close_write; p a.closed?
a,b=UNIXSocket.pair; p a.shutdown(:WR), b.recv(1); p a.shutdown("SHUT_RD"); begin; a.shutdown(:X); rescue => e; p e.class,e.message;end; begin; a.shutdown(9); rescue => e; p e.class,e.message;end
a,b=UNIXSocket.pair; a.close; p b.recvfrom(3); p b.recv(3)
begin; UNIXSocket.pair(nil); rescue Exception => e; p e.class,e.message; end
begin; UNIXSocket.pair(1.5); rescue Exception => e; p e.class,e.message; end
begin; UNIXSocket.pair { raise "in" }; rescue Exception => e; p e.class,e.message; end
p UNIXSocket.pair { |x| break x.class }
p UNIXSocket.pair { |*x| x.size }
p UNIXSocket.pair { |x,y| x.close; 5 }
a,b=UNIXSocket.pair; p a.send("x",0,nil) rescue p $!
p a.sync
a, b = UNIXSocket.pair
b.close
a.close_write
p a.closed?, a.recv(1)
a.close
a, b = UNIXSocket.pair(:DGRAM)
a.send "", 0
p b.recvfrom(9)
a.write "ab"
p b.read_nonblock(1), b.read_nonblock(1, exception: false)
a.close
b.close
a, b = UNIXSocket.pair
a.close_write
begin; a.write "x"; rescue => e; p e.class, e.message; end
begin; a.puts "x"; rescue => e; p e.class, e.message; end
a.close_read
p a.closed?
b.close
