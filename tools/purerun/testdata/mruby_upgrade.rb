# differences found with mruby d64ef91 (its mrblib and bytecode)
class SA; def m(*x) = [:A, *x]; end
class SF < SA; def m(*x) = Object.new.instance_eval { super(*x) }; end
t("super: self of another class") { SF.new.m(1) }
def ma = [1, "x1"].grep(/x(.)/) { $1 }
def mb = [["x1"].find { |s| s =~ /x(.)/ }, $1]
def mc = [%w[ab cb].partition { |s| s =~ /(a)b/ }, $1]
def md = [%w[ab cb].group_by { |s| s[/(.)b/, 1] }, $1]
t("svar: grep, find, partition, group_by") { "q" =~ /q/; [ma, $~[0], mb, $~[0], mc, $~[0], md, $~[0]] }
t("svar: grep without a block") { "zz" =~ /z/; [["abc", "b"].grep(/b/), $~[0], ["abc", "b"].grep_v(/c/), $~[0]] }
t("svar: grep with a block") { [["abc", "b"].grep(/b/) { $~[0] }, $~[0]] }
t("step: size") { [1.0.step(2.0, 0.1).size, 1.step(10, 3).size, 1.step(nil, 2).size, 1.step(by: 2).size] }
t("range step, cycle: size") { [(1..10).step(3).size, (1..).step(3).size, (1.0..2.0).step(0.5).size, [1].cycle.size, [].cycle.size, [1, 2].cycle(3).size] }
t("sum") { [0.1, 0.2, 0.3].each.sum }
t("undefined local") { undefined_local_x }
t("undefined method") { undefined_local_x() }
t("undefined local in a default") { def dflt(a = undefined_local_y) = a; dflt }
t("splat of an empty hash") { h = {}; [[1, **h], [1, **{a: 1}]] }
t("each_line") { "a,b".each_line(",", chomp: true).to_a + "a\r\n\r\nb".each_line("", chomp: true).to_a }
