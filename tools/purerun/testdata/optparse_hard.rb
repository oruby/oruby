require "optparse"

# --- Basic flags & values ---
t("on: short flag -v") {
  flag = false
  p = OptionParser.new { |o| o.on("-v") { flag = true } }
  rest = p.parse(["-v", "file"])
  [flag, rest]
}
t("on: long flag --verbose") {
  flag = false
  p = OptionParser.new { |o| o.on("--verbose") { flag = true } }
  rest = p.parse(["--verbose", "file"])
  [flag, rest]
}
t("on: combined short and long flag") {
  flag = false
  p = OptionParser.new { |o| o.on("-v", "--verbose", "be loud") { flag = true } }
  [p.parse(["-v"]), flag]
}
t("on: required argument short") {
  val = nil
  p = OptionParser.new { |o| o.on("-n NUM") { |v| val = v } }
  p.parse(["-n", "42"])
  val
}
t("on: required argument attached to short flag") {
  val = nil
  p = OptionParser.new { |o| o.on("-n NUM") { |v| val = v } }
  p.parse(["-n42"])
  val
}
t("on: required argument long with equals") {
  val = nil
  p = OptionParser.new { |o| o.on("--name=NAME") { |v| val = v } }
  p.parse(["--name=alice"])
  val
}
t("on: required argument long separate") {
  val = nil
  p = OptionParser.new { |o| o.on("--name=NAME") { |v| val = v } }
  p.parse(["--name", "alice"])
  val
}
t("on: optional argument omitted yields nil") {
  val = :unset
  p = OptionParser.new { |o| o.on("--opt[=VAL]") { |v| val = v } }
  p.parse(["--opt"])
  val
}
t("on: optional argument supplied with equals") {
  val = nil
  p = OptionParser.new { |o| o.on("--opt[=VAL]") { |v| val = v } }
  p.parse(["--opt=yes"])
  val
}
t("on: negatable --[no-]color true") {
  c = nil
  p = OptionParser.new { |o| o.on("--[no-]color") { |v| c = v } }
  p.parse(["--color"])
  c
}
t("on: negatable --[no-]color false") {
  c = nil
  p = OptionParser.new { |o| o.on("--[no-]color") { |v| c = v } }
  p.parse(["--no-color"])
  c
}

# --- parse vs parse! vs order vs permute vs -- ---
t("parse: does not mutate argv") {
  argv = ["-v", "a"]
  p = OptionParser.new { |o| o.on("-v") }
  rest = p.parse(argv)
  [argv, rest]
}
t("parse!: mutates argv in place") {
  argv = ["-v", "a", "-v"]
  p = OptionParser.new { |o| o.on("-v") }
  p.parse!(argv)
  argv
}
t("order!: stops at first non-option") {
  seen = []
  argv = ["-a", "pos", "-b"]
  p = OptionParser.new { |o| o.on("-a") { seen << :a }; o.on("-b") { seen << :b } }
  p.order!(argv)
  [seen, argv]
}
t("order: does not mutate argv") {
  argv = ["-a", "pos", "-b"]
  p = OptionParser.new { |o| o.on("-a"); o.on("-b") }
  rest = p.order(argv)
  [argv, rest]
}
t("permute!: parses options after positional args") {
  seen = []
  argv = ["pos", "-a", "pos2", "-b"]
  p = OptionParser.new { |o| o.on("-a") { seen << :a }; o.on("-b") { seen << :b } }
  p.permute!(argv)
  [seen, argv]
}
t("terminator: -- stops option parsing") {
  seen = []
  argv = ["-a", "--", "-b", "c"]
  p = OptionParser.new { |o| o.on("-a") { seen << :a }; o.on("-b") { seen << :b } }
  p.parse!(argv)
  [seen, argv]
}
t("bundle: short flags -abc") {
  seen = []
  p = OptionParser.new do |o|
    o.on("-a") { seen << :a }
    o.on("-b") { seen << :b }
    o.on("-c") { seen << :c }
  end
  p.parse(["-abc"])
  seen
}
t("bundle: short flags with trailing value -abval") {
  seen = []
  p = OptionParser.new do |o|
    o.on("-a") { seen << :a }
    o.on("-b VAL") { |v| seen << [:b, v] }
  end
  p.parse(["-abhi"])
  seen
}
t("abbrev: unambiguous long option prefix") {
  flag = false
  p = OptionParser.new { |o| o.on("--verbose") { flag = true } }
  p.parse(["--verb"])
  flag
}

