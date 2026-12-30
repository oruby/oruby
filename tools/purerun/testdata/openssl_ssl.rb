# OpenSSL::SSL: ssl.rb and buffering.rb are the release's, the rest is
# gem/nethttp/ssl.go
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
CA_FILE = File.join(Dir.tmpdir, "oruby-test-ca-#{$$}.pem")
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
ssl("none"){pair(srv:echo){|s| s.puts "hi"; [s.gets,s.ssl_version,s.cipher.size,s.peer_cert.subject.to_s,s.verify_result,s.hostname,s.peer_cert_chain.size]}}
ssl("peer ok"){pair(cc:V.merge(cert_store:store,verify_hostname:true),srv:echo){|s| s.puts "hi"; [s.gets,s.verify_result,s.post_connection_check("localhost"),s.session_reused?]}}
ssl("ca_file"){pair(cc:V.merge(ca_file:CA_FILE),srv:echo){|s| s.puts "hi"; s.gets}}
ssl("no roots"){pair(cc:V){|s| 1}}
ssl("self"){pair(name:"self",cc:V.merge(cert_store:store)){|s| 1}}
ssl("expired"){pair(name:"exp",cc:V.merge(cert_store:store)){|s| 1}}
ssl("bad host"){pair(host:"other.test",cc:V.merge(cert_store:store,verify_hostname:true)){|s| 1}}
ssl("bad host off"){pair(host:"other.test",cc:V.merge(cert_store:store)){|s| s.post_connection_check("other.test")}}
ssl("ip check"){pair(host:nil,cc:V.merge(cert_store:store)){|s| [s.post_connection_check("127.0.0.1"),e{s.post_connection_check("127.0.0.2")}]}}
ssl("wildcard"){pair(host:"a.example.com",cc:V.merge(cert_store:store,verify_hostname:true)){|s| s.hostname}}
ssl("wildcard2"){pair(host:"a.b.example.com",cc:V.merge(cert_store:store,verify_hostname:true)){|s| s.hostname}}
ssl("cn only"){pair(name:"cn",cc:V.merge(cert_store:store,verify_hostname:true)){|s| s.hostname}}
ssl("verify none result"){pair(cc:{cert_store: OpenSSL::X509::Store.new}){|s| s.verify_result}}
ssl("tls12"){pair(cc:{ssl_version: :TLSv1_2},srv:echo){|s| s.puts "a"; [s.gets,s.ssl_version,s.cipher[1]]}}
ssl("min max"){pair(cc:{min_version: :TLS1_2, max_version: S::TLS1_2_VERSION}){|s| s.ssl_version}}
ssl("no opts"){pair(cc:{options: S::OP_NO_TLSv1_3}){|s| s.ssl_version}}
ssl("bad version"){S::SSLContext.new.min_version = :FOO}
ssl("bad method"){S::SSLContext.new.ssl_version = :FOO}
ssl("bad cipher"){S::SSLContext.new.ciphers = "NOPE"}
ssl("alpn"){pair(sc:{alpn_select_cb: proc{|a| a.last}},cc:{alpn_protocols: %w[h2 http/1.1]}){|s| s.alpn_protocol}}
NEED={verify_mode: S::VERIFY_PEER|S::VERIFY_FAIL_IF_NO_PEER_CERT, ca_file:CA_FILE}
ssl("client cert"){pair(sc:NEED,cc:{cert:cert("client"),key:key("client")},srv:proc{|s| s.puts s.peer_cert.subject.to_s; s.close}){|s| s.gets}}
ssl("cb ok"){log=[];pair(cc:V.merge(cert_store:store,verify_callback:proc{|ok,c| log<<[ok,c.error,c.error_string,c.error_depth,c.current_cert.subject.to_s,c.chain.size]; ok})){|s| 1}; log}
ssl("cb accept"){log=[];r=pair(name:"self",cc:V.merge(cert_store:store,verify_callback:proc{|ok,c| log<<[ok,c.error,c.error_string,c.error_depth]; true})){|s| s.verify_result}; [r,log]}
ssl("cb reject"){pair(cc:V.merge(cert_store:store,verify_callback:proc{|ok,c| false})){|s| 1}}
ssl("sni"){n=nil; pair(sc:{servername_cb: proc{|(s,h)| n=h; nil}}){|s| 1}; n}
ssl("sni ctx"){c2=S::SSLContext.new; c2.cert=cert("self"); c2.key=key("self"); pair(sc:{servername_cb: proc{|(s,h)| c2}}){|s| s.peer_cert.serial.to_i}}
ssl("eof clean"){pair(srv:proc{|s| s.write "ab"; s.close}){|s| [s.read, s.read(1), s.eof?, e{s.sysread(1)}, e{s.readpartial(1)}]}}
ssl("eof raw"){pair(srv:proc{|s| s.write "ab"; s.io.close}){|s| [s.read(2), e{s.read(1)}, e{s.sysread(1)}]}}
ssl("nonblock"){pair(srv:proc{|s| sleep 0.3; s.write "x"; sleep 0.2;s.close}){|s| a=nil; until String===a; a=s.read_nonblock(5,exception:false); s.wait_readable(1) if a==:wait_readable; end; b=e{s.read_nonblock(5)}; c=s.wait_readable(1); sleep 0.1; [a,b,c.class,s.read_nonblock(5,exception:false)]}}
ssl("write_nonblock"){got=nil; x=pair(srv:proc{|s| sleep 0.3; got=s.read.bytesize; s.close}){|s| d="x"*3_000_000; w=0;n=0; while d.bytesize>0; r=s.write_nonblock(d,exception:false); if r==:wait_writable then w+=1; s.wait_writable(2); else n+=r; d=d.byteslice(r..); end; end; s.close_write; sleep 0.4;[n,w>0]}; x+[got]}
ssl("big echo"){pair(srv:proc{|s| x=s.read(5_000_000); s.write(x.reverse); s.close}){|s| d=Random.new(1).bytes(5_000_000); s.write d; s.read==d.reverse}}
ssl("duplex"){pair(srv:proc{|s| w=Thread.new{s.write "a"*2_000_000}; n=s.read(2_000_000).size; w.join; s.puts; s.puts n; s.close}){|s| w=Thread.new{s.write "b"*2_000_000}; a=s.gets.size; w.join; [a,s.gets]}}
ssl("connect_nonblock"){s=client; [s.connect_nonblock(exception:false),e{s.connect_nonblock},s.wait_readable(0.05), e{s.connect(timeout:0.1)}]}
ssl("timeout"){s=client; Timeout.timeout(0.2){s.connect}}
ssl("session"){sess=nil; l=TCPServer.new("127.0.0.1",0); sc=S::SSLContext.new; sc.cert=cert("srv"); sc.key=key("srv"); sv=S::SSLServer.new(l,sc); Thread.new{2.times{c=sv.accept; c.puts "x"; c.close}}
  2.times.map{ ctx=S::SSLContext.new; ctx.session_cache_mode=S::SSLContext::SESSION_CACHE_CLIENT|S::SSLContext::SESSION_CACHE_NO_INTERNAL_STORE; new=nil; ctx.session_new_cb=proc{|s,x| new=x}; s=S::SSLSocket.new(TCPSocket.new("127.0.0.1",l.addr[1]),ctx); s.session=sess if sess; s.connect; s.gets; s.read; sess=new; r=s.session_reused?; s.close; [r,sess.class,sess && (Time.now-sess.time).abs<5]}}
