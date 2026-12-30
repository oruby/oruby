# Settings of SSLContext and SSLSocket, saved sessions, and how names and
# certificates compare
require "tmpdir"
require "socket"; require "openssl"; require "timeout"
S = OpenSSL::SSL
# a CA and certificates of it, made here: EC keys are quick to make
PKI = {}
def make_cert(name, cn, by: nil, san: nil, ca: false, to: 3600)
  key = OpenSSL::PKey::EC.generate("prime256v1")
  cert = OpenSSL::X509::Certificate.new
  cert.version = 2
  cert.serial = PKI.size + 1
  cert.subject = OpenSSL::X509::Name.parse("/CN=#{cn}")
  cert.issuer = by ? PKI[by][0].subject : cert.subject
  cert.public_key = key
  cert.not_before = Time.now - 7200
  cert.not_after = Time.now + to
  ef = OpenSSL::X509::ExtensionFactory.new
  ef.subject_certificate = cert
  ef.issuer_certificate = by ? PKI[by][0] : cert
  cert.add_extension(ef.create_extension("basicConstraints", ca ? "CA:TRUE" : "CA:FALSE", true))
  cert.add_extension(ef.create_extension("keyUsage", "keyCertSign,cRLSign", true)) if ca
  cert.add_extension(ef.create_extension("subjectAltName", san)) if san
  cert.sign(by ? PKI[by][1] : key, OpenSSL::Digest.new("SHA256"))
  PKI[name] = [cert, key]
end
make_cert("ca", "Test CA", ca: true)
make_cert("srv", "localhost", by: "ca", san: "DNS:localhost,DNS:*.example.com,IP:127.0.0.1")
make_cert("exp", "localhost", by: "ca", san: "DNS:localhost", to: -60)
make_cert("self", "localhost", san: "DNS:localhost")
make_cert("client", "client", by: "ca")
make_cert("cn", "localhost", by: "ca")
def cert(n) = PKI[n][0]
def key(n) = PKI[n][1]
def store = OpenSSL::X509::Store.new.tap { |s| s.add_cert(cert("ca")) }
CA_FILE = File.join(Dir.tmpdir, "oruby-test-set-#{$$}.pem")
File.write(CA_FILE, cert("ca").to_pem)
at_exit { File.delete(CA_FILE) rescue nil }

def ssl(n)
  r = begin; Timeout.timeout(8){yield}.inspect; rescue Exception; "#{$!.class}: #{$!.message}"; end
  puts "#{n}: #{r.gsub(/peeraddr=\S+/,"peeraddr=ADDR").gsub(/0x\h+/,"0x")[0,300]}"
end
def pair(sc: {}, cc: {}, name: "srv", host: "localhost", srv: proc{|s| s.close})
  l=TCPServer.new("127.0.0.1",0); sctx=S::SSLContext.new; sctx.cert=cert(name); sctx.key=key(name); sc.each{|k,v| sctx.send("#{k}=",v)}
  th=Thread.new{ c=l.accept; s=S::SSLSocket.new(c,sctx); s.sync_close=true; begin; s.accept; srv.call(s); rescue Exception; c.close rescue nil; end }
  ctx=S::SSLContext.new; cc.each{|k,v| ctx.send("#{k}=",v)}
  s=S::SSLSocket.new(TCPSocket.new("127.0.0.1",l.addr[1]),ctx); s.sync_close=true; s.hostname=host if host
  s.connect
  r=yield(s,ctx); r
ensure
  s&.close rescue nil; th&.join(3); l&.close
end
def client = (l=TCPServer.new("127.0.0.1",0); ($ls||=[])<<l; yield l if block_given?; S::SSLSocket.new(TCPSocket.new("127.0.0.1",l.addr[1])))
def e = (yield rescue [$!.class,$!.message])
V={verify_mode: S::VERIFY_PEER}
echo=proc{|s| while l=s.gets; s.write(l.upcase); end; s.close}
T12 = {min_version: :TLS1_2, max_version: :TLS1_2}
N = OpenSSL::X509::Name

# names and certificates
name = N.parse("/DC=org/DC=example/CN=localhost/emailAddress=a@b.c/UID=x/O=\u00c5")
rsa = OpenSSL::PKey::RSA.new(2048)
own = OpenSSL::X509::Certificate.new
own.version = 2; own.serial = 7; own.subject = own.issuer = name; own.public_key = rsa
own.not_before = Time.now; own.not_after = Time.now + 60
own.sign(rsa, "SHA256")
read = OpenSSL::X509::Certificate.new(own.to_der)
p name.to_a, read.subject.to_a, read.subject.to_s
p read == own, read == cert("srv"), read == 1, read.subject == name, read.subject.eql?(name), read.subject.hash == name.hash
p read.check_private_key(rsa), read.check_private_key(key("srv"))
[["/CN=a  B", "/CN=A b "], ["/CN=b", "/O=a"], ["/O=b", "/CN=a"], ["/CN=abc", "/CN=b"], ["/CN=a", "/CN=a/O=b"]].each do |a, b|
  x, y = N.parse(a), N.parse(b)
  p [x <=> y, y.cmp(x), x == y, x < y]
