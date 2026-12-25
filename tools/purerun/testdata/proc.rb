# class: Proc
INC = ->(x) { x + 1 }
DBL = ->(x) { x * 2 }
P_OPT = proc { |a, b = 1| a + b }
P_REQ = ->(a, b) { a + b }
P_KW = ->(a, b: 1) { a + b }

t("<<: compose") { (INC << DBL).call(3) }
t(">>: compose") { (INC >> DBL).call(3) }
t("==: equal") { [INC == INC, INC == DBL] }
t("===: case eq") { [INC === 5, ->(x) { x.even? } === 4] }
t("[]: call alias") { INC[5] }
t("arity: proc and lambda") { [P_OPT.arity, P_REQ.arity, P_KW.arity, proc { |*a| a }.arity] }
t("binding: local") { x = 10; p = proc { x }; p.binding.local_variable_get(:x) }
t("call: basic and lambda wrong arity") { [P_REQ.call(2, 3), (begin; P_REQ.call(1); rescue => e; e.class; end)] }
t("clone: basic") { c = INC.clone; [c.call(4), c.lambda?] }
t("curry: basic") { add3 = ->(a, b, c) { a + b + c }; [add3.curry.call(1).call(2).call(3), add3.curry(3).(1, 2).(3)] }
t("dup: basic") { d = INC.dup; [d.call(4), d.lambda?] }
t("eql?: basic") { [INC.eql?(INC), INC.eql?(DBL)] }
t("hash: stable") { [INC.hash == INC.hash, INC.hash.is_a?(Integer)] }
t("inspect: string") { INC.inspect.include?("Proc") }
t("lambda?: basic") { [INC.lambda?, P_OPT.lambda?] }
t("new: basic") { Proc.new { 42 }.call }
t("parameters: basic") { [P_REQ.parameters, P_OPT.parameters, P_KW.parameters] }
t("refined: missing check") { INC.respond_to?(:refined) }
t("ruby2_keywords: missing check") { INC.respond_to?(:ruby2_keywords) }
t("source_location: basic") { sl = INC.source_location; [sl.is_a?(Array), sl.size, sl[1].is_a?(Integer)] }
t("source_range: missing check") { INC.respond_to?(:source_range) }
t("syntax_tree: missing check") { INC.respond_to?(:syntax_tree) }
t("to_proc: self") { INC.to_proc.equal?(INC) }
t("to_s: string") { INC.to_s.include?("Proc") }
t("yield: alias") { INC.yield(9) }
