o = Class.new.new
e = begin; o.nope; rescue NoMethodError => x; x; end
l = Marshal.load(Marshal.dump(e))
e2 = NameError.new("m", :n, receiver: o)
l2 = Marshal.load(Marshal.dump(e2))
[l.class, l.message[0, 26], l.name, l2.class, l2.message, l2.name, (Marshal.dump(Class.new(StandardError).new) rescue $!.class)].inspect
