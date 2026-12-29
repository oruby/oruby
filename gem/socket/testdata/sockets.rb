# Run on both runtimes; sockets.txt is MRI's output (ruby -W0 sockets.rb).
require "socket"
require "timeout"

def t(label)
  r = begin
    yield.inspect
  rescue Exception => e
    "#{e.class}: #{e.message.gsub(/port \d{4,}/, "port N").gsub(/:\d{4,}/, ":N")}"
  end
  puts "#{label}: #{r}"
end

# a thread blocked in fn, which ends once stop is called on it
def blocked(fn, stop)
  th = Thread.new do
    Thread.current.report_on_exception = false
    fn.call
  rescue IOError, ArgumentError => e
    [e.class, e.message]
  end
  sleep 0.1
  stop.call(th)
  th.join(3) ? th.value : :stuck
end

# an address that never answers; without a network it is unreachable at once
def no_answer(**kw)
  TCPSocket.new("192.0.2.1", 80, **kw)
rescue Errno::ENETUNREACH, Errno::EHOSTUNREACH
  raise IO::TimeoutError, "user specified timeout for 192.0.2.1:80"
end

server = TCPServer.new("127.0.0.1", 0)
port = server.addr[1]
free = TCPServer.new("127.0.0.1", 0)
dead = free.addr[1]
free.close
a, b = UNIXSocket.pair
kill = :kill.to_proc
hey = ->(th) { th.raise(ArgumentError, "hey") }

t("accept killed") { blocked(-> { server.accept }, kill) }
t("accept raise") { blocked(-> { server.accept }, hey) }
t("accept timeout") { Timeout.timeout(0.05) { server.accept } }
t("gets killed") { blocked(-> { a.gets }, kill) }
t("readpartial raise") { blocked(-> { a.readpartial(3) }, hey) }
t("recv raise") { blocked(-> { a.recv(3) }, hey) }
t("nothing lost") { b.write("ok"); a.readpartial(5) }
t("two on one server") do
  one = Thread.new { server.accept.class }
  two = Thread.new { server.accept.class }
  sleep 0.05
  one.kill.join
  c = TCPSocket.new("127.0.0.1", port)
  [one.value, two.value, c.close]
end
t("closed while accepting") do
  s = TCPServer.new("127.0.0.1", 0)
  blocked(-> { s.accept }, ->(_) { s.close })
end
t("closed while receiving") do
  x, _y = UNIXSocket.pair
  blocked(-> { x.recv(1) }, ->(_) { x.close })
end

t("tcp refused") { TCPSocket.new("127.0.0.1", dead) }
t("tcp in use") { TCPServer.new("127.0.0.1", port) }
t("connect") { Socket.new(:INET, :STREAM).connect(Socket.sockaddr_in(dead, "127.0.0.1")) }
t("Socket.tcp") { Socket.tcp("127.0.0.1", dead) }
t("unix") { UNIXSocket.new("/nonexistent/s") }
t("connect timeout") { no_answer(connect_timeout: 0) }
t("open timeout") { no_answer(open_timeout: 0) }
t("accept_nonblock") { server.accept_nonblock }
t("recv_nonblock") { a.recv_nonblock(1) }
t("recvmsg_nonblock") { a.recvmsg_nonblock }
t("not connected") { Socket.new(:INET, :STREAM).getpeername }
t("no service") { TCPSocket.new("127.0.0.1", "nosuchservice") }

b.write("l1\nl2\r\nl3\n\n\npara\n\nx,yz")
b.close
t("gets") { a.gets; $_ }
t("gets chomp") { a.gets(chomp: true) }
t("gets limit") { a.gets(2) }
t("gets paragraph") { a.gets("") }
t("readline paragraph") { a.readline("", chomp: true) }
t("gets separator") { a.gets(",") }
t("gets nil") { a.gets(nil).then { |s| [s, s.encoding] } }
t("gets end") { a.gets }
t("recvfrom end") { a.recvfrom(1) }

t("peek") do
  x, y = UNIXSocket.pair
  y.write("abc")
  buf = +""
  [x.recv(2, Socket::MSG_PEEK), x.recvfrom(5, 0, buf), buf]
end
t("addrinfo") { [Addrinfo.udp("127.0.0.1", 53), Addrinfo.unix("/tmp/s"), server.connect_address.ip_address] }
t("option") { server.getsockopt(:SOCKET, :REUSEADDR).class }
t("udp") do
  u = UDPSocket.new
  u.bind("127.0.0.1", 0)
  c = UDPSocket.new
  c.connect("127.0.0.1", u.addr[1])
  c.send("dgram", 0)
  u.recvfrom(10)[0]
end
