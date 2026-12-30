# String#<< and #concat across encodings
u=->(s){s.dup.force_encoding("UTF-8")}; b=->(s){s.b}; a=->(s){s.dup.force_encoding("US-ASCII")}; l=->(s){s.dup.force_encoding("ISO-8859-1")}
[u,b,a,l].each_with_index{|f,i| [u,b,a,l].each_with_index{|g,j| ["","a","é"].each{|x| ["","b","12345678z","ü","12345678ü"].each{|y| s=f.(x); r=(s<<g.(y); [s.encoding,s.bytes.size,s.valid_encoding?]) rescue r=$!.class; puts [i,j,x,y,r].inspect; s=f.(x); (s.concat(g.(y),g.(y)); p s.encoding) rescue p $!.class }}}}
# unary plus keeps the encoding of the String it copies
%w[US-ASCII ISO-8859-1 UTF-8 BINARY].each { |e| s = "abc".dup.force_encoding(e); p [(+s.freeze).encoding, (+s).frozen?, (+s).equal?(s)] }
