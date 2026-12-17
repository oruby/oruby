# Compares MRI, ORuby and Ibis on the AOT benchmark suites and prints a
# Markdown table with a short summary. Run it with any Ruby (MRI recommended):
#
#   ruby bench/aot/compare.rb                      # suite.rb and suite_oo.rb
#   ruby bench/aot/compare.rb -n 5 core_scan.rb    # 5 runs, another suite
#   ruby bench/aot/compare.rb --mri /path/to/ruby --out tmp/bench.md
#
# Runtimes (columns):
#   MRI          --mri (default: $ORUBY_MRI, else mise's 4.1.0-preview1, else `ruby`)
#   MRI+YJIT     the same Ruby with --yjit, only when it was built with YJIT
#   ORuby        bin/oruby, the cgo interpreter (run `make bin` first)
#   Ibis interp  the pure Go runtime interpreting the suite's mrbc bytecode
#   Ibis AOT     the suite compiled to Go by oruby-compiler -runtime pure
#
# Each suite line is "<name> <ms> ms [result]". Runtimes take turns within each
# round, and a cell is the median of the rounds. Every runtime must print the
# same result per line; a difference is reported, not hidden. The timers have
# 1 ms resolution, so ratios of small numbers are rough.
#
# Build products (the Ibis runner, the compiler, the AOT binaries) go to
# tmp/bench-compare and are rebuilt on every run, so they match the tree.

require "optparse"
require "fileutils"

ROOT = File.expand_path("../..", __dir__)
DIR = File.join(ROOT, "bench", "aot")

runs = 3
out = nil
mri = ENV["ORUBY_MRI"]
mri ||= [File.expand_path("~/.local/share/mise/installs/ruby/4.1.0-preview1/bin/ruby")].find { |p| File.executable?(p) }
mri ||= "ruby"
work = File.join(ROOT, "tmp", "bench-compare")
OptionParser.new do |o|
  o.banner = "usage: ruby bench/aot/compare.rb [options] [suite.rb ...]"
  o.on("-n", "--runs N", Integer, "rounds per suite (default 3)") { |v| runs = v }
  o.on("--mri PATH", "the Ruby to compare with") { |v| mri = v }
  o.on("--out FILE", "also write the report to FILE") { |v| out = v }
  o.on("--work DIR", "build directory (default tmp/bench-compare)") { |v| work = v }
end.parse!
suites = ARGV.empty? ? %w[suite.rb suite_oo.rb] : ARGV
suites = suites.map { |s| File.exist?(s) ? File.expand_path(s) : File.join(DIR, s) }
suites.each { |s| abort "no such suite: #{s}" unless File.exist?(s) }

def sh(*cmd, chdir: ROOT, what:)
  env = cmd.first.is_a?(Hash) ? cmd.shift : {}
  txt = IO.popen(env, cmd, chdir: chdir, err: [:child, :out], &:read)
  abort "#{what} failed:\n#{cmd.join(" ")}\n#{txt}" unless $?.success?
  txt
end

oruby = File.join(ROOT, "bin", "oruby")
mrbc = File.join(ROOT, "mruby", "build", "host", "bin", "mrbc")
abort "#{oruby} is missing: run `make bin`" unless File.executable?(oruby)
abort "#{mrbc} is missing: run `make`" unless File.executable?(mrbc)
abort "#{mri} does not run" unless system(mri, "-e", "0", out: File::NULL, err: File::NULL)
yjit = system(mri, "--yjit", "-e", "exit(defined?(RubyVM::YJIT) && RubyVM::YJIT.enabled? ? 0 : 1)",
              out: File::NULL, err: File::NULL)
mri_version = `#{mri} -e 'print RUBY_DESCRIPTION'`

FileUtils.mkdir_p(work)
warn "building the Ibis runner and the compiler in #{work}"
ibis_run = File.join(work, "ibis-run")
compiler = File.join(work, "oruby-compiler")
sh({ "CGO_ENABLED" => "0" }, "go", "build", "-tags", "oruby_pure", "-o", ibis_run, "bench/aot/ibis_run.go", what: "Ibis runner build")
sh("go", "build", "-o", compiler, "./cmd/oruby-compiler", what: "compiler build")

LINE = /\A(.+?)\s+(\d+) ms\s*(.*)\z/

