# t and I18n.t, by I18n and ActionView themselves.
require "rbconfig"
require "active_support"
require "active_support/core_ext"
require "action_view"
require "action_view/rendering"
require "i18n/backend/fallbacks"
I18n.available_locales = [:en, :sr]
I18n.backend.store_translations(:en, { hello: "Hello", only_en: "EN", body_html: "<b>x</b>", html: "<i>", xhtml: "<u>", app_link: :hello,
  tree: { a: "A", "1": "one", true: "yes" }, posts: { index: { title: "Posts" }, form: { save: "Save", note_html: "<p>%{name}</p>" } },
  with: "a %{name}", pct: "100%", num: 5, list: ["a", "b"], pr: ->(*, **) { "called" }, empty: "", uni: "Ћао", no: false,
  msgs: { one: "one msg", other: "%{count} msgs" } })
I18n.backend.store_translations(:sr, { hello: "Zdravo", tree: { a: "SR A" }, posts: { index: { title: "Objave" } } })
class View
  include ActionView::Helpers::TagHelper, ActionView::Helpers::TranslationHelper
  def initialize(path) = @virtual_path = path
  def plain(k) = t(k)
  def long(k) = translate(k)
  def dflt(k, d) = t(k, default: d)
  def with(k, **o) = t(k, **o)
end
def it(k) = I18n.t(k)
def itl(k) = I18n.translate(k)
def itd(k, d) = I18n.t(k, default: d)
def bang(k) = I18n.t!(k)
KEYS = [:hello, "hello", :only_en, :body_html, "body_html", :html, :xhtml, :app_link, :tree, "tree.a", :"tree.a", "tree.1", "tree.true", "tree..a",
  "tree.a.b", "tree.none", ".title", :".title", ".save", ".note_html", :with, :pct, :num, :list, :pr, :empty, "", :uni, :no, :msgs, :missing,
  "missing.html", "missing_html", nil, [:hello, :pct], "no <b>&"]
VIEWS = [View.new("posts/index"), View.new("posts/_form"), View.new(nil)]
def try(name)
  r = yield
  puts "#{name}: #{r.class} #{r.inspect} #{r.html_safe? if r.is_a?(String)} #{r.frozen?}"
rescue => e
  puts "#{name}: #{e.class}: #{e.message}"
end
def round(name)
  3.times do
    KEYS.each do |k|
      VIEWS.each_with_index do |v, i|
        n = "#{name} #{i} #{k.inspect}"
        try("#{n} t") { v.plain(k) }
        try("#{n} translate") { v.long(k) }
        ["dflt", "", "has %{name}", :hello, nil, ["x"], [:nope, "y"]].each { |d| try("#{n} default #{d.inspect}") { v.dflt(k, d) } }
        try("#{n} name") { v.with(k, name: "<N>") }
        try("#{n} count") { v.with(k, count: 2) }
        try("#{n} sr") { v.with(k, locale: :sr) }
      end
      try("#{name} #{k.inspect} I18n.t") { it(k) }
      try("#{name} #{k.inspect} I18n.translate") { itl(k) }
      try("#{name} #{k.inspect} I18n.t default") { itd(k, "dflt") }
      try("#{name} #{k.inspect} I18n.t!") { bang(k) }
    end
  end
end
round("en")
I18n.with_locale(:sr) { round("sr") }
I18n::Backend::Simple.include(I18n::Backend::Fallbacks)
I18n.fallbacks = [:en]
I18n.with_locale(:sr) { round("fallbacks") }
I18n.backend.store_translations(:sr, { hello: "Novo", only_en: "SR" })
I18n.with_locale(:sr) { round("changed") }
I18n.config = ActionView::I18nProxy.new(I18n.config, ActionView::LookupContext.new([]))
round("proxy")
ActionView::Helpers::TranslationHelper.raise_on_missing_translations = true
round("raise")
