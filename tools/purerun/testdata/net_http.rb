# net/http against a scripted server: what the release's code does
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

require "net/http"; require "net/https"; require "stringio"; require "zlib"; require "tempfile"; require "timeout"
def http(n) = puts("#{n}: "+(begin; Timeout.timeout(8){yield}.inspect; rescue Exception; "#{$!.class}: #{$!.message}"; end).gsub(/(127\.0\.0\.1|localhost):\d+/,'\1:PORT').gsub(/0x\h+/,"0x").gsub(/\bport \d+/,"port N")[0,600])
def gz(s) = StringIO.new("".b).then{|io| z=Zlib::GzipWriter.new(io); z.mtime=1; z.write s; z.close; io.string}
def req(c)
  h="".b; while (l=c.gets) && l!="\r\n"; h<<l; end
  return nil if h.empty?
  if h=~/^content-length: (\d+)/i then b=c.read($1.to_i)
  elsif h=~/^transfer-encoding: chunked/i then b="".b; while (n=c.gets.to_i(16))>0; b<<c.read(n); c.gets; end; c.gets; end
  [h,b]
end
def serve(ssl=false)
  l=TCPServer.new("127.0.0.1",0); s=l
  if ssl then x=OpenSSL::SSL::SSLContext.new; x.cert=cert("srv"); x.key=key("srv"); s=OpenSSL::SSL::SSLServer.new(l,x); end
  Thread.new{ loop{ c=(s.accept rescue next); Thread.new(c){|c| begin; n=0; while r=req(c); n+=1; h,b=r; m,path,_=h.lines[0].split
    resp=->(body,hd={},st="200 OK"){ c.write "HTTP/1.1 #{st}\r\n"+hd.map{|k,v|"#{k}: #{v}\r\n"}.join+(hd["Transfer-Encoding"]||hd[:nolen] ? "" : "Content-Length: #{body.bytesize}\r\n")+"\r\n"+(m=="HEAD" ? "" : body)}
    case path
    when "/echo" then resp["#{m} #{b.inspect} #{h.lines[1..].map(&:chomp).reject{_1=~/^host/i}.sort.join("|")}"]
    when "/n" then resp[n.to_s]
    when "/chunked" then resp["4\r\nWiki\r\n6;x=y\r\npedia \r\n0\r\nX-T: 1\r\n\r\n",{"Transfer-Encoding"=>"chunked"}]
    when "/gzip" then resp[gz("zipped "*50),{"Content-Encoding"=>"gzip","Content-Type"=>"text/plain; charset=utf-8"}]
    when "/close" then c.write "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\nuntil eof"; break
    when "/short" then c.write "HTTP/1.1 200 OK\r\nContent-Length: 50\r\n\r\nabc"; break
    when "/drop" then break
    when "/dropafter" then resp["bye"]; break
    when "/slow" then sleep 1; resp["late"]
    when "/redir" then resp["",{"Location"=>"/n"},"302 Found"]
    when "/404" then resp["nope",{},"404 Not Found"]
    when "/304" then c.write "HTTP/1.1 304 Not Modified\r\nETag: x\r\n\r\n"
    when "/bad" then c.write "garbage\r\n\r\n"; break
    when "/cookies" then c.write "HTTP/1.1 200 OK\r\nSet-Cookie: a=1\r\nSet-Cookie: b=2\r\nX-Fold: a\r\n b\r\nContent-Length: 0\r\n\r\n"
    when "/100" then c.write "HTTP/1.1 100 Continue\r\n\r\n"; resp[b.to_s]
    when "/103" then c.write "HTTP/1.1 103 Early Hints\r\nLink: </a>\r\n\r\n"; resp["after"]
    when "/big" then resp["x"*3_000_000]
    when "/len" then resp[b.bytesize.to_s]
    when "/multi" then resp[b.gsub(/-{4,}\S*|[\w-]{40,}/,"BND")]
    when "/auth" then resp[h[/^authorization: (.*)\r/i,1].to_s]
    else resp["root"]; end
  end; rescue SystemCallError, IOError, OpenSSL::SSL::SSLError; ensure; c.close rescue nil; end}}}
  l.addr[1]
