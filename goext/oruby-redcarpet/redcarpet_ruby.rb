module Redcarpet
  module Render
    class Base
      attr_reader :options

      def initialize(options = {})
        @options = options || {}
      end

      def __mode
        "html"
      end
    end

    class HTML < Base
    end

    class XHTML < HTML
      def initialize(options = {})
        super({ xhtml: true }.merge(options || {}))
      end

      def __mode
        "xhtml"
      end
    end

    class Safe < HTML
      def initialize(options = {})
        super({ filter_html: true, no_styles: true, safe_links_only: true }.merge(options || {}))
      end
    end

    class SmartyHTML < HTML
      def __mode
        "smarty"
      end
    end

    class HTML_TOC < Base
      def __mode
        "toc"
      end
    end

    class StripDown < Base
      def __mode
        "strip"
      end
    end
  end

  class Markdown
    attr_reader :renderer, :extensions

    def initialize(renderer, extensions = {})
      @renderer = renderer.is_a?(Class) ? renderer.new : renderer
      @extensions = extensions || {}
    end

    def render(text)
      src = text.to_s
      src = @renderer.preprocess(src) if @renderer.respond_to?(:preprocess)
      opts = @renderer.respond_to?(:options) ? @renderer.options : {}
      mode = @renderer.respond_to?(:__mode) ? @renderer.__mode : "html"
      out = Redcarpet.__render(src, opts, @extensions, mode)
      out = @renderer.postprocess(out) if @renderer.respond_to?(:postprocess)
      out
    end
  end
end
