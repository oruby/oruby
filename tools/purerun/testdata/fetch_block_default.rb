# a default given beside a block: the block wins, with a warning at the
# caller's line
$fd = []
module Warning
  def self.warn(m, **) = $fd << m[/\d+: warning: .*/]
end
$VERBOSE = false
{a: 1}.fetch(:a, 2) { 3 }
def through(h, k, *a, &b) = h.fetch(k, *a, &b)
t("hash hit") { [through({a: 1}, :a, 2) { 3 }, $fd.size] }
t("hash miss") { [{a: 1}.fetch(:b, 2) { |k| [k, 3] }, $fd.size] }
t("hash plain") { [{a: 1}.fetch(:b, 2), {a: 1}.fetch(:b) { 3 }, $fd.size] }
t("array hit") { [[1].fetch(0, 2) { 3 }, $fd.size] }
t("array miss") { [[1].fetch(5, 2) { 3 }, $fd.size] }
t("array new") { [Array.new(2, 7) { |i| i }, Array.new(0, 7) { |i| i }, $fd.size] }
t("env") { [ENV.fetch("NO_SUCH_VAR_X", 2) { 3 }, $fd.size] }
t("thread") { [Thread.current.fetch(:nope, 2) { 3 }, $fd.size] }
t("count") { $fd.size }
t("text") { $fd.map { |m| m.sub(/\A\d+: /, "") }.uniq }
first = $fd[0].to_i
t("lines") { $fd.map { |m| m.to_i - first } }