# --- Type coercions ---
t("type: Integer") {
  val = nil
  p = OptionParser.new { |o| o.on("-n NUM", Integer) { |v| val = v } }
  p.parse(["-n", "42"])
  [val, val.class]
}
t("type: Integer negative") {
  val = nil
  p = OptionParser.new { |o| o.on("-n NUM", Integer) { |v| val = v } }
  p.parse(["-n", "-7"])
  val
}
t("type: Integer invalid raises InvalidArgument") {
  p = OptionParser.new { |o| o.on("-n NUM", Integer) }
  p.parse(["-n", "abc"])
}
t("type: Float") {
  val = nil
  p = OptionParser.new { |o| o.on("-f F", Float) { |v| val = v } }
  p.parse(["-f", "3.14"])
  [val, val.class]
}
t("type: Float invalid raises InvalidArgument") {
  p = OptionParser.new { |o| o.on("-f F", Float) }
  p.parse(["-f", "xyz"])
}
t("type: Array splits on comma") {
  val = nil
  p = OptionParser.new { |o| o.on("--list a,b,c", Array) { |v| val = v } }
  p.parse(["--list", "x,y,z"])
  val
}
t("type: TrueClass") {
  val = nil
  p = OptionParser.new { |o| o.on("-t [BOOL]", TrueClass) { |v| val = v } }
  p.parse(["-t", "false"])
  val
}
t("type: TrueClass yes") {
  val = nil
  p = OptionParser.new { |o| o.on("-t [BOOL]", TrueClass) { |v| val = v } }
  p.parse(["-t", "yes"])
  val
}
t("type: Regexp") {
  val = nil
  p = OptionParser.new { |o| o.on("-r PAT", Regexp) { |v| val = v } }
  p.parse(["-r", "foo\\d+"])
  val.source
}
t("type: DecimalInteger") {
  val = nil
  p = OptionParser.new { |o| o.on("-d N", OptionParser::DecimalInteger) { |v| val = v } }
  p.parse(["-d", "100"])
  val
}
t("type: OctalInteger") {
  val = nil
  p = OptionParser.new { |o| o.on("-o N", OptionParser::OctalInteger) { |v| val = v } }
  p.parse(["-o", "077"])
  val
}
t("type: DecimalNumeric float") {
  val = nil
  p = OptionParser.new { |o| o.on("-x N", OptionParser::DecimalNumeric) { |v| val = v } }
  p.parse(["-x", "2.5"])
  val
}
t("accept: custom converter") {
  tag = Class.new
  val = nil
  p = OptionParser.new do |o|
    o.accept(tag, /\A\w+:\w+\z/) { |s| s.split(":") }
    o.on("--pair P", tag) { |v| val = v }
  end
  p.parse(["--pair", "k:v"])
  val
}

# --- Value restrictions ---
t("restrict: array allowed value") {
  val = nil
  p = OptionParser.new { |o| o.on("--color C", ["red", "green"]) { |v| val = v } }
  p.parse(["--color", "red"])
  val
}
t("restrict: array invalid raises InvalidArgument") {
  p = OptionParser.new { |o| o.on("--color C", ["red", "green"]) }
  p.parse(["--color", "blue"])
}
t("restrict: hash maps key to value") {
  val = nil
  p = OptionParser.new { |o| o.on("--color C", { "r" => :red, "g" => :green }) { |v| val = v } }
  p.parse(["--color", "g"])
  val
}
t("restrict: hash prefix matches") {
  val = nil
  p = OptionParser.new { |o| o.on("--env E", { "dev" => :development, "prod" => :production }) { |v| val = v } }
  p.parse(["--env", "de"])
  val
}
t("restrict: regexp match succeeds") {
  val = nil
  p = OptionParser.new { |o| o.on("--code C", /\A\d{3}\z/) { |v| val = v } }
  p.parse(["--code", "200"])
  val
}
t("restrict: regexp mismatch raises InvalidArgument") {
  p = OptionParser.new { |o| o.on("--code C", /\A\d{3}\z/) }
  p.parse(["--code", "abc"])
}

