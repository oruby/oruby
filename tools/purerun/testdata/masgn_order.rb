# the receivers and indices of a multiple assignment are evaluated first, from
# left to right, then the value, then the targets are assigned
$log = []
class Target
  def a=(v)
    $log << [:a, v]
  end

  def []=(*a)
    $log << a
  end
end
TARGET = Target.new
def o(n) = ($log << n; TARGET)
def v(n) = ($log << n; n)
def log = ($log = []; yield; $log)
t("attr and index") { log { o(1).a, o(2)[v(3)] = v(4), v(5) } }
t("rest") { log { o(1).a, *o(2).a = v(3), v(4), v(5) } }
t("from an array") { log { o(1).a, o(2).a = *[v(3), v(4)] } }
t("missing values") { log { o(1).a, o(2).a = v(3), nil } }
t("local index") { a = [1, 2, 3]; i = 0; i, a[i] = 1, 9; [i, a] }
t("value raises") { log { begin; o(1).a, o(2).a = raise("x"); rescue; $log << :r; end } }
t("rescue target") { log { begin; raise "x"; rescue => o(1).a; end }.size }
t("for") { r = []; for i in 1..2; for j in 1..2; k = i * j; r << k; end; end; [r, i, j, k] }
t("for binding") { for i in 1..2; r = eval("i"); eval("i = 7"); end; [r, i] }
t("for target") { log { for o(1).a in [1, 2]; end } }
t("not iterable") { (1.5..3).each {} }
t("nil begin") { (nil..3).each {} }