end
p N.parse("/CN=a") <=> 1, N.parse("/CN=a") == nil, N.parse("/commonName=a/countryName=HR").to_a
p OpenSSL.fips_mode, OpenSSL::X509::V_ERR_HOSTNAME_MISMATCH, OpenSSL::X509::PURPOSE_SSL_SERVER

# a store's purpose
st = store
p e { st.purpose = 99 }, st.verify(cert("srv")), st.error
st.purpose = OpenSSL::X509::PURPOSE_SSL_SERVER
p st.verify(cert("srv"))

# versions of the socket's own
l = TCPServer.new("127.0.0.1", 0)
sctx = S::SSLContext.new
sctx.add_certificate(cert("srv"), key("srv"))
th = Thread.new do
  loop do
    Thread.new(l.accept) do |c|
      s = S::SSLSocket.new(c, sctx, sync_close: true)
      (s.accept; s.puts "hi"; s.close) rescue c.close
    end
  end
end
connect = proc do |ctx = S::SSLContext.new, &set|
  s = S::SSLSocket.new(TCPSocket.new("127.0.0.1", l.addr[1]), ctx, sync_close: true)
  set&.call(s)
  s.connect
  [s.ssl_version, s.gets, s]
end
ssl("max") { connect.call { |s| s.max_version = :TLS1_2 }.first(2) }
ssl("both") { connect.call { |s| s.min_version = s.max_version = OpenSSL::SSL::TLS1_3_VERSION }.first(2) }
ssl("over the context's") { c = S::SSLContext.new; c.max_version = :TLS1_2; connect.call(c) { |s| s.max_version = :TLS1_3 }.first(2) }
ssl("bogus") { connect.call { |s| s.max_version = :bogus } }

# a session saved as a string
save = proc do |ctx|
  got = nil
  ctx.session_cache_mode = S::SSLContext::SESSION_CACHE_CLIENT
  ctx.session_new_cb = proc { |_, sess| got = sess }
  s = connect.call(ctx)[2]
  s.close
  got || s.session
end
[:TLS1_2, :TLS1_3].each do |version|
  ssl("saved #{version}") do
    ctx = S::SSLContext.new
    ctx.max_version = version
    sess = save.call(ctx)
    sess.timeout = 77
    back = S::Session.new(sess.to_pem)
    der = S::Session.new(sess.to_der)
    s = connect.call(ctx) { |x| x.session = back }[2]
    [back == sess, der.id == sess.id, back.timeout, back.time == sess.time, sess.to_pem.lines.first, sess.to_pem.unpack1("m").class, s.session_reused?, sess.dup == sess]
  end
end
p e { S::Session.new("nothing") }[0]

# certificates
ssl("socket's certificate") do
  a, b = Socket.pair(:UNIX, :STREAM, 0)
  sv = S::SSLSocket.new(a, sctx)
  sv.add_certificate(cert("client"), key("client"))
  t = Thread.new { sv.accept }
  c = S::SSLSocket.new(b)
  c.connect
  t.join
  c.peer_cert_chain.map { |x| x.subject.to_s }
end
def served
  ctx = S::SSLContext.new
  yield ctx
  a, b = Socket.pair(:UNIX, :STREAM, 0)
  t = Thread.new { S::SSLSocket.new(a, ctx).accept }
  c = S::SSLSocket.new(b)
  c.hostname = "example.org"
  c.connect
  t.join
  c.peer_cert_chain.map { |x| x.subject.to_s }
end
ssl("chain from the store") { served { |c| c.add_certificate(cert("srv"), key("srv")); c.cert_store = store } }
ssl("last of a kind") { served { |c| c.add_certificate(cert("srv"), key("srv"), [cert("ca")]); c.add_certificate(cert("client"), key("client")) } }
ssl("added by servername_cb") { served { |c| c.add_certificate(cert("srv"), key("srv")); c.servername_cb = proc { |s, _| s.add_certificate(cert("client"), key("client")); nil } } }
ssl("mismatch") { S::SSLContext.new.add_certificate(cert("srv"), key("client")) }

# security levels
c = S::SSLContext.new
p c.security_level, (c.security_level = 1), c.security_level, e { c.security_level = "a" }
small = OpenSSL::PKey::RSA.new(1024)
weak = OpenSSL::X509::Certificate.new
weak.version = 2; weak.serial = 1; weak.subject = weak.issuer = N.parse("/CN=weak"); weak.public_key = small
weak.not_before = Time.now - 60; weak.not_after = Time.now + 60
weak.sign(small, "SHA256")
ssl("small key at 1") { c.add_certificate(weak, small).equal?(c) || true }
ssl("small key at 2") { c.security_level = 2; c.add_certificate(weak, small) }
c.freeze
p e { c.security_level = 1 }[0]

# what verify_callback says
ssl("own error") do
  a, b = Socket.pair(:UNIX, :STREAM, 0)
  Thread.new { S::SSLSocket.new(a, sctx).accept rescue nil }
  ctx = S::SSLContext.new
  ctx.verify_mode = S::VERIFY_PEER
  ctx.verify_callback = proc { |_, x| x.error = OpenSSL::X509::V_ERR_APPLICATION_VERIFICATION; false }
  s = S::SSLSocket.new(b, ctx)
  [(s.connect rescue $!.class), s.verify_result]
end
th.kill