ssl("misc"){pair(srv:echo){|s| [s.sync,s.sync_close,s.closed?,s.context.frozen?,s.pending,s.io.class,s.to_io.class,s.peeraddr[3],s.cert,s.state.class,(s.close;s.closed?),s.close]}}
ssl("after close"){pair{|s| s.close; [e{s.read(1)},e{s.write("a")}]}}
ssl("not started"){s=client; [e{s.sysread(1)},s.peer_cert,s.cipher,s.ssl_version]}
ssl("ctor2"){S::SSLSocket.new($stdout,1)}
ssl("set_params"){c=S::SSLContext.new; r=c.set_params(ssl_version: :TLSv1_2); [r.keys,c.verify_mode,c.verify_hostname,c.cert_store.class]}
ssl("set_params bad"){S::SSLContext.new.set_params(foo: 1).size}
ssl("servername ip"){pair(host:"127.0.0.1",cc:V.merge(cert_store:store,verify_hostname:true)){|s| s.hostname}}
ssl("Name.new") { OpenSSL::X509::Name.new([["DC", "x"], ["CN", "a", 19], ["O", "o"]], { "O" => 22 }).add_entry("OU", "u").to_a }
ssl("ca_file missing") { c = S::SSLContext.new; c.ca_file = "/nonexistent.pem"; c.setup rescue $!.class }
ssl("verify_callback raises") {
  srv = TCPServer.new("127.0.0.1", 0)
  th = Thread.new { s = srv.accept; c = S::SSLContext.new; c.cert = cert("srv"); c.key = key("srv"); S::SSLSocket.new(s, c).accept rescue 0 }
  c = S::SSLContext.new; c.verify_mode = 1; c.cert_store = store
  c.verify_callback = proc { raise "in the callback" }
  x = S::SSLSocket.new(TCPSocket.new("127.0.0.1", srv.addr[1]), c)
  r = begin; x.connect; rescue RuntimeError; [$!.class, $!.message, x.verify_result]; end
  x.io.close; th.join
  r
}
ssl("ssl_shutdown") {
  srv = TCPServer.new("127.0.0.1", 0); q = Queue.new
  th = Thread.new { s = srv.accept; c = S::SSLContext.new; c.cert = cert("srv"); c.key = key("srv"); x = S::SSLSocket.new(s, c).accept; l = x.gets; x.puts l; e = x.eof?; q.pop; [e, x.ssl_shutdown] }
  x = S::SSLSocket.new(TCPSocket.new("127.0.0.1", srv.addr[1])).connect
  x.puts "abc"
  r = [x.ssl_shutdown, x.gets, x.ssl_shutdown]
  q << 1
  x.wait_readable
  r + [x.ssl_shutdown, th.value]
}
