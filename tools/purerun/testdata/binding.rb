def mk; a = 1; binding; end
class BX; def initialize; @q = 4; end; def bb = binding; def m(n) = n + @q; K = 9; end
t("set new, eval") { b = mk; b.local_variable_set(:zz, 7); [b.eval("zz + a"), eval("zz * 2", b)] }
t("set then assign in eval") { b = mk; b.local_variable_set(:zz, 7); b.eval("zz += 1; a += 10"); [b.local_variable_get(:zz), b.local_variable_get(:a)] }
t("two new") { b = mk; b.local_variable_set(:x1, 1); b.local_variable_set(:x2, 2); b.local_variable_set(:x1, 5); [b.eval("[x1, x2, a]"), b.local_variables.sort, b.local_variable_defined?(:x2)] }
t("strings keys") { b = mk; b.local_variable_set("s", 1); b.eval("s") }
t("block in eval") { b = mk; b.local_variable_set(:n, 3); b.eval("[1,2].map { |i| i * n + a }") }
t("closure from eval") { b = mk; b.local_variable_set(:n, 3); f = b.eval("-> { n += 1 }"); f.call; f.call; [b.local_variable_get(:n), b.eval("n")] }
t("dup separate") { b = mk; c = b.dup; c.local_variable_set(:only, 1); [b.local_variable_defined?(:only), c.eval("only"), (b.eval("only") rescue $!.class)] }
t("dup shares") { b = mk; c = b.dup; c.local_variable_set(:a, 9); b.eval("a") }
t("dup after new") { b = mk; b.local_variable_set(:v, 1); c = b.dup; c.local_variable_set(:v, 2); [b.eval("v"), c.eval("v")] }
t("clone") { b = mk; c = b.clone; c.local_variable_set(:w, 1); [b.local_variable_defined?(:w), c.eval("w")] }
t("eval defines") { b = mk; b.eval("y = 5"); [b.eval("y"), b.local_variable_defined?(:y), b.local_variable_get(:y)] }
t("eval defines, closure") { b = mk; f = b.eval("y = 5; -> { y += 1 }"); f.call; b.eval("y") }
t("eval defines twice") { b = mk; b.eval("y = 5"); b.eval("z = y + 1"); b.eval("y = z * 2"); b.eval("[y, z, a]") }
t("eval defines, Kernel#eval") { b = mk; eval("y = 5", b); eval("y", b) }
t("eval defines but raises") { b = mk; (b.eval("y = 5; raise 'x'") rescue 0); b.local_variable_defined?(:y) }
t("eval unassigned") { b = mk; b.eval("y = 5 if false"); [b.local_variable_defined?(:y), b.eval("y")] }
t("plain eval keeps none") { eval("yy = 5"); (eval("yy") rescue $!.class) }
t("self and ivars") { b = BX.new.bb; b.local_variable_set(:n, 2); b.eval("[m(n), @q, self.class, K, n]") }
t("receiver") { b = BX.new.bb; b.local_variable_set(:n, 2); b.receiver.class }
t("def in eval") { b = BX.new.bb; b.local_variable_set(:n, 2); b.eval("def zork = 5"); BX.new.zork }
t("shadow method") { b = BX.new.bb; b.local_variable_set(:m, 2); b.eval("m") }
t("proc binding") { q = 3; pr = proc { q }; b = pr.binding; b.local_variable_set(:r, 4); b.eval("q + r") }
t("nil value") { b = mk; b.local_variable_set(:nn, nil); b.eval("nn.inspect") }
t("nested binding") { b = mk; b.local_variable_set(:n, 2); c = b.eval("k = 3; binding"); c.local_variable_set(:o, 4); [c.eval("[a, n, k, o]"), b.local_variable_defined?(:o)] }
t("top binding") { c = TOPLEVEL_BINDING.dup; c.local_variable_set(:tb, 1); [c.eval("tb"), TOPLEVEL_BINDING.local_variable_defined?(:tb), c.eval("self").inspect] }
t("top binding shadow") { c = TOPLEVEL_BINDING.dup; c.local_variable_set(:tb, 1); d = c.eval("tap {|;tb| break binding}"); d.local_variable_set(:tb, 2); [c.eval("tb"), d.eval("tb")] }
t("many") { b = mk; 40.times { |i| b.local_variable_set("v#{i}", i) }; b.eval("v0 + v39 + v20") }
t("gvars svars") { b = mk; b.local_variable_set(:s, "abc"); b.eval("s =~ /b/; $~[0]") }
t("__method__") { b = mk; b.local_variable_set(:s, 1); b.eval("__method__") }
t("bad name") { mk.local_variable_set("1x", 1) }
t("bad name const") { mk.local_variable_set("Xx", 1) }
t("get undefined") { mk.local_variable_get(:nope).inspect[0, 30] }
t("undefined name") { begin; eval("nope_x", mk); rescue NameError => e; [e.class, e.message]; end }
t("syntax error") { begin; eval("if true", mk, "f.erb", 3); rescue SyntaxError => e; [e.class, e.message[0, 8]]; end }
t("syntax error rescue ScriptError") { begin; eval("1 +"); rescue ScriptError => e; e.class; end }
t("class_eval syntax error") { begin; Class.new.class_eval("def x("); rescue SyntaxError => e; e.class; end }
t("instance_eval syntax error") { begin; 1.instance_eval("]"); rescue SyntaxError => e; e.class; end }
t("yield in binding") { def yy; b = binding; b.local_variable_set(:n, 2); b.eval("yield n"); end; yy { |x| x * 5 } }
t("block_given in binding") { def yg; b = binding; b.local_variable_set(:n, 2); [b.eval("block_given?"), b.eval("n")]; end; [yg { 1 }, yg] }
t("super via") { class SA; def f(x) = x + 1; end; class SB < SA; def f(x) = (b = binding; b.local_variable_set(:n, 2); b.eval("n + x")); end; SB.new.f(3) }
t("$~ shared with frame") { "zz" =~ /z/; b = binding; b.local_variable_set(:s, "abc"); b.eval("s =~ /b/"); $~[0] }
t("gc") { bs = 200.times.map { |i| b = mk; b.local_variable_set(:n, "s#{i}"); b.eval("m = n * 2"); b }; GC.start; bs.each_with_index.all? { |b, i| b.eval("m") == "s#{i}s#{i}" && b.eval("n") == "s#{i}" } }
t("error line") { begin; eval("x = 1\nif true", nil, "ff.erb", 7); rescue SyntaxError => e; e.message[/\A[^:]*:\d+/]; end }
t("const lookup") { module CL; Q = 5; def self.b = binding; end; b = CL.b; b.local_variable_set(:n, 2); b.eval("Q + n") }
t("return in eval") { def rr; b = binding; b.local_variable_set(:n, 2); b.eval("return n"); 9; end; rr }
t("instance_eval binding") { b = "str".instance_eval { binding }; b.local_variable_set(:n, 2); b.eval("size + n") }
t("local_variables in eval") { b = mk; b.local_variable_set(:n, 2); b.eval("local_variables").sort }
