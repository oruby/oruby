# Hard cases for Data (no # class: header)

EmptyData = Data.define
SingleData = Data.define(:val)
PairData = Data.define(:x, :y)
OtherPair = Data.define(:x, :y)
StringNamed = Data.define("a", "b")
CalcData = Data.define(:x, :y) do
  def sum; x + y; end
end
CoerceData = Data.define(:x, :y) do
  def initialize(x:, y: 0)
    super(x: x.to_i, y: y.to_i)
  end
end
SubData = Class.new(PairData) do
  def diff; x - y; end
end

# --- Data.define edge cases ---
t("define: zero members") { EmptyData.members }
t("define: single member") { SingleData.members }
t("define: string member names become symbols") { StringNamed.members }
t("define: duplicate member raises ArgumentError") { Data.define(:a, :a) }
t("define: with block defines method") { CalcData.new(3, 4).sum }
t("define: invalid member name raises ArgumentError") { Data.define(:"a=b") }
t("define: class is a subclass of Data") { PairData < Data }
t("define: instance is_a? Data") { PairData.new(1, 2).is_a?(Data) }

# --- Construction ---
t("new: positional args") { d = PairData.new(1, 2); [d.x, d.y] }
t("new: keyword args") { d = PairData.new(y: 20, x: 10); [d.x, d.y] }
t("new: empty data") { EmptyData.new.class == EmptyData }
t("[]: positional args") { d = PairData[3, 4]; [d.x, d.y] }
t("[]: keyword args") { d = PairData[y: 4, x: 3]; [d.x, d.y] }
t("new: missing positional raises ArgumentError") { PairData.new(1) }
t("new: extra positional raises ArgumentError") { PairData.new(1, 2, 3) }
t("new: missing keyword raises ArgumentError") { PairData.new(x: 1) }
t("new: unknown keyword raises ArgumentError") { PairData.new(x: 1, y: 2, z: 3) }
t("new: custom initialize coerces and defaults") { d = CoerceData.new(x: "7"); [d.x, d.y] }
t("new: custom initialize with both args") { d = CoerceData.new(x: "7", y: "9"); [d.x, d.y] }
t("new: subclass inherits members and adds method") { d = SubData.new(10, 3); [d.x, d.y, d.diff] }
t("new: string named members readable") { d = StringNamed.new(5, 6); [d.a, d.b] }
t("new: nil member value allowed") { d = PairData.new(nil, nil); [d.x, d.y] }

# --- Immutability ---
t("frozen?: always true on new instance") { PairData.new(1, 2).frozen? }
t("frozen?: empty data is frozen") { EmptyData.new.frozen? }
t("frozen?: custom initialize result is frozen") { CoerceData.new(x: 1).frozen? }
t("setter: no x= method") { PairData.new(1, 2).respond_to?(:x=) }
t("setter: calling x= raises NoMethodError") { PairData.new(1, 2).x = 5 }

# --- with ---
t("with: no args returns self") { d = PairData.new(1, 2); d.with.equal?(d) }
t("with: updates single field") { d = PairData.new(1, 2); d2 = d.with(x: 9); [d.x, d2.x, d2.y] }
t("with: updates multiple fields") { d = PairData.new(1, 2); d2 = d.with(x: 8, y: 9); [d2.x, d2.y] }
t("with: result is frozen") { PairData.new(1, 2).with(x: 9).frozen? }
t("with: unknown keyword raises ArgumentError") { PairData.new(1, 2).with(z: 9) }
t("with: on subclass preserves subclass") { SubData.new(1, 2).with(x: 5).class }
t("with: on empty data returns self") { e = EmptyData.new; e.with.equal?(e) }
t("with: triggers custom initialize") { d = CoerceData.new(x: 1, y: 2).with(x: "42"); [d.x, d.y] }
t("with: positional arg raises ArgumentError") { PairData.new(1, 2).with(5) }
t("with: setting same value still works") { d = PairData.new(1, 2); d.with(x: 1) == d }

# --- deconstruct / deconstruct_keys ---
t("deconstruct: returns values array") { PairData.new(3, 4).deconstruct }
t("deconstruct: empty data returns []") { EmptyData.new.deconstruct }
t("deconstruct_keys: nil returns all") { PairData.new(3, 4).deconstruct_keys(nil) }
t("deconstruct_keys: selected keys") { PairData.new(3, 4).deconstruct_keys([:y]) }
t("deconstruct_keys: unknown key ignored") { PairData.new(3, 4).deconstruct_keys([:x, :z]) }
t("deconstruct_keys: empty array returns empty hash") { PairData.new(3, 4).deconstruct_keys([]) }
t("pattern: array match") {
  case PairData.new(10, 20)
  in [a, b] then a + b
  end
}
t("pattern: hash match") {
  case PairData.new(10, 20)
  in { x: a, y: 20 } then a * 2
  end
}
t("pattern: class and hash match") {
  case PairData.new(1, 2)
  in PairData(x: 1, y: b) then b
  end
}

# --- == / eql? / hash ---
t("==: same class same values") { PairData.new(1, 2) == PairData.new(1, 2) }
t("==: same class int vs float equal") { PairData.new(1, 2) == PairData.new(1.0, 2.0) }
t("eql?: same class int vs float not eql") { PairData.new(1, 2).eql?(PairData.new(1.0, 2.0)) }
t("==: different values not equal") { PairData.new(1, 2) == PairData.new(1, 3) }
t("==: different Data classes not equal") { PairData.new(1, 2) == OtherPair.new(1, 2) }
t("==: subclass not equal to parent") { PairData.new(1, 2) == SubData.new(1, 2) }
t("hash: equal instances share hash") { PairData.new(1, 2).hash == PairData.new(1, 2).hash }
t("hash: usable as Hash key") {
  h = { PairData.new(1, 2) => :ok }
  h[PairData.new(1, 2)]
}
t("==: nested Data equal") {
  PairData.new(SingleData.new(1), 2) == PairData.new(SingleData.new(1), 2)
}
t("==: non-Data returns false") { PairData.new(1, 2) == [1, 2] }

# --- inspect / to_s / dup / clone ---
t("inspect: named Data format") { PairData.new(1, 2).inspect }
t("inspect: empty Data format") { EmptyData.new.inspect }
t("to_s: equals inspect") { d = PairData.new(1, 2); d.to_s == d.inspect }
t("dup: returns equal frozen object") { d = PairData.new(1, 2).dup; [d.frozen?, d == PairData.new(1, 2)] }
t("clone: returns equal frozen object") { d = PairData.new(1, 2).clone; [d.frozen?, d == PairData.new(1, 2)] }
t("clone: freeze false raises ArgumentError") { PairData.new(1, 2).clone(freeze: false) }
t("members: class method frozen or copy") { m = PairData.members; m << :z; PairData.members }
