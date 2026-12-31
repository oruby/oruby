# a <=> or a block that answers nil: which pair, and how the second is shown
t("sort block") { [3, 1].sort { nil } }
t("sort! block") { [3, 1].sort! { nil } }
t("sort strings") { ["b", "a"].sort { nil } }
t("sort mixed") { [3, "a"].sort }
t("sort nil") { [3, nil].sort }
t("sort floats") { [1.5, 2].sort { nil } }
t("sort answer without >") { ["x", "y"].sort { Object } rescue $!.class }
t("sort of a Range") { (1..3).sort { nil } }
t("sort of a Hash") { {a: 1, b: 2}.sort { nil } }
t("sort_by") { [3, 1].sort_by { |x| x == 3 ? nil : 1 } }
t("max block") { [3, 1].max { nil } }
t("min block") { [3, 1].min { nil } }
t("minmax block") { [3, 1].minmax { nil } rescue $!.class }
t("minmax block of a Range") { (1..3).minmax { |a, b| b <=> a } }
t("max mixed") { ["a", :b].max }
t("min mixed") { ["a", 1].min }
t("minmax mixed") { ["a", 1].minmax rescue $!.class }
t("max(2)") { ["a", 1].max(2) }
t("max_by") { [1, 2].max_by { |x| x == 1 ? "a" : nil } }