def parse(txt)
  txt.each_line.filter_map do |l|
    m = LINE.match(l.strip) or next
    [m[1], m[2].to_i, m[3]]
  end
end

def median(a)
  s = a.sort
  s.size.odd? ? s[s.size / 2] : (s[s.size / 2 - 1] + s[s.size / 2]) / 2.0
end

def size_s(bytes)
  bytes >= 1_000_000 ? format("%.1f MB", bytes / 1_000_000.0) : format("%.1f KB", bytes / 1000.0)
end

def dir_size(dir)
  Dir.glob(File.join(dir, "**", "*"), File::FNM_DOTMATCH).sum { |f| File.file?(f) && !File.symlink?(f) ? File.size(f) : 0 }
end

def fmt(x)
  x.is_a?(Float) ? format("%.1f", x) : x.to_s
end

def ratio(a, b)
  return "–" if b.nil? || b.zero?
  format("%.2f×", a.to_f / b)
end

report = []
report << "# ORuby / Ibis / MRI benchmark"
report << ""
report << "- date: #{Time.now.strftime("%Y-%m-%d %H:%M")}, host: #{`uname -sm`.strip}"
report << "- tree: #{`git -C #{ROOT} rev-parse --short HEAD`.strip}#{`git -C #{ROOT} status --porcelain`.empty? ? "" : " (with uncommitted changes)"}, mruby #{`git -C #{ROOT}/mruby rev-parse --short HEAD`.strip}"
report << "- MRI: #{mri_version}#{yjit ? "" : " (built without YJIT: no YJIT column)"}"
report << "- #{runs} rounds per suite, median per line, times in ms (lower is better)"

totals = Hash.new { |h, k| h[k] = Hash.new(0) }
per_suite_sizes = {}
all_names = []
mismatches = []
slowest = []

suites.each do |suite|
  name = File.basename(suite, ".rb")
  warn "#{name}: compiling for Ibis"
  mrb = File.join(work, "#{name}.mrb")
  sh(mrbc, "-o", mrb, suite, what: "mrbc #{name}")
  aot = File.join(work, "ibis-aot-#{name}")
  sh({ "ORUBY_PATH" => ROOT }, compiler, "-runtime", "pure", "-gems", "core", "-build", aot,
     "-o", File.join(work, "aot-#{name}"), suite, chdir: work, what: "AOT build of #{name}")

  cmds = { "MRI" => [mri, "--disable-gems", suite] }
  cmds["MRI+YJIT"] = [mri, "--disable-gems", "--yjit", suite] if yjit
  cmds["ORuby"] = [oruby, "--disable-gems", suite]
  cmds["Ibis interp"] = [ibis_run, mrb]
  cmds["Ibis AOT"] = [aot]
  all_names |= cmds.keys
  per_suite_sizes[name] = { mrb: File.size(mrb), aot: File.size(aot) }

  times = Hash.new { |h, k| h[k] = Hash.new { |h2, k2| h2[k2] = [] } }
  results = Hash.new { |h, k| h[k] = {} }
  order = []
  runs.times do |i|
    cmds.each do |rt, cmd|
      warn "#{name}: round #{i + 1}/#{runs}, #{rt}"
      parse(sh(*cmd, what: "#{rt} on #{name}")).each do |b, ms, res|
        order << b unless order.include?(b)
        times[b][rt] << ms
        results[b][rt] = res
      end
    end
  end

  report << ""
  report << "## #{name}"
  report << ""
  report << "| benchmark | " + cmds.keys.join(" | ") + " |"
  report << "|---|" + cmds.keys.map { "---:" }.join("|") + "|"
  sums = Hash.new(0)
  order.each do |b|
    cells = cmds.keys.map do |rt|
      t = times[b][rt]
      next "missing" if t.empty?
      m = median(t)
      sums[rt] += m
      fmt(m)
    end
    report << "| #{b} | " + cells.join(" | ") + " |"
    vals = results[b].values.uniq
    mismatches << "#{name} / #{b}: " + results[b].map { |rt, r| "#{rt}=#{r.inspect}" }.join(", ") if vals.size > 1
    base = times[b]["MRI"].empty? ? nil : median(times[b]["MRI"])
    if base && base >= 3
      (cmds.keys - %w[MRI MRI+YJIT]).each do |rt|
        next if times[b][rt].empty?
        slowest << [median(times[b][rt]).to_f / base, rt, "#{name} / #{b}"]
      end
    end
  end
  report << "| **total** | " + cmds.keys.map { |rt| "**#{fmt(sums[rt])}**" }.join(" | ") + " |"
  report << "| vs MRI | " + cmds.keys.map { |rt| ratio(sums[rt], sums["MRI"]) }.join(" | ") + " |"
  sums.each { |rt, v| totals[name][rt] = v }
