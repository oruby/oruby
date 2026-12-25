package pure

import (
	"strings"
	"testing"
)

// miniI18n is the part of i18n 1.15 and Rails 8.1's translation helpers that
// i18n_fast.go stands in for, as they write it; matching goes without Regexp,
// which pure's core does not have.
const miniI18n = `
class Object; def present? = !blank?; def blank? = respond_to?(:empty?) ? empty? : !self; end
class String; def html_safe? = false; def html_safe = ActiveSupport::SafeBuffer.new(self); end
class Integer; def html_safe? = true; end
module ActiveSupport
  class SafeBuffer < String
    def initialize(s = "") = (super(s.to_s); @html_unsafe = nil)
    def html_safe? = @html_unsafe.nil?
    def to_s = self
  end
end
module Concurrent; class Hash < ::Hash; end; end
module I18n
  VERSION = "1.15.2"
  EMPTY_HASH = {}.freeze
  RESERVED = %i[cascade deep_interpolation skip_interpolation default exception_handler fallback fallback_in_progress
    fallback_original_locale format object raise resolve scope separator throw]
  class InvalidLocale < StandardError; end
  class MissingTranslation
    attr_reader :locale, :key
    def initialize(l, k, o) = (@locale, @key = l, k)
  end
  class Config
    @@enforce_available_locales = true
    @@default_separator = "."
    @@available_locales = nil
    def initialize = @owner = Fiber.current
    def owned_by?(f) = @owner == f
    def initialize_copy(o) = @owner = Fiber.current
    def locale = defined?(@locale) && @locale != nil ? @locale : default_locale
    def locale=(l); I18n.enforce_available_locales!(l); @locale = l && l.to_sym; end
    def backend = @@backend ||= Backend::Simple.new
    def backend=(b); @@backend = b; end
    def default_locale = @@default_locale ||= :en
    def default_locale=(l); @@default_locale = l; end
    def available_locales = @@available_locales || backend.available_locales
    def available_locales_set = @@available_locales_set ||= available_locales.inject(Set.new) { |s, l| s << l.to_s << l.to_sym }
    def available_locales=(l); @@available_locales = l; @@available_locales_set = nil; end
    def enforce_available_locales = @@enforce_available_locales
    def enforce_available_locales=(v); @@enforce_available_locales = v; end
    def default_separator = @@default_separator
    def default_separator=(s); @@default_separator = s; end
  end
  module Base
    def config
      current = Fiber[:i18n_config] || self.config = I18n::Config.new
      if current.respond_to?(:owned_by?) && !current.owned_by?(Fiber.current)
        current = current.dup
        Fiber[:i18n_config] = current
      end
      current
    end
    def config=(v); Fiber[:i18n_config] = v; end
    def locale = config.locale
    def locale=(l); config.locale = l; end
    def translate(key = nil, throw: false, raise: false, locale: nil, **options)
      locale ||= config.locale
      enforce_available_locales!(locale)
      translate_key(key, throw, raise, locale, config.backend, options)
    end
    alias :t :translate
    def normalize_keys(locale, key, scope, separator = nil)
      separator ||= config.default_separator
      [*normalize_key(locale, separator), *normalize_key(scope, separator), *normalize_key(key, separator)]
    end
    def locale_available?(l) = config.available_locales_set.include?(l)
    def enforce_available_locales!(l)
      raise I18n::InvalidLocale, l.to_s if l != false && config.enforce_available_locales && !locale_available?(l)
    end
    private
    def translate_key(key, throw, raise, locale, backend, options)
      result = catch(:exception) { backend.translate(locale, key, options) }
      if result.is_a?(MissingTranslation)
        return "raised #{key}" if raise
        throw(:exception, result) if throw
        "Translation missing: #{locale}.#{key}"
      else
        result
      end
    end
    def normalize_key(key, sep)
      return key.flat_map { |k| normalize_key(k, sep) } if key.is_a?(Array)
      keys = key.to_s.split(sep); keys.delete("")
      keys.map { |k| k == "true" ? true : k == "false" ? false : k.to_i.to_s == k ? k.to_i : k.to_sym }
    end
  end
  extend Base
  class << self
    def fallbacks = Fiber[:i18n_fallbacks] || (@@fallbacks ||= I18n::Locale::Fallbacks.new)
    def fallbacks=(f); @@fallbacks = f; Fiber[:i18n_fallbacks] = f; end
  end
  @@fallbacks = nil
  module Locale
    class Fallbacks < Hash
      def initialize(*d) = (super(); @defaults = d)
      def [](l) = (l = l.to_sym; super || store(l, [l, *@defaults].uniq))
    end
  end
  module Backend
    module Base
      def translate(locale, key, options = EMPTY_HASH)
        return nil if key.nil? && !options.key?(:default)
        entry = lookup(locale, key, options[:scope], options) unless key.nil?
        if entry.nil? && options.key?(:default)
          entry = default(locale, key, options[:default], options)
        else
          entry = resolve_entry(locale, key, entry, options)
        end
        count = options[:count]
        if entry.nil? && (subtrees? || !count)
          if (options.key?(:default) && !options[:default].nil?) || !options.key?(:default)
            throw(:exception, I18n::MissingTranslation.new(locale, key, options))
          end
        end
        entry = entry.dup if entry.is_a?(String)
        entry = entry[count == 1 ? :one : :other] if count && entry.is_a?(Hash)
        values = options.reject { |k, _| RESERVED.include?(k) }
        if !options[:skip_interpolation] && !values.empty?
          values.each { |k, v| entry = entry.split("%{#{k}}", -1).join(v.to_s) } if entry.is_a?(String)
        elsif entry.is_a?(String) && entry.include?("%{scope}")
          raise "reserved"
        end
        entry
      end
      protected
      def subtrees? = true
      def default(locale, object, subject, options = EMPTY_HASH)
        options = options.reject { |k, _| k == :default }
        case subject
        when Array
          subject.each { |item| r = resolve(locale, object, item, options); return r unless r.nil? } and nil
        else resolve(locale, object, subject, options)
        end
      end
      def resolve(locale, object, subject, options = EMPTY_HASH)
        result = catch(:exception) do
          case subject
          when Symbol then I18n.translate(subject, **options.merge(locale: locale, throw: true, skip_interpolation: true))
          when Proc then subject.call(object, **options)
          else subject
          end
        end
        result unless result.is_a?(MissingTranslation)
      end
      alias_method :resolve_entry, :resolve
    end
    class Simple
      module Implementation
        include Base
        def initialized? = @initialized ||= false
        def store(l, d); @initialized = true; (translations[l] ||= Concurrent::Hash.new).merge!(d); end
        def available_locales = translations.keys
        def translations = @translations ||= Concurrent::Hash.new
        protected
        def lookup(locale, key, scope = [], options = EMPTY_HASH)
          keys = I18n.normalize_keys(locale, key, scope, options[:separator])
          keys.inject(translations) do |result, k|
            return nil unless result.is_a?(Hash)
            unless result.has_key?(k)
              k = k.to_s.to_sym
              return nil unless result.has_key?(k)
            end
            result = result[k]
            result = resolve_entry(locale, k, result, options.merge(scope: nil)) if result.is_a?(Symbol)
            result
          end
        end
      end
      include Implementation
    end
    module Fallbacks
      def translate(locale, key, options = EMPTY_HASH)
        return super unless options.fetch(:fallback, true)
        return super if options[:fallback_in_progress]
        default = extract_non_symbol_default!(options) if options[:default]
        fallback_options = options.merge(fallback_in_progress: true, fallback_original_locale: locale)
        I18n.fallbacks[locale].each do |fallback|
          catch(:exception) do
            result = super(fallback, key, fallback_options)
            return result unless result.nil?
          end
        end
        return if options.key?(:default) && options[:default].nil?
        return super(locale, nil, options.merge(default: default)) if default
        throw(:exception, I18n::MissingTranslation.new(locale, key, options))
      end
      def extract_non_symbol_default!(options)
        defaults = [options[:default]].flatten
        first = defaults.detect { |d| !d.is_a?(Symbol) }
        options[:default] = defaults[0, defaults.index(first)] if first
        first
      end
    end
  end
end
module ActiveSupport
  module HtmlSafeTranslation
    extend self
    def translate(key, **options)
      if html_safe_translation_key?(key)
        r = I18n.translate(key, **options)
        r.respond_to?(:html_safe) ? r.html_safe : r
      else
        I18n.translate(key, **options)
      end
    end
    def html_safe_translation_key?(key)
      k = key.to_s
      k.end_with?("html") && (k.size == 4 || !(("a".."z") === k[-5] || ("A".."Z") === k[-5] || ("0".."9") === k[-5]))
    end
  end
end
module ActionView
  module VERSION; MAJOR = 8; MINOR = 1; end
  class I18nProxy < ::I18n::Config
    attr_reader :original_config
    def initialize(o) = @original_config = o
    def locale = @original_config.locale
    def locale=(l); @original_config.locale = l; end
  end
  module Helpers
    module TranslationHelper
      singleton_class.attr_accessor :raise_on_missing_translations
      MISSING_TRANSLATION = -(2**60)
      NO_DEFAULT = [].freeze
      def translate(key, **options)
        return key.map { |k| translate(k, **options) } if key.is_a?(Array)
        key = key&.to_s unless key.is_a?(Symbol)
        alternatives = if options.key?(:default)
          options[:default].is_a?(Array) ? options.delete(:default).compact : [options.delete(:default)]
        end
        options[:raise] = true if options[:raise].nil? && TranslationHelper.raise_on_missing_translations
        default = MISSING_TRANSLATION
        translation = while key || alternatives.present?
          default = NO_DEFAULT if alternatives.blank? && !options[:raise].nil?
          key = scope_key_by_partial(key)
          translated = ActiveSupport::HtmlSafeTranslation.translate(key, **options, default: default)
          break translated unless translated == MISSING_TRANSLATION
          if alternatives.present? && !alternatives.first.is_a?(Symbol)
            break alternatives.first && I18n.translate(nil, **options, default: alternatives)
          end
          first_key ||= key
          key = alternatives&.shift
        end
        if key.nil? && !first_key.nil?
          translation = missing_translation(first_key, options)
          key = first_key
        end
        block_given? ? yield(translation, key) : translation
      end
      alias :t :translate
      private
      def missing_translation(key, options)
        locale = options[:locale] || I18n.locale
        $handler.call(locale, key, options)
        title = +"translation missing: #{I18n.normalize_keys(locale, key, options[:scope]).join(".")}"
        options.each { |n, v| title << ", #{n}: #{v}" }
        "<span title=\"#{title}\">#{key.class}</span>".html_safe
      end
      def scope_key_by_partial(key)
        return key unless key&.to_s&.start_with?(".")
        raise "Cannot use t(#{key.inspect})" unless @virtual_path
        "#{@virtual_path.split("/_").join(".").split("/").join(".")}#{key}"
      end
    end
  end
  class Base
    include Helpers::TranslationHelper
    def initialize(p) = @virtual_path = p
    def plain(k) = t(k)
    def long(k) = translate(k)
    def dflt(k, d) = t(k, default: d)
    def other(k, **o) = t(k, **o)
    def named(k) = t(k, name: "N", default: "hi %{name}")
    def blk(k) = t(k) { |x, kk| "#{x}/#{kk}" }
  end
end
def it(k) = I18n.t(k)
def itd(k, d) = I18n.t(k, default: d)
def itl(k) = I18n.translate(k)
def itld(k, d) = I18n.translate(k, default: d)
def show
  r = yield
  "#{r.class}:#{r.inspect}#{r.html_safe? if r.is_a?(String)}#{r.frozen? ? " frozen" : ""}"
rescue => e
  "#{e.class}:#{e.message}"
end
`

