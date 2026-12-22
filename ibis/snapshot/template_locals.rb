# frozen_string_literal: true

# Static extractor of the local-name sets each partial is rendered with,
# from the `render` calls in the app's views (as Action View compiles them
# to Ruby), controllers and helpers, parsed with Prism. The Ibis build
# compiles a non-strict partial once per set: Action View compiles one
# method per set of local names (sorted, as its resolver sorts them).
#
#   IbisLocalsExtractor.extract(Rails.root.to_s)
#   # => { "shared/sidebar_user" => [[:user]], ... }

require "json"
require "prism"
require "set"

module IbisLocalsExtractor
  NON_PARTIAL_CONTROLLER_KEYS = %w[
    json plain html xml js body inline file template action nothing head status
    content_type location callback formats variants handlers
  ].to_set.freeze

  RESERVED_RENDER_OPTIONS = %w[
    partial layout locals object collection as spacer_template cached formats
    variants handlers status content_type location
  ].to_set.freeze

  STRICT_LOCALS_RE = /<%#\s*locals:\s*\(/

  class << self
    attr_accessor :erb_compiler

    # Returns { "<partial virtual path>" => [[sym, ...], ...] } for non-strict
    # partials only, with each key set deduplicated and sorted.
    def extract(app_root)
      detailed = extract_detailed(app_root)
      out = {}
      detailed[:partials].each do |partial, sets|
        out[partial] = sets.map { |ks| ks.map(&:to_sym).sort }
      end
      out
    end

    # Returns the full structured report (matching ducien-locals.json).
    def extract_detailed(app_root)
      views_root = File.join(app_root, "app", "views")
      all_partials = Set.new
      strict_locals = Set.new
      view_files = []

      Dir.glob(File.join(views_root, "**", "*")).sort.each do |file|
        next unless File.file?(file)
        view_files << file
        rel = file[(views_root.size + 1)..]
        dir, leaf = File.split(rel)
        stem = leaf.split(".").first
        next unless stem
        is_partial = stem.start_with?("_")
        name = is_partial ? stem[1..] : stem
        vpath = dir == "." ? name : "#{dir}/#{name}"
        all_partials << vpath if is_partial
        begin
          src = File.binread(file).force_encoding("UTF-8")
          strict_locals << vpath if src.valid_encoding? && src.match?(STRICT_LOCALS_RE)
        rescue StandardError
          # unreadable: its key sets are not needed
        end
      end

      stats = {
        view_files: view_files.size,
        erb_files: 0,
        erb_parse_errors: 0,
        controller_files: 0,
        helper_files: 0,
        total_render_sites: 0,
        ignored_non_partial: 0,
        resolved_sites: 0,
        strict_partial_sites: 0,
        dynamic_sites: 0,
        dynamic_reasons: Hash.new(0)
      }
      partials_map = Hash.new { |h, k| h[k] = Set.new }
      dynamic_sites = []
      by_file = Hash.new { |h, k| h[k] = [] }

      compiler = resolve_erb_compiler

      # Parse views (.erb)
      view_files.each do |file|
        next unless file.end_with?(".erb")
        stats[:erb_files] += 1
        rel = "app/views/" + file[(views_root.size + 1)..]
        dir = File.dirname(file[(views_root.size + 1)..])
        dir = "" if dir == "."
        raw = File.binread(file).force_encoding("UTF-8")
        begin
          ruby_src = compiler.call(raw)
          parsed = Prism.parse(ruby_src)
          unless parsed.success?
            stats[:erb_parse_errors] += 1
            next
          end
          visitor = RenderVisitor.new(
            file_rel: rel,
            current_dir: dir,
            is_view: true,
            all_partials: all_partials,
            strict_locals: strict_locals,
            stats: stats,
            partials_map: partials_map,
            dynamic_sites: dynamic_sites,
            by_file: by_file
          )
          parsed.value.accept(visitor)
        rescue StandardError, SyntaxError
          stats[:erb_parse_errors] += 1
        end
      end

      # Parse controllers and helpers using Prism.parse(File.binread(file))
      # for pure-runtime compatibility (no Prism.parse_file dependency).
      [
        ["controllers", :controller_files],
        ["helpers", :helper_files]
      ].each do |subdir, stat_key|
        root = File.join(app_root, "app", subdir)
        next unless File.directory?(root)
        Dir.glob(File.join(root, "**", "*.rb")).sort.each do |file|
          stats[stat_key] += 1
          rel = file[(app_root.size + 1)..]
          parsed = begin
            Prism.parse(File.binread(file))
          rescue StandardError
            next
          end
          next unless parsed.success?
          visitor = RenderVisitor.new(
            file_rel: rel,
            current_dir: "",
            is_view: false,
            all_partials: all_partials,
            strict_locals: strict_locals,
            stats: stats,
            partials_map: partials_map,
            dynamic_sites: dynamic_sites,
            by_file: by_file
          )
          begin
            parsed.value.accept(visitor)
          rescue StandardError
            # the sets found before the error are kept
          end
        end
      end

      normalized_partials = {}
      partials_map.keys.sort.each do |k|
        normalized_partials[k] = partials_map[k].to_a.sort
      end

      {
        partials: normalized_partials,
        strict_locals: strict_locals.to_a.sort,
        stats: stats.merge(
          distinct_partials: normalized_partials.size,
          distinct_partial_key_sets: normalized_partials.values.sum(&:size),
          dynamic_reasons: stats[:dynamic_reasons].sort_by { |_, v| -v }.to_h
        ),
        dynamic_sites: dynamic_sites,
        by_file: by_file.sort.to_h
      }
    end

    def resolve_erb_compiler
      return @erb_compiler if @erb_compiler
      if defined?(ActionView::Template::Handlers::ERB)
        impl = ActionView::Template::Handlers::ERB.erb_implementation
        return ->(raw) { impl.new(raw, escape: true).src }
      end
      raise LoadError, "ActionView::Template::Handlers::ERB is not loaded; pass --erubi-lib PATH when running standalone"
    end

    def normalize_partial_path(raw, current_dir:, is_view:)
      return nil if raw.nil? || raw.empty?
      path = raw.dup
      if path.include?("/")
        parts = path.split("/")
        parts[-1] = parts[-1].sub(/\A_/, "")
        parts.join("/")
      else
        name = path.sub(/\A_/, "")
        is_view ? (current_dir.empty? ? name : "#{current_dir}/#{name}") : nil
      end
    end

    def simple_singular(word)
      if word.end_with?("ies") && word.size > 3
        word[0..-4] + "y"
      elsif word.end_with?("ses") && word.size > 3
        word[0..-3]
      elsif word.end_with?("s") && !word.end_with?("ss") && word.size > 1
        word[0..-2]
      else
        word
      end
    end

    def literal_str(node)
      case node
      when Prism::StringNode, Prism::SymbolNode
        node.unescaped
      else
        nil
      end
    end

    def extract_hash_keys(hash_node)
      return [:dynamic, "non-hash locals"] unless hash_node.is_a?(Prism::HashNode) || hash_node.is_a?(Prism::KeywordHashNode)
      keys = []
      hash_node.elements.each do |el|
        case el
        when Prism::AssocNode
          k = literal_str(el.key)
          return [:dynamic, "non-literal local key"] if k.nil?
          keys << k
        when Prism::AssocSplatNode
          return [:dynamic, "splat (**) in locals"]
        else
          return [:dynamic, "unknown hash element #{el.class}"]
        end
      end
      [:ok, keys]
    end
  end

  class RenderVisitor < Prism::Visitor
    def initialize(file_rel:, current_dir:, is_view:, all_partials:, strict_locals:, stats:, partials_map:, dynamic_sites:, by_file:)
      @file_rel = file_rel
      @current_dir = current_dir
      @is_view = is_view
      @all_partials = all_partials
      @strict_locals = strict_locals
      @stats = stats
      @partials_map = partials_map
      @dynamic_sites = dynamic_sites
      @by_file = by_file
      super()
    end

    def visit_call_node(node)
      handle_render(node) if node.name == :render && receiver_ok?(node.receiver)
      super
    end

    private

    def receiver_ok?(recv)
      return true if recv.nil? || recv.is_a?(Prism::SelfNode)
      return true if recv.is_a?(Prism::CallNode) && recv.receiver.nil? && recv.name == :view_context
      false
    end

    def record_resolved(partial, keys, line, kind)
      sorted = keys.map(&:to_s).uniq.sort
      strict = @strict_locals.include?(partial)
      @stats[:resolved_sites] += 1
      @stats[:strict_partial_sites] += 1 if strict
      @partials_map[partial] << sorted unless strict
      @by_file[@file_rel] << {
        line: line,
        kind: kind,
        partial: partial,
        locals: sorted,
        strict: strict
      }
    end

    def record_dynamic(reason, line, snippet)
      @stats[:dynamic_sites] += 1
      @stats[:dynamic_reasons][reason] += 1
      entry = {
        file: @file_rel,
        line: line,
        reason: reason,
        src: snippet[0, 140]
      }
      @dynamic_sites << entry
      @by_file[@file_rel] << {
        line: line,
        kind: "dynamic",
        reason: reason,
        src: snippet[0, 140]
      }
    end

    def resolve_object_or_collection(arg_node)
      raw = case arg_node
            when Prism::InstanceVariableReadNode
              arg_node.name.to_s.sub(/\A@/, "")
            when Prism::LocalVariableReadNode
              arg_node.name.to_s
            when Prism::CallNode
              arg_node.name.to_s if arg_node.arguments.nil?
            else
              nil
            end
      return nil if raw.nil? || raw.empty?

      sing = IbisLocalsExtractor.simple_singular(raw)
      candidates = []
      candidates << "#{raw}/#{sing}"
      candidates << "#{sing}/#{sing}" if sing != raw
      candidates << "#{@current_dir}/#{sing}" unless @current_dir.empty?
      candidates << "#{@current_dir}/#{raw}" if !@current_dir.empty? && sing != raw
      candidates.uniq!

      matches = candidates.select { |c| @all_partials.include?(c) }
      if matches.size == 1
        is_coll = (raw != sing) || raw.end_with?("s")
        [matches.first, sing, is_coll]
      else
        nil
      end
    end

    def handle_render(node)
      args = node.arguments&.arguments || []
      return if args.empty?

      line = node.location.start_line
      snippet = node.slice.gsub(/\s+/, " ").strip

      first = args[0]
      kw_hash = nil
      if first.is_a?(Prism::KeywordHashNode) || first.is_a?(Prism::HashNode)
        kw_hash = first
        first = nil
      elsif args.size >= 2 && (args[-1].is_a?(Prism::KeywordHashNode) || args[-1].is_a?(Prism::HashNode))
        kw_hash = args[-1]
      end

      opts = {}
      has_splat = false
      if kw_hash
        kw_hash.elements.each do |el|
          case el
          when Prism::AssocNode
            k = IbisLocalsExtractor.literal_str(el.key)
            if k.nil?
              has_splat = true
            else
              opts[k] = el.value
            end
          when Prism::AssocSplatNode
            has_splat = true
          end
        end
      end

      if first.nil? && !opts.key?("partial") && !opts.key?("layout")
        if !@is_view && (opts.keys & NON_PARTIAL_CONTROLLER_KEYS.to_a).any?
          @stats[:ignored_non_partial] += 1
          return
        end
      end
      if !@is_view && first.is_a?(Prism::SymbolNode) && !opts.key?("partial") && !opts.key?("layout")
        @stats[:ignored_non_partial] += 1
        return
      end
      if first.is_a?(Prism::HashNode) && opts.empty? && !has_splat
        @stats[:ignored_non_partial] += 1
        return
      end

      @stats[:total_render_sites] += 1

      if opts.key?("partial")
        if has_splat
          record_dynamic("splat (**) in render options", line, snippet)
          return
        end
        p_raw = IbisLocalsExtractor.literal_str(opts["partial"])
        if p_raw.nil?
          record_dynamic("computed partial name", line, snippet)
          return
        end
        partial = IbisLocalsExtractor.normalize_partial_path(p_raw, current_dir: @current_dir, is_view: @is_view)
        if partial.nil?
          record_dynamic("helper/controller relative partial name", line, snippet)
          return
        end

        keys = []
        if opts.key?("locals")
          st, val = IbisLocalsExtractor.extract_hash_keys(opts["locals"])
          if st != :ok
            record_dynamic(val, line, snippet)
            return
          end
          keys.concat(val)
        end

        as_name = partial.split("/").last
        if opts.key?("as")
          a = IbisLocalsExtractor.literal_str(opts["as"])
          if a.nil?
            record_dynamic("non-literal :as option", line, snippet)
            return
          end
          as_name = a
        end

        if opts.key?("collection")
          keys << as_name << "#{as_name}_counter" << "#{as_name}_iteration"
          record_resolved(partial, keys, line, "collection")
        elsif opts.key?("object")
          keys << as_name
          record_resolved(partial, keys, line, "object")
        else
          record_resolved(partial, keys, line, "partial")
        end

        if opts.key?("spacer_template")
          sp_raw = IbisLocalsExtractor.literal_str(opts["spacer_template"])
          if sp_raw
            sp = IbisLocalsExtractor.normalize_partial_path(sp_raw, current_dir: @current_dir, is_view: @is_view)
            record_resolved(sp, keys, line, "spacer_template") if sp
          else
            record_dynamic("computed spacer_template", line, snippet)
          end
        end

        if opts.key?("layout")
          l_raw = IbisLocalsExtractor.literal_str(opts["layout"])
          if l_raw
            lp = IbisLocalsExtractor.normalize_partial_path(l_raw, current_dir: @current_dir, is_view: @is_view)
            record_resolved(lp, keys, line, "layout") if lp
          elsif !opts["layout"].is_a?(Prism::FalseNode)
            record_dynamic("computed layout name", line, snippet)
          end
        end
        return
      end

      if opts.key?("layout") && first.nil?
        if has_splat
          record_dynamic("splat (**) in render layout", line, snippet)
          return
        end
        l_raw = IbisLocalsExtractor.literal_str(opts["layout"])
        if l_raw.nil?
          record_dynamic("computed layout name", line, snippet)
          return
        end
        lp = IbisLocalsExtractor.normalize_partial_path(l_raw, current_dir: @current_dir, is_view: @is_view)
        if lp.nil?
          record_dynamic("helper/controller relative layout name", line, snippet)
          return
        end
        keys = []
        if opts.key?("locals")
          st, val = IbisLocalsExtractor.extract_hash_keys(opts["locals"])
          if st != :ok
            record_dynamic(val, line, snippet)
            return
          end
          keys.concat(val)
        else
          opts.each_key { |k| keys << k unless RESERVED_RENDER_OPTIONS.include?(k) }
        end
        record_resolved(lp, keys, line, "layout")
        return
      end

      if first.is_a?(Prism::StringNode)
        partial = IbisLocalsExtractor.normalize_partial_path(first.unescaped, current_dir: @current_dir, is_view: @is_view)
        if partial.nil?
          record_dynamic("helper/controller relative partial name", line, snippet)
          return
        end
        if has_splat
          record_dynamic("splat (**) in implicit locals", line, snippet)
          return
        end
        record_resolved(partial, opts.keys, line, "shorthand")
        return
      end

      unless first.nil?
        resolved = resolve_object_or_collection(first)
        if resolved
          partial, var_name, is_coll = resolved
          if has_splat
            record_dynamic("splat (**) in object/collection render", line, snippet)
            return
          end
          as_name = var_name
          if opts.key?("as")
            a = IbisLocalsExtractor.literal_str(opts["as"])
            if a.nil?
              record_dynamic("non-literal :as option", line, snippet)
              return
            end
            as_name = a
          end
          keys = []
          if opts.key?("locals")
            st, val = IbisLocalsExtractor.extract_hash_keys(opts["locals"])
            if st != :ok
              record_dynamic(val, line, snippet)
              return
            end
            keys.concat(val)
          else
            opts.each_key { |k| keys << k unless RESERVED_RENDER_OPTIONS.include?(k) }
          end
          if is_coll
            keys << as_name << "#{as_name}_counter" << "#{as_name}_iteration"
            record_resolved(partial, keys, line, "collection_inferred")
          else
            keys << as_name
            record_resolved(partial, keys, line, "object_inferred")
          end
          return
        end
      end

      record_dynamic("computed/object render", line, snippet)
    end
  end
end
