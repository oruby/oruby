# class: Comparable
class V
  include Comparable
  attr_reader :n
  def initialize(n) = @n = n
  def <=>(other) = other.is_a?(V) ? n <=> other.n : nil
  def inspect = "V#{n}"
end
class Bad
  include Comparable
  def <=>(other) = raise("no")
end
A, B, D = V.new(1), V.new(2), V.new(3)

t("<: smaller") { [A < B, B < A, A < A] }
t("<: not comparable") { A < 1 }
t("<: nil") { A < nil }
t("<=: equal") { [A <= A, B <= A] }
t(">: larger") { [B > A, A > B] }
t(">: not comparable") { A > "x" }
t(">=: equal") { [A >= A, A >= B] }
t("==: same value") { [A == V.new(1), A == B, A == 1] }
t("==: <=> raises") { Bad.new == Bad.new }
t("==: same object") { b = Bad.new; b == b }
t("between?: inside, edges, outside") { [B.between?(A, D), A.between?(A, B), D.between?(A, B)] }
t("between?: one argument") { A.between?(B) }
t("clamp: min and max") { [A.clamp(B, D), D.clamp(A, B), B.clamp(A, D)] }
t("clamp: range") { [A.clamp(B..D), D.clamp(..B), A.clamp(B..)] }
t("clamp: nil bounds") { [A.clamp(nil, B), D.clamp(nil, B), A.clamp(B, nil)] }
t("clamp: exclusive range") { A.clamp(B...D) }
t("clamp: min over max") { A.clamp(D, B) }
t("clamp: not a range") { A.clamp(1) }
t("clamp: same object") { A.clamp(A, B).equal?(A) }