const translateParityRun = `
$missed = []
$handler = ->(l, k, o) { $missed << [l, k, k.class, o] }
PR = ->(*a, **o) { "called" }
def PR.inspect = "PR"
B = I18n::Config.new.backend
B.store(:en, { hello: "Hello", only_en: "EN", body_html: "<b>x</b>", html: "<i>", xhtml: "<u>", app_link: :hello,
  tree: { a: "A", "1": "one", 2 => "two", true: "yes" }, posts: { index: { title: "Posts" }, form: { save: "Save", note_html: "<p>" } },
  with: "a %{name}", reserved: "a %{scope}", pct: "100%", num: 5, list: ["a", "b"], pr: PR, empty: "",
  uni: "Ћао", frozen: "ice".freeze, no: false })
B.store(:sr, { hello: "Zdravo", tree: { a: "SR A" }, posts: { index: { title: "Objave" } } })
$out = []
KEYS = [:hello, "hello", :only_en, "only_en", :body_html, "body_html", :html, :xhtml, :app_link, :tree, "tree.a", :"tree.a", "tree.1", "tree.2",
  "tree.true", "tree..a", "tree.a.b", "tree.none", ".title", :".title", ".save", ".note_html", :with, :reserved, :pct, :num, :list, :pr, :empty, "",
  :uni, :frozen, :no, :missing, "missing.html", "missing_html", nil, [:hello, :pct], 7, "."]
V = [ActionView::Base.new("posts/index"), ActionView::Base.new("posts/_form"), ActionView::Base.new(nil)]
def round
  2.times do
    KEYS.each do |k|
      V.each do |v|
        $out << show { v.plain(k) } << show { v.long(k) }
        ["dflt", "", "has %{name}", :hello, nil, ["x"], [:nope, "y"]].each { |d| $out << show { v.dflt(k, d) } }
      end
      $out << show { it(k) } << show { itd(k, "dflt") } << show { itd(k, :hello) } << show { itd(k, "%{scope}") }
      $out << show { itl(k) } << show { itld(k, "dflt") } << show { itld(k, :hello) }
      $out << show { V[0].other(k, locale: :sr) } << show { V[0].named(k) } << show { V[0].blk(k) }
    end
  end
end
round
I18n.locale = :sr
round
I18n::Backend::Simple.include(I18n::Backend::Fallbacks)
I18n.fallbacks = I18n::Locale::Fallbacks.new(:en)
round
I18n.config = ActionView::I18nProxy.new(I18n::Config.new)
round
I18n.locale = "sr"
round
# missing in every locale: the handler hears of each, and may raise
class OwnMissing < ActionView::Base; private def missing_translation(k, o) = "own #{k}"; end
MISS = [:nowhere, "nowhere", "a.b.nowhere", ".nowhere", :".nowhere", "nowhere_html", "no.1.true", "no <b>&"]
3.times { [V[0], V[1], V[2], OwnMissing.new("posts/index")].each { |v| MISS.each { |k| $out << show { v.plain(k) } << show { v.long(k) } } } }
seen, $handler = $handler, ->(l, k, o) { raise "missing #{k}" }
3.times { MISS.each { |k| $out << show { V[0].plain(k) } } }
$handler = seen
B.store(:en, { nowhere: "Now here" }); $out << show { V[0].plain(:nowhere) }
B.translations[:en].delete(:nowhere); $out << show { V[0].plain(:nowhere) }
$out << $missed.size << $missed.inspect
# the text given out is the caller's own
s = V[0].plain(:hello); s << "!"; $out << s << V[0].plain(:hello)
s = V[0].plain(:body_html); s << "!"; $out << s << V[0].plain(:body_html)
s = V[0].plain(:only_en)
B.translations[:en][:only_en] << "+"; $out << s << V[0].plain(:only_en)
# translations change
B.store(:sr, { hello: "Novo", only_en: "SR" }); $out << V[0].plain(:hello) << V[0].plain(:only_en) << it(:hello)
d = "own"; r = V[0].dflt(:missing, d); r << "?"; $out << d << r << V[0].dflt(:missing, d)
# in another Fiber
$out << Fiber.new { [V[0].plain(:hello), I18n.locale, it(:only_en)] }.resume.inspect
# settings
c = I18n.config
c.available_locales = [:en]; $out << show { V[0].plain(:hello) } << show { it(:hello) }
c.enforce_available_locales = false; $out << show { V[0].plain(:hello) }
c.enforce_available_locales = true; c.available_locales = [:en, :sr]; $out << show { V[0].plain(:hello) }
c.default_separator = "|"; $out << show { V[0].plain("tree|a") } << show { V[0].plain("tree.a") }; c.default_separator = "."
$out << show { V[0].plain("tree.a") }
ActionView::Helpers::TranslationHelper.raise_on_missing_translations = true
$out << show { V[0].plain(:hello) } << show { V[0].plain(:missing) } << show { V[0].dflt(:missing, "d") }
ActionView::Helpers::TranslationHelper.raise_on_missing_translations = nil
# an app's own t, on top of translate and the other way round
class Own < ActionView::Base; def t(k, **o) = "own " + translate(k, **o).to_s; end
class Own2 < ActionView::Base; def translate(k, **o) = "own2 " + t(k, **o).to_s; end
class Own3 < ActionView::Base; def t(k, **o) = "own3 " + super; end
class Own4 < ActionView::Base; private def scope_key_by_partial(k) = k.to_s == ".title" ? "pct" : super; end
class Own5 < ActionView::Base; def t(k) = "own5 " + translate(k); end
3.times { [Own, Own2, Own3, Own4, Own5].each { |k| v = k.new("posts/index"); $out << show { v.plain(".title") } << show { v.long(".title") } << show { v.plain(:hello) } } }
# another backend, a module with its own lookup, patched methods
class Other < I18n::Backend::Simple; def translate(*a) = "other"; end
c.backend = Other.new; $out << show { V[0].plain(:hello) } << show { it(:hello) }; c.backend = B
module Casc; def lookup(l, k, *a) = super || "cascaded"; end
$out << show { V[0].plain(:hello) }
def B.translate(*a) = "singleton"
$out << show { V[0].plain(:hello) } << show { it(:hello) }
B.singleton_class.remove_method(:translate)
I18n::Backend::Simple.include(Casc)
$out << show { V[0].plain(:hello) } << show { V[0].plain(:nowhere) }
module ActiveSupport::HtmlSafeTranslation; def translate(k, **o) = "patched"; end
$out << show { V[0].plain(:hello) } << show { it(:hello) }
module I18n; module Base; def translate(*a, **o) = "patched i18n"; end; end
$out << show { it(:hello) } << show { I18n.translate(:hello) } << show { V[0].dflt(:hello, "x") }
`

