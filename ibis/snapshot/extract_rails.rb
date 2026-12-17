# frozen_string_literal: true
# Boot-time Rails semantic snapshot extractor for Ibis.
# Usage: bundle exec rails runner extract_rails.rb [output_path]

require "json"

Rails.application.eager_load!

def flatten_i18n(hash, prefix = nil, out = {})
  return out unless hash.is_a?(Hash)
  hash.each do |k, v|
    key = prefix ? "#{prefix}.#{k}" : k.to_s
    if v.is_a?(Hash)
      flatten_i18n(v, key, out)
    elsif v.is_a?(String) || v.is_a?(Symbol) || v.is_a?(Numeric)
      out[key] = v.to_s
    end
  end
  out
end

# Ensure I18n backend is initialized
I18n.backend.send(:init_translations) if I18n.backend.respond_to?(:init_translations, true) && !I18n.backend.initialized?

i18n_map = {}
if I18n.backend.respond_to?(:translations, true)
  raw = I18n.backend.send(:translations)
  raw.each do |locale, table|
    i18n_map[locale.to_s] = flatten_i18n(table)
  end
end

models = ActiveRecord::Base.descendants
  .reject { |m| m.abstract_class? }
  .sort_by(&:name)
  .filter_map do |m|
    next unless m.table_exists?
    cols = m.columns.map do |c|
      {
        name: c.name,
        sql_type: c.sql_type.to_s,
        type: c.type.to_s,
        nullable: c.null,
        default: c.default.nil? ? nil : c.default.to_s
      }.compact
    end
    assocs = m.reflect_on_all_associations.map do |a|
      {
        macro: a.macro.to_s,
        name: a.name.to_s,
        class_name: (a.options[:polymorphic] ? "" : a.klass.name rescue a.class_name.to_s),
        foreign_key: (a.foreign_key.to_s rescue ""),
        polymorphic: !!a.options[:polymorphic]
      }
    end
    {
      name: m.name,
      table_name: m.table_name,
      primary_key: m.primary_key.to_s,
      columns: cols,
      associations: assocs
    }
  rescue StandardError
    nil
  end

routes = Rails.application.routes.routes.filter_map do |r|
  reqs = r.requirements
  ctrl = reqs[:controller].to_s
  act = reqs[:action].to_s
  next if ctrl.empty? || act.empty?
  verb = r.verb.to_s
  verb = "ANY" if verb.empty?
  {
    name: r.name.to_s,
    verb: verb,
    pattern: r.path.spec.to_s.sub(/\(\.:format\)\z/, ""),
    controller: ctrl,
    action: act,
    required_parts: r.required_parts.map(&:to_s),
    defaults: r.defaults.transform_keys(&:to_s).transform_values(&:to_s)
  }
end

views_root = Rails.root.join("app/views")
views = Dir.glob(views_root.join("**/*.html.erb")).sort.map do |abs|
  rel = Pathname.new(abs).relative_path_from(views_root).to_s
  src = File.read(abs, encoding: "UTF-8")
  partials = src.scan(/render\s*(?:\(\s*)?(?:partial:\s*)?["']([^"']+)["']/).flatten.uniq
  {
    path: rel,
    source: src,
    partials: partials
  }
end

allowed_hosts = Array(Rails.application.config.hosts).select { |h| h.is_a?(String) }
session_key = Rails.application.config.session_options[:key].to_s
app_module = Rails.application.class.module_parent_name.to_s

# Render static view helpers using ApplicationController.helpers
helpers = ApplicationController.helpers
app_name = (helpers.respond_to?(:app_name) ? helpers.app_name.to_s : app_module)
default_brand = (defined?(Branding) && Branding.respond_to?(:find_by_host) && allowed_hosts.first ? Branding.find_by_host(allowed_hosts.first) : nil)
default_brand ||= (defined?(Branding) && Branding.respond_to?(:default_branding) ? Branding.default_branding : nil)
brand_name = (default_brand&.organization&.name || default_brand&.name || app_module).to_s
brand_logo_svg = (helpers.respond_to?(:brand_logo_tag) ? helpers.brand_logo_tag(css_class: "h-8 w-auto text-primary", alt: "#{app_name} logo").to_s : "")
theme_day = (helpers.respond_to?(:brand_theme_day) ? helpers.brand_theme_day.to_s : "light")
theme_night = (helpers.respond_to?(:brand_theme_night) ? helpers.brand_theme_night.to_s : "dark")
support_email = (helpers.respond_to?(:brand_support_email) ? helpers.brand_support_email.to_s : "")
roadmap_url = (helpers.respond_to?(:brand_roadmap_url) ? helpers.brand_roadmap_url.to_s : "")
paddle_enabled = (defined?(Payments::PaddleService) && Payments::PaddleService.respond_to?(:enabled?) ? !!Payments::PaddleService.enabled? : false)

vite_client = (helpers.respond_to?(:vite_client_tag) ? helpers.vite_client_tag.to_s : "")
vite_css = (helpers.respond_to?(:vite_stylesheet_tag) ? helpers.vite_stylesheet_tag("application", data: { "turbo-track": "reload" }).to_s : "")
vite_js = (helpers.respond_to?(:vite_javascript_tag) ? helpers.vite_javascript_tag("application").to_s : "")
missing_avatar = (helpers.respond_to?(:asset_path) ? helpers.asset_path("missing.svg").to_s : "/assets/missing.svg")

snapshot = {
  version: 1,
  app: {
    name: app_name,
    module_name: app_module,
    default_locale: I18n.default_locale.to_s,
    time_zone: Time.zone.name.to_s,
    brand_name: brand_name,
    brand_logo_svg: brand_logo_svg,
    brand_theme_day: theme_day,
    brand_theme_night: theme_night,
    brand_support_email: support_email,
    brand_roadmap_url: roadmap_url,
    paddle_enabled: paddle_enabled
  },
  security: {
    allowed_hosts: allowed_hosts,
    session_cookie_name: session_key,
    signed_cookie_salt: "signed cookie",
    encrypted_cookie_salt: "authenticated encrypted cookie",
    key_iterations: 1000,
    csrf_meta_name: "authenticity_token",
    default_security_headers: true
  },
  models: models,
  routes: routes,
  i18n: i18n_map,
  views: views,
  assets: {
    vite_client_tag: vite_client,
    vite_stylesheet_tag: vite_css,
    vite_javascript_tag: vite_js,
    missing_avatar_asset: missing_avatar
  }
}

out_path = ARGV[0]
json = JSON.pretty_generate(snapshot)
if out_path && !out_path.empty?
  File.write(out_path, json)
else
  puts json
end
