# Run with the reference Ruby to collect cases for TestMrbreCompileCorpus and
# TestMrbreMatchCorpus. Takes the mruby-regexp directory and ruby/spec root.
require "base64"
require "json"
require "prism"

gem, spec = ARGV
probe = File.read(File.join(gem, "tools/difftest/probe.rb"))
# Load the upstream data builders without running their Ruby regexp probe.
probe = probe.lines.reject { |line| line.start_with?('puts "#build', '     " unicode=') }.join
eval(probe.split(/^CLASSIFIERS = /, 2).first, TOPLEVEL_BINDING)
load File.join(gem, "tools/difftest/corpus.rb")

encode = ->(s) { Base64.strict_encode64(s) }
patterns = PATTERNS.product(FLAGS).map { |s, flags| [encode.call(s), flag_value(flags)] }
dirs = %w[language/regexp core/regexp core/matchdata core/string library/stringscanner]
files = Dir.glob(File.join(gem, "test/*.rb"))
files += dirs.flat_map { |dir| Dir.glob(File.join(spec, dir, "**/*.rb")) }
def regexp_call(node)
  return unless node.is_a?(Prism::CallNode) && %i[new compile].include?(node.name)
  receiver = node.receiver
  return unless receiver.is_a?(Prism::ConstantReadNode) && receiver.name == :Regexp

  args = node.arguments&.arguments
  return unless args && (1..2).cover?(args.size) && args.first.is_a?(Prism::StringNode)
  flags = case args[1]
  when Prism::IntegerNode then args[1].value
  when Prism::StringNode then flag_value(args[1].unescaped)
  when Prism::TrueNode then 1
  when nil, Prism::FalseNode, Prism::NilNode, Prism::KeywordHashNode then 0
  else return
  end
  [args.first.unescaped, flags]
end

files.sort.each do |path|
  nodes = [Prism.parse_file(path).value]
  until nodes.empty?
    node = nodes.pop
    nodes.concat(node.compact_child_nodes)
    if node.is_a?(Prism::RegularExpressionNode) || node.is_a?(Prism::MatchLastLineNode)
      opts = node.ignore_case? ? 1 : 0
      opts |= 2 if node.extended?
      opts |= 4 if node.multi_line?
      opts |= 32 if node.ascii_8bit?
      patterns << [encode.call(node.unescaped), opts]
    elsif (call = regexp_call(node))
      patterns << [encode.call(call[0]), call[1]]
    end
  end
end

puts JSON.generate(
  patterns: patterns.uniq,
  subjects: (SUBJECTS + ["aaabbb", "abb", "abccba", "ab
ab", "needle", "µµ", "\x00"]).map(&encode),
  classifiers: classifiers.map { |s, flags| [encode.call(s), flags] },
  characters: CORPUS.map { |cp| encode.call(utf8(cp)) }
)