end

# Sizes: what each runtime needs on disk to run a suite.
mri_bin = File.realpath(IO.popen([mri, "-e", "print RbConfig.ruby"], &:read))
mri_lib = IO.popen([mri, "-e", "print File.join(RbConfig::CONFIG['libdir'], RbConfig::CONFIG['LIBRUBY_SO'].to_s)"], &:read)
mri_std = IO.popen([mri, "-e", "print RbConfig::CONFIG['rubylibdir']"], &:read)
orb_dir = File.join(ROOT, "lib", "oruby", "4.1.0")
orbs = Dir.glob(File.join(orb_dir, "*.orb")).sort
report << ""
report << "## Sizes"
report << ""
report << "| runtime | executable | library / program files | stdlib on disk |"
report << "|---|---:|---|---:|"
mri_lib_cell = File.file?(mri_lib) ? "#{File.basename(mri_lib)} #{size_s(File.size(mri_lib))}" : "static (no libruby)"
report << "| MRI | #{size_s(File.size(mri_bin))} | #{mri_lib_cell} | #{File.directory?(mri_std) ? size_s(dir_size(mri_std)) : "–"} (rubylibdir) |"
orb_cell = orbs.map { |o| "#{File.basename(o)} #{size_s(File.size(o))}" }.join(", ")
report << "| ORuby | #{size_s(File.size(oruby))} | #{orb_cell.empty? ? "–" : orb_cell} | #{size_s(dir_size(orb_dir))} (lib/oruby/4.1.0) |"
per_suite_sizes.each do |n, sz|
  report << "| Ibis interp (#{n}) | #{size_s(File.size(ibis_run))} | #{n}.mrb #{size_s(sz[:mrb])} | – (none) |"
end
per_suite_sizes.each do |n, sz|
  report << "| Ibis AOT (#{n}) | #{size_s(sz[:aot])} | – (self-contained) | – (none) |"
end
report << ""
report << "Ibis AOT is built with `-gems core` and not stripped. The ORuby .orb files are the precompiled Ruby stdlib and RubyGems that ship beside bin/oruby."

report << ""
report << "## Summary"
report << ""
report << "Total time relative to MRI (below 1.00× is faster than MRI):"
report << ""
(all_names - ["MRI"]).each do |rt|
  per = suites.map do |s|
    n = File.basename(s, ".rb")
    "#{n} #{ratio(totals[n][rt], totals[n]["MRI"])}"
  end
  report << "- **#{rt}**: " + per.join(", ")
end
interp = suites.map do |s|
  n = File.basename(s, ".rb")
  "#{n} #{ratio(totals[n]["Ibis interp"], totals[n]["ORuby"])}"
end
report << "- **Ibis interp vs ORuby** (below 1.00× is Ibis faster): " + interp.join(", ")
aot = suites.map do |s|
  n = File.basename(s, ".rb")
  "#{n} #{ratio(totals[n]["Ibis interp"], totals[n]["Ibis AOT"])}"
end
report << "- **AOT speedup over the Ibis interpreter**: " + aot.join(", ")
worst = slowest.sort_by { |r, *| -r }.first(5)
unless worst.empty?
  report << ""
  report << "Furthest behind MRI (lines where MRI takes 3 ms or more):"
  report << ""
  worst.each { |r, rt, b| report << "- #{b}: #{rt} #{format("%.1f", r)}× MRI" }
end
report << ""
if mismatches.empty?
  report << "All runtimes printed the same result on every line."
else
  report << "**Results differ** (a correctness problem, not a timing one):"
  report << ""
  mismatches.each { |m| report << "- #{m}" }
end

text = report.join("\n") + "\n"
puts text
if out
  File.write(out, text)
  warn "report written to #{out}"
end