# --- into: hash ---
t("into: collects flags and values") {
  opts = {}
  p = OptionParser.new do |o|
    o.on("-v", "--verbose")
    o.on("-n NUM", Integer)
    o.on("--[no-]color")
  end
  rest = p.parse(["-v", "-n", "3", "--no-color", "file"], into: opts)
  [opts, rest]
}
t("into: hyphenated long option key") {
  opts = {}
  p = OptionParser.new { |o| o.on("--dry-run") }
  p.parse(["--dry-run"], into: opts)
  opts
}

# --- Errors & hierarchy ---
t("error: unknown option raises InvalidOption") {
  OptionParser.new.parse(["--nope"])
}
t("error: missing arg raises MissingArgument") {
  p = OptionParser.new { |o| o.on("-n NUM") }
  p.parse(["-n"])
}
t("error: needless arg raises NeedlessArgument") {
  p = OptionParser.new { |o| o.on("--flag") }
  p.parse(["--flag=1"])
}
t("error: ambiguous long option raises AmbiguousOption") {
  p = OptionParser.new { |o| o.on("--foo"); o.on("--foobar") }
  p.parse(["--fo"])
}
t("error: ambiguous hash value raises AmbiguousArgument") {
  p = OptionParser.new { |o| o.on("--x V", { "ab" => 1, "ac" => 2 }) }
  p.parse(["--x", "a"])
}
t("error: hierarchy under ParseError") {
  [
    OptionParser::InvalidOption < OptionParser::ParseError,
    OptionParser::MissingArgument < OptionParser::ParseError,
    OptionParser::InvalidArgument < OptionParser::ParseError,
    OptionParser::NeedlessArgument < OptionParser::ParseError,
    OptionParser::AmbiguousOption < OptionParser::ParseError,
    OptionParser::ParseError < StandardError
  ]
}

# --- Metadata & help formatting ---
t("banner: getter and setter") {
  p = OptionParser.new
  p.banner = "Usage: app [opts]"
  p.banner
}
t("program_name: getter and setter") {
  p = OptionParser.new
  p.program_name = "mycli"
  p.program_name
}
t("version: and release") {
  p = OptionParser.new
  p.version = [1, 2, 3]
  p.release = "beta"
  [p.version, p.release]
}
t("help: includes banner and switch") {
  p = OptionParser.new do |o|
    o.banner = "Usage: tool"
    o.on("-v", "--verbose", "Loud output")
  end
  h = p.help
  [h.include?("Usage: tool"), h.include?("--verbose"), h.include?("Loud output")]
}
t("to_s: matches help") {
  p = OptionParser.new { |o| o.banner = "U"; o.on("-x") }
  p.to_s == p.help
}
t("on_head: appears before on") {
  p = OptionParser.new do |o|
    o.on("--second")
    o.on_head("--first")
  end
  s = p.help
  s.index("--first") < s.index("--second")
}
t("on_tail: appears after on") {
  p = OptionParser.new do |o|
    o.on_tail("--last")
    o.on("--middle")
  end
  s = p.help
  s.index("--middle") < s.index("--last")
}
t("separator: appears in help") {
  p = OptionParser.new do |o|
    o.separator "Common:"
    o.on("-h")
  end
  p.help.include?("Common:")
}
t("summary_width: getter and setter") {
  p = OptionParser.new
  p.summary_width = 20
  p.summary_width
}
t("summary_indent: getter and setter") {
  p = OptionParser.new
  p.summary_indent = "  "
  p.summary_indent
}
t("parse: empty argv returns empty array") {
  OptionParser.new { |o| o.on("-v") }.parse([])
}
t("parse: multiple occurrences overwrite value") {
  vals = []
  p = OptionParser.new { |o| o.on("-i X") { |v| vals << v } }
  p.parse(["-i", "1", "-i", "2"])
  vals
}
t("chain: parse! with into and type coercion") {
  opts = {}
  argv = ["--count", "5", "--tags", "a,b", "pos1", "pos2"]
  OptionParser.new do |o|
    o.on("--count N", Integer)
    o.on("--tags T", Array)
  end.parse!(argv, into: opts)
  [opts, argv]
}
