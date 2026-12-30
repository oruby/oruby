# Applies every build-time patch of mruby's sources (mruby_vm_compat.rb,
# mruby_hash_codes.rb) to an mruby tree without building, and reports each
# spot whose upstream text drifted: the build stops at the first one.
#
#   ruby scripts/mruby_patch_check.rb [MRUBY_ROOT]   (default: mruby/)
#
# Run it on a checkout of the mruby revision to move to (a git worktree of
# the submodule) before updating the submodule. Exit status 1 on any drift.
MRUBY_ROOT = File.expand_path(ARGV[0] || File.join(__dir__, "../mruby"))
require_relative "mruby_vm_compat"
require_relative "mruby_hash_codes"

module ORubyVMCompat
  @misses = []
  class << self
    attr_reader :misses
    attr_accessor :current

    def replace(source, before, after)
      index = source.index(before)
      if index && !source.index(before, index + before.bytesize)
        source[index, before.bytesize] = after
      else
        site = caller_locations(1, 4).map { |l| "#{File.basename(l.path)}:#{l.lineno} #{l.label}" }
          .find { |s| !s.include?("block in patch") } || "?"
        @misses << [current, index ? "ambiguous" : "missing", before.lines.first.strip, site]
      end
    end
  end
end

SRC = %w[vm gc state class refinement proc array variable error kernel object symbol numeric string unicase].to_h do |n|
  ["src/#{n}.c", { "vm" => :vm, "class" => :const_names, "refinement" => :refinement, "proc" => :proc_identity,
                   "array" => :array_splat, "error" => :chilled_mutation, "kernel" => :defined_queries,
                   "object" => :kind_of_mt, "symbol" => :symbol_encodings, "string" => :string_splice, "unicase" => :unicode_case }.fetch(n, n.to_sym)]
end
GEMS = {
  "mruby-objectspace-weakmap/src/weakmap.c" => :weakmap,
  "mruby-objectspace/src/mruby_objectspace.c" => :objectspace,
  "mruby-compiler/src/codegen.c" => :implicit_rest,
  "mruby-compiler/src/compile.c" => :compile_source_encoding,
  "mruby-compiler/src/mruby_compat.c" => :load_symbol_encoding,
  "mruby-string-ext/src/string.c" => :chilled_uplus,
  "mruby-fiber/src/fiber.c" => :fiber_root_transfer,
  "mruby-method/src/method.c" => :method_lookup,
  "mruby-eval/src/eval.c" => :eval_source,
  "mruby-metaprog/src/metaprog.c" => :metaclass_singleton_methods,
  "mruby-regexp/src/re_exec.c" => :regexp_executor,
  "mruby-regexp/src/re_compile.c" => :regexp_compiler,
  "mruby-regexp/src/re_utf8.c" => :regexp_unicode
}.transform_keys { |k| "mrbgems/#{k}" }

errors = []
SRC.merge(GEMS).each do |file, patch|
  path = File.join(MRUBY_ROOT, file)
  unless File.exist?(path)
    errors << "#{file}: no such file (#{patch})"
    next
  end
  ORubyVMCompat.current = file
  begin
    ORubyVMCompat.public_send(patch, File.binread(path))
  rescue => e
    errors << "#{file}: #{patch}: #{e.class}: #{e.message}"
  end
end
ORubyVMCompat.current = "src/hash.c"
begin
  hash = File.binread(File.join(MRUBY_ROOT, "src/hash.c"))
  ORubyHashCodes.patch(hash)
  ORubyVMCompat.hash_iteration(hash)
  ORubyVMCompat.hash_front(hash)
rescue => e
  errors << "src/hash.c: #{e.class}: #{e.message}"
end

ORubyVMCompat.misses.each { |file, kind, text, site| puts "#{file}: #{kind}: #{text}   (#{site})" }
errors.each { |e| puts e }
n = ORubyVMCompat.misses.size + errors.size
puts n.zero? ? "all patches apply to #{MRUBY_ROOT}" : "#{n} patch spots need review"
exit(n.zero? ? 0 : 1)