// TestTranslateParity translates with the catalog off and on: keys, defaults
// and views of all sorts with and without fallbacks, then changed
// translations and settings, methods of the app's own and patched classes.
func TestTranslateParity(t *testing.T) {
	fast0, ruby0, differ0 := trCounts.fast.Load(), trCounts.ruby.Load(), trCounts.differ.Load()
	ruby, fast := runIdiomParity(t, miniI18n+translateParityRun+"$out.join(\"\\n\")\n")
	r, f := strings.Split(ruby, "\n"), strings.Split(fast, "\n")
	for i := range r {
		if i >= len(f) || r[i] != f[i] {
			t.Fatalf("catalog changes result %d:\nruby: %q\nfast: %q", i, r[i], f[min(i, len(f)-1)])
		}
	}
	for _, want := range []string{`String:"Hello"false`, `ActiveSupport::SafeBuffer:"<b>x</b>"true`, `String:"Save"false`, `String:"Objave"false`,
		`String:"dflt"false`, `Zdravo!`, `EN+`, `Novo`, `InvalidLocale`, `own Objave`, `own2 `, `own3 `, `own5 `, `String:"other"`, `singleton`, `cascaded`,
		`String:"patched"`, `patched i18n`, `Ћао`} {
		if !strings.Contains(ruby, want) {
			t.Errorf("no %s in the result", want)
		}
	}
	n := trCounts.fast.Load() - fast0
	t.Logf("%d results, %d by Go, %d by Ruby, %d keys differed", len(r), n, trCounts.ruby.Load()-ruby0, trCounts.differ.Load()-differ0)
	if n < 1000 {
		t.Errorf("only %d by Go", n)
	}
	// the check of new keys must have nothing to catch
	if d := trCounts.differ.Load() - differ0; d != 0 {
		t.Errorf("%d keys differed", d)
	}
}
