# IO.copy_stream after a read, Tempfile keywords, binmode?
require "tempfile"
require "socket"
P="/tmp/zz-cp-#{$$}"
File.write(P,"a\nb\nc\n")
t("io more 1"){n=File.open(P){|f| f.gets; IO.copy_stream(f,P+"2")}; [n,File.read(P+"2")]}
t("io more 2"){n=File.open(P){|f| f.gets; r=IO.copy_stream(f,P+"2",2); [r,f.pos,f.gets]}; [n,File.read(P+"2")]}
t("io more 3"){n=File.open(P){|f| f.gets; r=IO.copy_stream(f,P+"2",2,0); [r,f.pos,f.gets]}; [n,File.read(P+"2")]}
t("io more 4"){f=Tempfile.new("x",binmode:true); f.write("a"); r=f.external_encoding.to_s; f.close!; r}
t("io more 5"){f=Tempfile.new(["x",".t"],nil,mode:File::APPEND); r=File.extname(f.path); f.close!; r}
t("io more 6"){f=Tempfile.create("x",binmode:true); r=f.external_encoding.to_s; f.close; File.unlink(f.path); r}
t("io more 7"){f=Tempfile.new("x",encoding:"iso-8859-1"); r=f.external_encoding.to_s; f.close!; r}
t("io more 8"){File.open(P,"w"){|f| f.binmode?}}
t("io more 9"){File.open(P,"wb"){|f| f.binmode?}}
t("io more 10"){File.open(P){|f| f.binmode; f.binmode?}}
t("io more 11"){r,w=IO.pipe; [r.binmode?,$stdout.binmode?]}
t("io more 12"){File.open(P,"w+"){|f| f << "x\ny\n"; f.rewind; f.gets; File.open(P+"2","w"){|g| IO.copy_stream(f,g)}}; File.read(P+"2")}
File.write(P,"a\nb\nc\n")
t("io more socket keeps its read-ahead"){a,b=UNIXSocket.pair; b.write("x\ny\n"); l=a.gets; n=File.open(P){|f| f.gets; IO.copy_stream(f,a)}; a.close_write; b.close_write; [l,n,b.read,a.gets]}
t("io more socket syswrite"){a,b=UNIXSocket.pair; b.write("x\ny\n"); l=a.gets; a.syswrite("q"); b.close_write; [l,a.gets]}
t("io more socket write"){a,b=UNIXSocket.pair; b.write("x\ny\n"); l=a.gets; a.write("q"); b.close_write; [l,a.gets]}
t("io more pipe source"){r,w=IO.pipe; w.write("x\ny\nz\n"); w.close; l=r.gets; n=IO.copy_stream(r,P); [l,n,File.read(P)]}
t("io more dst r+"){File.write(P,"1\n2\n3\n"); File.write(P+"2","q\n"); n=File.open(P,"r+"){|f| f.gets; IO.copy_stream(P+"2",f)}; r=[n,File.read(P)]; File.delete(P,P+"2"); r}
File.write(P,"a\nb\nc\n")
t("io more copy path"){a,b=UNIXSocket.pair; n=IO.copy_stream(P,a); a.close; [n,b.read]}
t("io more copy len"){a,b=UNIXSocket.pair; n=IO.copy_stream(P,a,2,1); a.close; [n,b.read]}
t("io more copy pipe"){a,b=UNIXSocket.pair; r,w=IO.pipe; w << "zz"; w.close; n=IO.copy_stream(r,a); a.close; [n,b.read]}
t("io more copy from"){a,b=UNIXSocket.pair; b << "l\nqq"; b.close; a.gets; n=IO.copy_stream(a,P); [n,File.read(P)]}
t("io more copy sock2sock"){a,b=UNIXSocket.pair; c,d=UNIXSocket.pair; b << "qq"; b.close; n=IO.copy_stream(a,c); c.close; [n,d.read]}
t("io more copy tcp"){File.write(P,"x"*300000); s=TCPServer.new("127.0.0.1",0); c=TCPSocket.new("127.0.0.1",s.addr[1]); a=s.accept; th=Thread.new{c.read.size}; n=IO.copy_stream(P,a); a.close; [n,th.value]}
File.delete(P)
