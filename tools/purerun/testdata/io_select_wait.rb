# IO.select and the waits on one IO when they have to wait, not only when
# something is ready at once.
require "socket"
require "io/wait"

def later(&block) = Thread.new { sleep 0.05; block.call }
def names(ready, all) = ready&.map { |list| list.map { |io| all.key(io) } }

r, w = IO.pipe
server = TCPServer.new("127.0.0.1", 0)
all = { r: r, w: w, server: server }

p names(IO.select([server, r], nil, nil, 0.01), all)
t = later { w.write "x" }
p names(IO.select([server, r], nil, nil, 5), all)
t.join
p r.read(1)

t = later { w.write "yz" }
p names(IO.select([r, server], nil, [r], 5), all)
t.join
p r.wait_readable(0).equal?(r), r.read(2), r.wait_readable(0.01)

port = server.connect_address.ip_port
client = nil
t = later { client = TCPSocket.new("127.0.0.1", port) }
p names(IO.select([r, server]), all)
t.join
peer = server.accept
t = later { client.write "hello" }
p peer.wait_readable(5).equal?(peer), peer.readpartial(9)
t.join
p client.wait_writable(1).equal?(client)

# the other end closed is ready too
t = later { w.close }
p names(IO.select([server, r]), all)
t.join
p r.read

# a full pipe
r2, w2 = IO.pipe
nil until w2.write_nonblock("a" * 65_536, exception: false) == :wait_writable
p w2.wait_writable(0.01), IO.select(nil, [w2], nil, 0.01)
t = later { r2.readpartial(1 << 20) }
p names(IO.select([r2], [w2], nil, 5), { r2: r2, w2: w2 })
t.join

# a thread's wait ends when it is raised in or killed; the next is unharmed
r3, w3 = IO.pipe
waiter = Thread.new { IO.select([r3]) rescue $!.message }
sleep 0.05
waiter.raise "stop"
p waiter.value
waiter = Thread.new { r3.wait_readable }
sleep 0.05
waiter.kill
p waiter.join(5).equal?(waiter)
t = later { w3.write "z" }
p names(IO.select([r3], nil, nil, 5), { r3: r3 })
t.join

# many at once, then again over the same descriptors
2.times do
  pipes = Array.new(40) { IO.pipe }
  threads = pipes.each_with_index.map { |(a, _), i| Thread.new { IO.select([a]); [i, a.read(1)] } }
  sleep 0.05
  pipes.each_with_index { |(_, b), i| b.write((97 + i % 26).chr) }
  p threads.map(&:value).map(&:last).join
  pipes.flatten.each(&:close)
end
