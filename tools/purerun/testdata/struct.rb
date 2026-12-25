# class: Struct
Point = Struct.new(:x, :y)
KwPoint = Struct.new(:x, :y, keyword_init: true)
P1 = Point.new(1, 2)
P2 = Point.new(1, 2)
P3 = Point.new(3, 4)

t("==: equal") { [P1 == P2, P1 == P3, P1 == [1, 2]] }
t("[]: sym, str, int, oob") { [P1[:x], P1["y"], P1[0], P1[-1]] }
t("[]=: set") { p = Point.new(1, 2); p[:x] = 10; p[1] = 20; p.to_a }
t("deconstruct: basic") { P1.deconstruct }
t("deconstruct_keys: basic") { [P1.deconstruct_keys([:x]), P1.deconstruct_keys(nil)] }
t("dig: basic") { [Point.new(Point.new(1, 2), 3).dig(:x, :y), P1.dig(:missing)] }
t("each: basic") { r = []; P1.each { |v| r << v }; [r, P1.each.to_a] }
t("each_pair: basic") { r = []; P1.each_pair { |k, v| r << [k, v] }; [r, P1.each_pair.to_a] }
t("eql?: basic") { [P1.eql?(P2), P1.eql?(Point.new(1.0, 2))] }
t("filter: alias") { P1.filter(&:even?) }
t("hash: stable") { [P1.hash == P2.hash, P1.hash.is_a?(Integer)] }
t("inspect: basic") { P1.inspect }
t("length: basic") { P1.length }
t("members: basic") { [Point.members, P1.members] }
t("new: keyword_init") { KwPoint.new(x: 5, y: 6).to_a }
t("select: basic") { P1.select { |v| v > 1 } }
t("size: alias") { P1.size }
t("to_a: basic") { P1.to_a }
t("to_h: basic and block") { [P1.to_h, P1.to_h { |k, v| [k.to_s, v * 2] }] }
t("to_s: alias") { P1.to_s }
t("values: alias") { P1.values }
t("values_at: basic") { P1.values_at(1, 0, -1) }
