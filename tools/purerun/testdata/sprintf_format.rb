# Ruby sprintf / format / String#% (no Go fmt.Sprintf artifacts)
t("extra args") { format("%s %d %c", "string", 2, "c", []) }
t("negative bases") { ["%b" % -10, "%b" % -1, "%B" % -1, "%o" % -1, "%x" % -1, "%X" % -1] }
t("sharp bases") { ["%#b" % 0, "%#b" % 5, "%#b" % -5, "%#B" % 5, "%#B" % -5, "%#o" % 0, "%#o" % 8, "%#o" % -1, "%#x" % 0, "%#x" % 15, "%#x" % -1, "%#X" % -15] }
t("signed bases") { ["%+x" % -15, "% x" % -15, "%+#x" % -15, "%08x" % -1, "%.4x" % -1, "%08b" % -5, "%.6b" % -5] }
t("zero prec") { ["%.0d" % 0, "%.0x" % 0, "%#.0o" % 0, "%#.0x" % 0] }
t("inf and nan") { ["%f" % Float::INFINITY, "%+f" % Float::INFINITY, "% f" % Float::INFINITY, "%f" % -Float::INFINITY, "%010f" % Float::INFINITY, "%f" % Float::NAN, "%+f" % Float::NAN] }
t("floats g and a") { ["%#g" % 1.0, "%#.0f" % 1.0, "%g" % 0.00001, "%.0g" % 123.4, "%a" % 1.5, "%A" % 1.5, "%.2a" % 1.5, "%a" % 0.0, "%a" % -0.0] }
t("positional and star") { ["%2$s %1$d" % [1, "hi"], "%*d" % [5, 7], "%*d" % [-5, 7], "%.*s" % [2, "hello"], "%.*s" % [-2, "hello"]] }
t("named") { ["%{a} %<b>04d" % { a: "hi", b: 7 }, format("%{x}", Hash.new(9))] }
t("named missing") { "%{foo}" % {} }
t("named default nil") { "%{foo}" % Hash.new { nil } }
t("char") { ["%c" % 65, "%c" % "xyz", "%c" % "", "%5c" % 65, "%-5c" % 65] }
t("char bad") { "%c" % nil }
t("incomplete") { format("%") }
t("bad verb") { format("%Z", 1) }
t("percent with width") { format("%5%") }
t("inspect p") { ["%p" % "hi", "%.3p" % "hello", "%6p" % :a] }
t("bigint") { ["%d" % (1 << 70), "%x" % -(1 << 70), "%+x" % -(1 << 70)] }
