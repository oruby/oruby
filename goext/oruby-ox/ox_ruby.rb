module Ox
  @default_options = {
    encoding: nil,
    indent: 2,
    with_xml: false,
    with_dtd: false,
    mode: :generic,
    symbolize_keys: true,
  }

  def self.default_options
    @default_options
  end

  def self.default_options=(opts)
    @default_options = @default_options.merge(opts)
  end

  class Node
    attr_accessor :value

    def initialize(value)
      @value = value
    end

    def ==(other)
      other.is_a?(self.class) && @value == other.value
    end
  end

  class Comment < Node; end
  class CData < Node; end
  class DocType < Node; end

  class Element < Node
    attr_reader :nodes, :attributes

    def initialize(name)
      super(name.to_s)
      @nodes = []
      @attributes = {}
    end

    def name
      @value
    end
    alias value name

    def name=(n)
      @value = n.to_s
    end

    def <<(node)
      @nodes << node
      self
    end

    def [](attr)
      @attributes[attr.to_sym] || @attributes[attr.to_s]
    end

    def []=(attr, val)
      @attributes[attr.to_sym] = val.to_s
    end

    def text
      @nodes.find { |n| n.is_a?(String) }
    end

    def each(&block)
      @nodes.each(&block)
    end

    def locate(path)
      parts = path.to_s.split("/")
      cur = [self]
      parts.each do |part|
        next if part.empty?
        if part.start_with?("@")
          key = part[1..-1].to_sym
          cur = cur.map { |n| n.is_a?(Element) ? n[key] : nil }.compact
        elsif part == "*"
          cur = cur.flat_map { |n| n.is_a?(Element) ? n.nodes.select { |c| c.is_a?(Element) } : [] }
        elsif part == "^Text"
          cur = cur.flat_map { |n| n.is_a?(Element) ? n.nodes.select { |c| c.is_a?(String) } : [] }
        else
          cur = cur.flat_map { |n| n.is_a?(Element) ? n.nodes.select { |c| c.is_a?(Element) && c.name == part } : [] }
        end
      end
      cur
    end

    def ==(other)
      other.is_a?(Element) && @value == other.value && @attributes == other.attributes && @nodes == other.nodes
    end
  end

  class Instruct < Element; end

  class Document < Element
    def initialize(prolog = {})
      super("")
      @attributes = prolog.is_a?(Hash) ? prolog.dup : {}
    end

    def root
      @nodes.find { |n| n.is_a?(Element) && !n.is_a?(Instruct) }
    end
  end

  class Sax
    def start_element(name); end
    def end_element(name); end
    def attr(name, value); end
    def attrs_done; end
    def text(value); end
    def comment(value); end
    def instruct(target); end
    def error(message, line, column); end
  end

  def self.parse(xml)
    doc = __parse(xml.to_s)
    doc.nodes.length == 1 && doc.root ? doc.root : doc
  end

  def self.load(xml, options = {})
    opts = @default_options.merge(options || {})
    mode = opts[:mode] || :generic
    doc = __parse(xml.to_s)
    case mode
    when :hash, :hash_no_attrs
      root = doc.root
      return nil unless root
      sym = opts.key?(:symbolize_keys) ? opts[:symbolize_keys] : true
      k = sym ? root.name.to_sym : root.name
      { k => __elem_to_hash(root, mode == :hash, sym) }
    else
      doc.nodes.length == 1 && doc.root ? doc.root : doc
    end
  end

  def self.sax_parse(handler, io_or_str, _options = {})
    src = io_or_str.respond_to?(:read) ? io_or_str.read : io_or_str.to_s
    __sax_parse(handler, src)
  end

  def self.dump(obj, options = {})
    opts = @default_options.merge(options || {})
    indent = opts[:indent].nil? ? 2 : opts[:indent].to_i
    out = +""
    if opts[:with_xml]
      enc = opts[:encoding] ? %( encoding="#{opts[:encoding]}") : ""
      out << %(<?xml version="1.0"#{enc}?>)
      out << "\n" if indent >= 0
    end
    out << __dump_node(obj, indent, 0)
    out
  end

  class << self
    private

    def __elem_to_hash(el, with_attrs, sym)
      children = el.nodes.select { |n| n.is_a?(Element) }
      texts = el.nodes.select { |n| n.is_a?(String) }
      if children.empty? && (!with_attrs || el.attributes.empty?)
        return texts.empty? ? nil : texts.join
      end
      h = {}
      if with_attrs
        el.attributes.each do |ak, av|
          h[sym ? ak.to_sym : ak.to_s] = av
        end
      end
      children.each do |c|
        ck = sym ? c.name.to_sym : c.name
        cv = __elem_to_hash(c, with_attrs, sym)
        if h.key?(ck)
          h[ck] = [h[ck]] unless h[ck].is_a?(Array)
          h[ck] << cv
        else
          h[ck] = cv
        end
      end
      if !texts.empty? && !children.empty?
        h[sym ? :_text : "_text"] = texts.join
      end
      h
    end

    def __dump_node(obj, indent, depth)
      pad = indent > 0 ? (" " * (indent * depth)) : ""
      nl = indent >= 0 ? "\n" : ""
      case obj
      when Document
        obj.nodes.map { |n| __dump_node(n, indent, depth) }.join
      when Instruct
        attrs = obj.attributes.map { |k, v| %( #{k}="#{__escape(v.to_s)}") }.join
        "#{pad}<?#{obj.name}#{attrs}?>#{nl}"
      when Comment
        "#{pad}<!--#{obj.value}-->#{nl}"
      when CData
        "#{pad}<![CDATA[#{obj.value}]]>#{nl}"
      when DocType
        "#{pad}<!DOCTYPE #{obj.value}>#{nl}"
      when Element
        attrs = obj.attributes.map { |k, v| %( #{k}="#{__escape(v.to_s)}") }.join
        if obj.nodes.empty?
          "#{pad}<#{obj.name}#{attrs}/>#{nl}"
        elsif obj.nodes.length == 1 && obj.nodes[0].is_a?(String)
          "#{pad}<#{obj.name}#{attrs}>#{__escape(obj.nodes[0])}</#{obj.name}>#{nl}"
        else
          inner = obj.nodes.map do |n|
            n.is_a?(String) ? "#{indent > 0 ? ' ' * (indent * (depth + 1)) : ''}#{__escape(n)}#{nl}" : __dump_node(n, indent, depth + 1)
          end.join
          "#{pad}<#{obj.name}#{attrs}>#{nl}#{inner}#{pad}</#{obj.name}>#{nl}"
        end
      when Hash
        obj.map do |k, v|
          el = Element.new(k.to_s)
          if v.is_a?(Hash) || v.is_a?(Element)
            el << v
          elsif !v.nil?
            el << v.to_s
          end
          __dump_node(el, indent, depth)
        end.join
      else
        __escape(obj.to_s)
      end
    end
  end
end
