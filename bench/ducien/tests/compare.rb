# Compares two run.sh results (default: mri and pure) test by test.
#
#   ruby bench/ducien/tests/compare.rb [base] [other] [--top N]
#
# Prints: totals and wall time, tests that pass on base but not on other
# (grouped by error class, message and first app/gem frame: one group is
# usually one missing or broken thing in other), and the tests and test
# files with the largest time ratio other/base.
require "json"

dir = File.expand_path(ENV["WORK"] || File.join(__dir__, "../../../tmp/ducien-test"))
top = (i = ARGV.index("--top")) ? ARGV.slice!(i, 2)[1].to_i : 25
base, other = ARGV[0] || "mri", ARGV[1] || "pure"

load_run = lambda do |name|
  rows = File.readlines(File.join(dir, "results", "#{name}.jsonl")).map { JSON.parse(_1) }
  meta = rows.find { _1["meta"] }&.fetch("meta")
  tests = rows.reject { _1["meta"] }.to_h { [_1["name"], _1] }
  wall = File.read(File.join(dir, "results", "#{name}.log"))[/wall=([\d.]+)s/, 1].to_f
  [meta, tests, wall]
end
bm, b, bwall = load_run.(base)
om, o, owall = load_run.(other)

summary = lambda do |name, meta, tests, wall|
  by = tests.values.group_by { _1["result"] }.transform_values(&:size)
  sum = tests.values.sum { _1["time"] }
  printf "%-9s %-28s %4d tests  pass %4d fail %3d error %3d skip %3d  wall %7.1fs  in tests %7.1fs  outside %6.1fs\n",
         name, meta && "#{meta['engine']} #{meta['version']}#{' +YJIT' if meta['yjit']}", tests.size,
         by["pass"].to_i, by["fail"].to_i, by["error"].to_i, by["skip"].to_i, wall, sum, wall - sum
end
summary.(base, bm, b, bwall)
summary.(other, om, o, owall)
missing = b.keys - o.keys
puts "#{missing.size} tests ran on #{base} but not on #{other} (load error in their file?)" if missing.any?

frame = lambda do |bt|
  (bt || []).map { _1.sub(%r{\A.*?/(gems|app|lib|config|test)/}, '\1/') }
            .find { _1 !~ %r{\Agems/(minitest|activesupport-[\d.]+/lib/active_support/testing)} } || "?"
end
regress = b.select { |n, t| t["result"] == "pass" && o[n] && o[n]["result"] != "pass" }.keys
puts "\n== #{regress.size} tests pass on #{base}, not on #{other}"
regress.group_by { |n| t = o[n]; [t["error_class"], t["message"].to_s.lines.first.to_s.strip[0, 160], frame.(t["backtrace"])] }
       .sort_by { -_2.size }.each do |(cls, msg, fr), names|
  printf "%4d  %s: %s\n      at %s\n      e.g. %s\n", names.size, cls, msg, fr, names.first
end

both = b.keys.select { |n| o[n] && b[n]["result"] == "pass" && o[n]["result"] == "pass" }
puts "\n== slowest by ratio #{other}/#{base} (tests passing on both, #{base} >= 5 ms)"
both.select { b[_1]["time"] >= 0.005 }.sort_by { -o[_1]["time"] / b[_1]["time"] }.first(top).each do |n|
  printf "%6.1fx  %8.1f ms  %8.1f ms  %s\n", o[n]["time"] / b[n]["time"], b[n]["time"] * 1000, o[n]["time"] * 1000, n
end

puts "\n== test files by #{other} time over #{base} (passing on both)"
files = both.group_by { b[_1]["file"] }.map do |f, ns|
  bt = ns.sum { b[_1]["time"] }
  ot = ns.sum { o[_1]["time"] }
  [f, ns.size, bt, ot]
end
files.sort_by { -(_4 - _3) }.first(top).each do |f, n, bt, ot|
  printf "%6.1fx  %8.1f ms  %8.1f ms  %3d tests  %s\n", ot / bt, bt * 1000, ot * 1000, n, f
end
bt = both.sum { b[_1]["time"] }
ot = both.sum { o[_1]["time"] }
printf "\nall %d tests passing on both: %s %.1fs, %s %.1fs, ratio %.2fx\n", both.size, base, bt, other, ot, ot / bt
