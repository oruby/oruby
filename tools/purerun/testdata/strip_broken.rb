# strip on Strings with broken bytes; Name.new and shutdown results of openssl
["a\xff"," \xff a ","\xffa","a\xff ","\xff"," \xffa"].each{|s| %i[strip lstrip rstrip strip! lstrip! rstrip!].each{|m| [s,s.b].each{|x| puts [s, m, x.encoding.to_s[0, 3], (x.dup.send(m) rescue "#{$!.class}")].inspect}}}
