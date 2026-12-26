# IO.copy_stream after a read, Tempfile keywords, binmode?
require "tempfile"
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
File.delete(P,P+"2")
