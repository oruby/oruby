# class: Data
Measure = Data.define(:amount, :unit)
M1 = Measure.new(10, "m")
M2 = Measure.new(10, "m")
M3 = Measure.new(20, "cm")

t("==: equal") { [M1 == M2, M1 == M3, M1 == [10, "m"]] }
t("deconstruct: basic") { M1.deconstruct }
t("deconstruct_keys: basic") { [M1.deconstruct_keys([:amount]), M1.deconstruct_keys(nil)] }
t("define: basic and keyword") { [Measure.new(amount: 5, unit: "kg").amount, Measure.new(5, "kg").unit] }
t("eql?: basic") { [M1.eql?(M2), M1.eql?(Measure.new(10.0, "m"))] }
t("hash: stable") { [M1.hash == M2.hash, M1.hash.is_a?(Integer)] }
t("inspect: basic") { M1.inspect }
t("members: missing check") { M1.members }
t("to_h: missing check") { M1.to_h }
t("to_s: alias") { M1.to_s }
t("with: basic") { M4 = M1.with(amount: 99); [M4.amount, M4.unit, M1.amount] }
