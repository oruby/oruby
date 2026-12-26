require "securerandom"
def kind(x) = [x.class, (Numeric === x ? (x >= 0 && x < 1) : nil)]
{ "5..1" => 5..1, "5...5" => 5...5, "5..5" => 5..5, "5.0..1.0" => 5.0..1.0, "1.0...1.0" => 1.0...1.0, "1.0..1.0" => 1.0..1.0, "0" => 0, "-3" => -3, "nil" => nil, "0.0" => 0.0, "-1.5" => -1.5, "false" => false }.each { |l, v| %i[random_number rand].each { |m| t("#{m} #{l}") { kind(SecureRandom.send(m, v)) } }; t("Random.new #{l}") { kind(Random.new(1).random_number(v)) } }
t("int range") { 50.times.all? { (3..5) === SecureRandom.random_number(3..5) } }
t("excl range") { 50.times.all? { (3...5) === SecureRandom.random_number(3...5) && SecureRandom.random_number(3...5) != 5 } }
t("neg range") { 50.times.all? { (-5..-3) === SecureRandom.random_number(-5..-3) } }
t("float range") { 50.times.all? { (1.5..2.5) === SecureRandom.random_number(1.5..2.5) } }
t("big") { SecureRandom.random_number(2**80).between?(0, 2**80) }
t("float") { SecureRandom.random_number(2.5).between?(0, 2.5) }
["x", :a, [], (1..), (..1), ("a".."b"), nil..nil].each { |v| %i[random_number rand].each { |m| t("#{m} #{v.inspect}") { SecureRandom.send(m, v); :ok } } }
