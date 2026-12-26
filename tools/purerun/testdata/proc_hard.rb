# Hard cases for Proc (no # class: header)

class Adder
  def initialize(n); @n = n; end
  def call(x); x + @n; end
end

def proc_return_helper
  p = proc { return :from_proc }
  p.call
  :after
end

def lambda_return_helper
  l = lambda { return :from_lambda }
  res = l.call
  [:after, res]
end

def proc_break_in_block
  [1, 2, 3].each(&(proc { |x| break :broke if x == 2 }))
end

def lambda_break_helper
  l = ->(x) { break x * 10 }
  [:after, l.call(3)]
end

# --- Proc.new vs proc vs lambda vs -> ---
t("lambda?: true for lambda and stabby, false for proc") {
  [lambda { }.lambda?, -> { }.lambda?, proc { }.lambda?, Proc.new { }.lambda?]
}
t("proc: ignores extra args") { proc { |a, b| [a, b] }.call(1, 2, 3) }
t("proc: missing args become nil") { proc { |a, b| [a, b] }.call(1) }
t("lambda: extra arg raises ArgumentError") { lambda { |a| a }.call(1, 2) }
t("lambda: missing arg raises ArgumentError") { lambda { |a, b| [a, b] }.call(1) }
t("proc: auto-destructures single array arg") { proc { |a, b| [a, b] }.call([10, 20]) }
t("lambda: does not auto-destructure array arg") { ->(a, b) { [a, b] }.call([10, 20]) }
t("proc: single arg receives array intact") { proc { |a| a }.call([1, 2]) }
t("lambda: optional arg default") { ->(a, b = 5) { [a, b] }.call(1) }
t("lambda: splat rest arg") { ->(a, *rest) { [a, rest] }.call(1, 2, 3) }
t("lambda: required keyword arg missing raises ArgumentError") { ->(a:) { a }.call }
t("lambda: optional keyword arg default") { ->(a: 10) { a }.call }
t("lambda: keyrest collects unknown keywords") { ->(a:, **rest) { [a, rest] }.call(a: 1, b: 2) }
t("lambda: nokey rejects keywords") { ->(**nil) { :ok }.call(a: 1) }
t("lambda: block arg captured") { ->(x, &blk) { blk.call(x) }.call(4) { |v| v * 3 } }
t("proc: call alias [] () ===") {
  p = ->(x) { x + 1 }
  [p.call(1), p[2], p.(3), p === 4]
}
t("case: when matches proc via ===") {
  even = ->(x) { x.even? }
  case 4
  when even then :even
  else :odd
  end
}

# --- curry ---
t("curry: default arity partial application") {
  add3 = ->(a, b, c) { a + b + c }
  add3.curry.(1).(2).(3)
}
t("curry: multiple args in one call") {
  add3 = ->(a, b, c) { a + b + c }
  add3.curry.(1, 2).(3)
}
t("curry: explicit arity on rest proc") {
  sum = proc { |*xs| xs.sum }
  sum.curry(3).(1).(2).(3)
}
t("curry: excess args on lambda raises ArgumentError") {
  f = ->(a, b) { a + b }
  f.curry.(1).(2, 3)
}
t("curry: excess args on non-lambda passes through") {
  f = proc { |a, b| [a, b] }
  f.curry.(1).(2, 3)
}
t("curry: zero arity lambda calls immediately") {
  f = -> { 42 }
  f.curry.call
}
t("curry: preserves lambda?") {
  [->(a, b) { a + b }.curry.lambda?, proc { |a, b| a + b }.curry.lambda?]
}

# --- << and >> composition ---
t(">>: forward composition") {
  f = ->(x) { x + 1 }
  g = ->(x) { x * 2 }
  (f >> g).call(3)
}
t("<<: backward composition") {
  f = ->(x) { x + 1 }
  g = ->(x) { x * 2 }
  (f << g).call(3)
}
t(">>: composes with custom #call object") {
  f = ->(x) { x * 2 }
  (f >> Adder.new(10)).call(3)
}
t("<<: composes with Method") {
  f = ->(x) { x.upcase }
  m = "a".method(:+)
  (f << m).call("b")
}
t(">>: multi-arg entry function") {
  add = ->(a, b) { a + b }
  sq = ->(x) { x * x }
  (add >> sq).call(2, 3)
}
t(">>: preserves kwargs in entry") {
  f = ->(a:, b:) { a + b }
  g = ->(x) { x * 10 }
  (f >> g).call(a: 2, b: 3)
}
t("<<: non-callable raises TypeError") { ->(x) { x } << 123 }

# --- arity ---
t("arity: zero") { -> { }.arity }
t("arity: fixed two") { ->(a, b) { }.arity }
t("arity: optional returns negative") { ->(a, b = 1) { }.arity }
t("arity: rest returns negative") { ->(a, *r) { }.arity }
t("arity: required keyword is 1") { ->(a:) { }.arity }
t("arity: optional keyword is -1") { ->(a: 1) { }.arity }
t("arity: mixed req and opt keyword") { ->(x, a: 1) { }.arity }
t("arity: proc optional arg is 0") { proc { |a = 1| a }.arity }
t("arity: lambda optional arg is -1") { ->(a = 1) { a }.arity }

# --- parameters ---
t("parameters: lambda req vs proc opt") {
  [->(a, b) { }.parameters, proc { |a, b| }.parameters]
}
t("parameters: opt and rest and block") {
  ->(a, b = 1, *r, &blk) { }.parameters
}
t("parameters: keyreq key keyrest") {
  ->(a:, b: 1, **kr) { }.parameters
}
t("parameters: nokey") {
  ->(**nil) { }.parameters
}
t("parameters: anonymous rest") {
  ->(*) { }.parameters
}

# --- return / break / next ---
t("return: proc returns from enclosing method") { proc_return_helper }
t("return: lambda returns only from lambda") { lambda_return_helper }
t("return: escaped proc raises LocalJumpError") {
  f = -> { proc { return :esc } }
  f.call.call
}
t("break: lambda break returns value from lambda") { lambda_break_helper }
t("break: proc break inside each stops iteration") { proc_break_in_block }
t("next: lambda next returns value") { ->(x) { next :early if x == 1; :late }.call(1) }
t("next: proc next returns value") { proc { |x| next :early if x == 1; :late }.call(1) }

# --- ruby2_keywords / identity / closure / binding ---
t("ruby2_keywords: forwards kwargs through splat") {
  target = ->(a:, b:) { [a, b] }
  fwd = proc { |*args| target.call(*args) }.ruby2_keywords
  fwd.call(a: 1, b: 2)
}
t("to_proc: returns self") { p = ->(x) { x }; p.to_proc.equal?(p) }
t("==: same proc equal") { p = ->(x) { x }; p == p }
t("==: two distinct procs not equal") { (->(x) { x }) == (->(x) { x }) }
t("dup: equals original") { p = ->(x) { x }; d = p.dup; [d == p, d.equal?(p)] }
t("clone: preserves frozen") { p = ->(x) { x }.freeze; p.clone.frozen? }
t("closure: captures and mutates outer variable") {
  n = 0
  inc = -> { n += 1 }
  [inc.call, inc.call, n]
}
t("binding: eval reads captured local") {
  x = 42
  p = -> { x }
  p.binding.eval("x * 2")
}
t("inspect: lambda vs proc") {
  [-> { }.inspect.include?("(lambda)"), proc { }.inspect.include?("(lambda)")]
}
t("chain: compose three functions") {
  f = ->(x) { x + 1 }
  g = ->(x) { x * 3 }
  h = ->(x) { x - 2 }
  (f >> g >> h).call(4)
}