end
P1=serve; P2=serve(true)
def get(path,**o,&b) = Net::HTTP.start("localhost",P1,**o,&b||proc{|h| r=h.get(path); [r.code,r.body]})
http("get"){Net::HTTP.get(URI("http://127.0.0.1:#{P1}/"))}
http("get_response"){r=Net::HTTP.get_response("127.0.0.1","/404",P1); [r.class,r.code,r.message,r.http_version,r.body,(r.value rescue $!.class)]}
http("post_form"){Net::HTTP.post_form(URI("http://127.0.0.1:#{P1}/echo"),"a"=>"1 2","b"=>%w[x y]).body}
http("post"){Net::HTTP.post(URI("http://127.0.0.1:#{P1}/echo"),"{}","Content-Type"=>"application/json").body}
http("put"){Net::HTTP.put(URI("http://127.0.0.1:#{P1}/echo"),"d","X-A"=>"1").body}
http("keepalive"){Net::HTTP.start("localhost",P1){|h| 3.times.map{h.get("/n").body}}}
http("chunked"){get("/chunked")}
http("gzip"){Net::HTTP.start("localhost",P1){|h| r=h.get("/gzip"); [r.body.size,r["content-encoding"],r.body.encoding,r.type_params]}}
http("gzip raw"){Net::HTTP.start("localhost",P1){|h| r=h.get("/gzip","Accept-Encoding"=>"identity"); [r["content-encoding"],r.body.size>20]}}
http("body encoding"){Net::HTTP.start("localhost",P1){|h| h.response_body_encoding=true; r=h.get("/gzip"); r.body.encoding}}
%w[/close /short /drop /bad /304 /103 /redir].each{|x| http(x){get(x)}}
http("reconnect"){Net::HTTP.start("localhost",P1){|h| [h.get("/dropafter").body,(sleep 0.05;h.get("/n").body)]}}
http("head"){Net::HTTP.start("localhost",P1){|h| r=h.head("/big"); [r.body,r.content_length]}}
http("cookies"){Net::HTTP.start("localhost",P1){|h| r=h.get("/cookies"); [r.get_fields("set-cookie"),r["x-fold"],r.to_hash]}}
http("read_body"){Net::HTTP.start("localhost",P1){|h| n=0;k=0; h.request_get("/big"){|r| r.read_body{|s| n+=s.bytesize;k+=1}}; [n,k>1]}}
http("read_timeout"){get("/slow",read_timeout:0.1,max_retries:0)}
http("refused"){Net::HTTP.start("127.0.0.1",1){}}
http("expect 100"){Net::HTTP.start("localhost",P1){|h| h.continue_timeout=1; q=Net::HTTP::Post.new("/100","Expect"=>"100-continue"); q.body="hello"; h.request(q).body}}
http("body_stream"){Net::HTTP.start("localhost",P1){|h| q=Net::HTTP::Post.new("/len","Transfer-Encoding"=>"chunked","Content-Type"=>"x/y"); q.body_stream=StringIO.new("z"*100_000); h.request(q).body}}
http("big post"){Net::HTTP.start("localhost",P1){|h| h.post("/len","q"*3_000_000).body}}
http("multipart"){Net::HTTP.start("localhost",P1){|h| q=Net::HTTP::Post.new("/multi"); q.set_form([["a","1"],["f",StringIO.new("data"),{filename:"x.txt",content_type:"text/plain"}]],"multipart/form-data"); h.request(q).body}}
http("basic auth"){Net::HTTP.start("localhost",P1){|h| q=Net::HTTP::Get.new("/auth"); q.basic_auth "u","p"; h.request(q).body}}
http("methods"){Net::HTTP.start("localhost",P1){|h| %w[Patch Delete Options Propfind].map{|m| c=Net::HTTP.const_get(m); h.request(c.new("/echo"),c::REQUEST_HAS_BODY ? "b" : nil).body[0,12]}}}
http("debug"){io=StringIO.new; h=Net::HTTP.new("127.0.0.1",P1); h.set_debug_output io; h.start{h.get("/n")}; io.string.lines.map(&:chomp)}
http("proxy"){h=Net::HTTP.new("example.test",80,"127.0.0.1",P1); [h.proxy?,h.proxy_address,h.get("/x").body]}
http("env proxy"){ENV["http_proxy"]="http://u:p@127.0.0.1:#{P1}"; h=Net::HTTP.new("example.test"); r=[h.proxy?,h.proxy_address,h.proxy_user]; ENV.delete("http_proxy"); r}
http("inspect"){[Net::HTTP.new("a.b",80),Net::HTTP::Get.new("/x"),Net::HTTPOK.new("1.1","200","OK"),Net::HTTP::VERSION,Net::Protocol::VERSION,Net::HTTP::Get.new(URI("http://h:81/p?q")).to_hash]}
http("header"){q=Net::HTTP::Get.new("/"); q["Range"]=nil; q.set_range(0,99); q.add_field "X","1"; q.add_field "X","2"; q.content_type="a/b"; q.set_form_data({"a"=>"é"}); [q["range"],q["x"],q.content_type,q.body,q.content_length,q.key?("X"),(q["Y"]="a\r\nb" rescue $!.message),q.range]}
http("errors"){[(Net::HTTP::Get.new("") rescue $!.message),(Net::HTTP.new("a\nb") rescue $!.message),(Net::HTTP.new("a").get("/") rescue $!.class),Net::ReadTimeout.new(1).message,Net::HTTPResponse::CODE_TO_OBJ["429"],Net::HTTP::STATUS_CODES.size]} if require("net/http/status") || true
S2={use_ssl:true,ca_file:CA_FILE}
http("https"){Net::HTTP.start("localhost",P2,**S2){|h| [h.get("/n").body,h.get("/n").body,h.peer_cert.subject.to_s]}}
http("https ip"){Net::HTTP.start("127.0.0.1",P2,**S2){|h| h.get("/n").body}}
http("https none"){Net::HTTP.start("localhost",P2,use_ssl:true,verify_mode:OpenSSL::SSL::VERIFY_NONE){|h| h.get("/n").body}}
http("https name"){Net::HTTP.start("127.0.0.2",P2,ipaddr:"127.0.0.1",**S2){|h| h.get("/n").body}}
http("https opts"){Net::HTTP.start("localhost",P2,**S2,ssl_version: :TLSv1_2,ciphers:"ECDHE-ECDSA-AES256-GCM-SHA384",ssl_timeout:3,verify_depth:3){|h| h.instance_variable_get(:@socket).io.cipher}}
http("https min"){Net::HTTP.start("localhost",P2,**S2,min_version: :TLS1_3,max_version: :TLS1_3){|h| h.instance_variable_get(:@socket).io.ssl_version}}
http("https big"){Net::HTTP.start("localhost",P2,**S2){|h| [h.get("/big").body.size,h.post("/len","q"*3_000_000).body]}}
http("https keep"){Net::HTTP.start("localhost",P2,**S2){|h| [h.get("/dropafter").body,(sleep 0.05;h.get("/n").body)]}}
http("https timeout"){l=TCPServer.new("127.0.0.1",0); Net::HTTP.start("127.0.0.1",l.addr[1],use_ssl:true,open_timeout:0.2){}}
http("https read timeout"){Net::HTTP.start("localhost",P2,**S2,read_timeout:0.1,max_retries:0){|h| h.get("/slow")}}
http("https store"){s=OpenSSL::X509::Store.new; s.add_file(CA_FILE); Net::HTTP.start("localhost",P2,use_ssl:true,cert_store:s){|h| h.get("/").body}}
http("https session"){h=Net::HTTP.new("localhost",P2); h.use_ssl=true; h.ca_file=CA_FILE; 2.times.map{h.start{h.get("/n");h.instance_variable_get(:@socket).io.session_reused?}}}
http("https proxy"){l=TCPServer.new("127.0.0.1",0); got=nil; Thread.new{c=l.accept; got=req(c)[0].lines.first; c.write "HTTP/1.1 200 ok\r\n\r\n"; u=TCPSocket.new("127.0.0.1",P2); [[c,u],[u,c]].map{|a,b| Thread.new{loop{b.write a.readpartial(9999)} rescue (b.close_write rescue nil)}}.each(&:join)}
 h=Net::HTTP.new("localhost",P2,"127.0.0.1",l.addr[1]); h.use_ssl=true; h.ca_file=CA_FILE; [h.get("/n").body,got]}
require "open-uri"
http("open-uri"){URI.open("http://127.0.0.1:#{P1}/redir").then{|f| [f.read,f.status,f.base_uri.path]}}
http("open-uri ssl"){URI.open("https://localhost:#{P2}/chunked",ssl_ca_cert:CA_FILE).read}
