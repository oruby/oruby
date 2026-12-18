# frozen_string_literal: true
# Boot-time Rails semantic snapshot extractor for Ibis.
# Usage: bundle exec rails runner extract_rails.rb [output_path]

require "json"
require "ibis/snapshot" if RUBY_ENGINE == "oruby"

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

skipped_models = []
models = ActiveRecord::Base.descendants
  .reject { |m| m.abstract_class? }
  .sort_by(&:name)
  .filter_map do |m|
    unless m.table_exists?
      skipped_models << { name: m.name, reason: "table unavailable" }
      next
    end
    cols = m.columns.map do |c|
      {
        name: c.name,
        sql_type: c.sql_type.to_s,
        type: c.type.to_s,
        value_type: m.type_for_attribute(c.name).class.name.to_s,
        nullable: c.null,
        has_default: !c.default.nil? || !c.default_function.nil?,
        default: c.default.nil? ? nil : c.default.to_s
      }.compact
    end
    m.define_attribute_methods
    native_read_issues = m.column_names.filter_map do |name|
      owner = m.instance_method(name).owner
      type = m.type_for_attribute(name)
      standard_reader = owner == m.send(:generated_attribute_methods) ||
        (name == m.primary_key && owner.name == "ActiveRecord::AttributeMethods::PrimaryKey")
      unless standard_reader && type.type == m.columns_hash[name].type &&
        type.class.name.to_s.match?(/\AActive(?:Record|Model)::/)
        "#{name}: #{owner.name} #{type.class.name} (#{type.type}/#{m.columns_hash[name].type})"
      end
    end
    assocs = m.reflect_on_all_associations.map do |a|
      {
        macro: a.macro.to_s,
        name: a.name.to_s,
        class_name: (a.options[:polymorphic] ? "" : a.klass.name rescue a.class_name.to_s),
        foreign_key: (a.foreign_key.to_s rescue ""),
        polymorphic: !!a.options[:polymorphic],
        scoped: !!(a.scope || a.options[:through] || a.options[:class_name] || a.options[:primary_key] ||
          m.instance_method(a.name).owner != m.send(:generated_association_methods))
      }
    end
    {
      name: m.name,
      table_name: m.table_name,
      adapter: m.connection_db_config.adapter,
      primary_key: m.primary_key.to_s,
      native_read: m.connection_db_config.name == "primary" && !m.default_scopes? &&
        !m.column_names.include?(m.inheritance_column) && m._find_callbacks.to_a.empty? &&
        m._initialize_callbacks.to_a.empty? && native_read_issues.empty? && [:find, :includes, :order].all? { |name|
          method = m.method(name)
          method.owner == ActiveRecord::Base.method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
        },
      native_read_issues: native_read_issues,
      native_form: [:errors, :persisted?, :new_record?, :to_key, :to_param].all? { |name|
        m.instance_method(name).owner == ActiveRecord::Base.instance_method(name).owner
      },
      native_new: m._initialize_callbacks.to_a.empty? && m.method(:new).owner == ActiveRecord::Base.method(:new).owner &&
        m.instance_method(:initialize).owner == ActiveRecord::Base.instance_method(:initialize).owner,
      native_relation_methods: [:where, :limit, :offset].select { |name|
        method = m.method(name)
        method.owner == ActiveRecord::Base.method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
      }.map(&:to_s),
      human_name: m.model_name.human,
      partial_path: m._to_partial_path,
      route_key: m.model_name.route_key,
      singular_key: m.model_name.singular_route_key,
      columns: cols,
      associations: assocs
    }
  rescue StandardError => e
    skipped_models << { name: m.name, reason: e.class.name.to_s }
    nil
  end

routes = Rails.application.routes.routes.map do |r|
  reqs = r.requirements
  ctrl = reqs[:controller].to_s
  act = reqs[:action].to_s
  verb = r.verb.to_s
  verb = "ANY" if verb.empty?
  {
    name: r.name.to_s,
    verb: verb,
    pattern: r.path.spec.to_s,
    controller: ctrl,
    action: act,
    required_parts: r.required_parts.map(&:to_s),
    defaults: r.defaults.transform_keys(&:to_s).transform_values(&:to_s),
    requirements: reqs.transform_keys(&:to_s).transform_values(&:to_s),
    constraints: r.constraints.transform_keys(&:to_s).transform_values(&:to_s),
    dynamic_constraint: r.app.respond_to?(:constraints) && !r.app.constraints.empty?,
    endpoint: r.app.class.name.to_s
  }
end

def capture_method(method)
  source, line = method.source_location
  info = { name: method.name.to_s, owner: method.owner.name.to_s,
           source: source, line: line }.compact
  if defined?(IbisSnapshot) && (body = IbisSnapshot.method_body(method))
    rite, closure = body
    info[:rite_base64] = [rite].pack("m0")
    info[:closure] = closure
  end
  info
end

# Resolve the controller and inherited callbacks that will actually run for the
# captured routes. Proc callbacks and conditions require further analysis.
controllers = routes.map { |r| r[:controller] }.reject(&:empty?).uniq.sort.filter_map do |path|
  controller = "#{path.camelize}Controller".safe_constantize
  next unless controller && controller.respond_to?(:action_methods)
  actions = routes.select { |r| r[:controller] == path }.map { |r| r[:action] }.uniq.sort
  callbacks = controller._process_action_callbacks.map do |callback|
    filter = callback.filter
    method = if filter.is_a?(Symbol) && (controller.method_defined?(filter) || controller.private_method_defined?(filter))
      controller.instance_method(filter)
    end
    ifs = callback.instance_variable_get(:@if)
    unlesses = callback.instance_variable_get(:@unless)
    action_filter = ->(condition) { condition.class.name == "AbstractController::Callbacks::ActionFilter" }
    source = method ? method.source_location&.first : (filter.source_location&.first if filter.respond_to?(:source_location))
    browser_policy = if source.to_s.end_with?("/action_controller/metal/allow_browser.rb") && filter.respond_to?(:binding)
      begin
        "modern" if filter.binding.local_variable_get(:versions) == :modern
      rescue StandardError
        nil
      end
    end
    {
      kind: callback.kind.to_s,
      filter: filter.is_a?(Symbol) ? filter.to_s : filter.class.name.to_s,
      conditional: ifs.present? || unlesses.present?,
      dynamic_condition: ifs.size > 1 || (ifs + unlesses).any? { |condition| !action_filter.call(condition) },
      only: ifs.select(&action_filter).flat_map { |condition| condition.instance_variable_get(:@actions).to_a },
      except: unlesses.select(&action_filter).flat_map { |condition| condition.instance_variable_get(:@actions).to_a },
      source: source,
      browser_policy: browser_policy,
      method: method && capture_method(method)
    }.compact
  end
  layout = controller._layout
  layout_name = if layout.is_a?(Proc) && layout.source_location&.first.to_s.include?("/turbo/frames/frame_request.rb")
    File.exist?(Rails.root.join("app/views/layouts/#{path}.html.erb")) ? path : "application"
  elsif layout.is_a?(String)
    layout
  end
  native_view = [:process_action, :render, :default_render, :params, :default_url_options].all? do |name|
    method = controller.instance_method(name)
    method.owner == ActionController::Base.instance_method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/(actionpack|activerecord)-[^/]+/})
  end
  native_view &&= [:link_to, :button_to, :form_with, :dom_id, :truncate, :pluralize, :turbo_stream_from,
    :csrf_meta_tags, :content_for, :t, :translate, :stylesheet_link_tag, :javascript_importmap_tags, :csp_meta_tag, :notice].all? do |name|
    if controller._helpers.method_defined?(name) || controller._helpers.private_method_defined?(name)
      controller._helpers.instance_method(name).source_location&.first.to_s.match?(%r{/gems/(actionview|actionpack|turbo-rails|importmap-rails|propshaft)-[^/]+/})
    else
      true
    end
  end
  {
    name: controller.name,
    path: path,
    layout: layout_name,
    native_view: native_view,
    actions: actions.select { |action| controller.action_methods.include?(action) }.map { |action| capture_method(controller.instance_method(action)) },
    callbacks: callbacks
  }
end

views_root = Rails.root.join("app/views")
views = Dir.glob([views_root.join("**/*.html.erb"), views_root.join("**/*.json.jbuilder")]).sort.map do |abs|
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

static_helpers = {}
if defined?(ApplicationController)
  [ 'stylesheet_link_tag :app, "data-turbo-track": "reload"', 'javascript_importmap_tags', 'csp_meta_tag' ].each do |expr|
    begin
      static_helpers[expr] = ApplicationController.renderer.render(inline: "<%= #{expr} %>", layout: false).to_s
    rescue StandardError
      # A request-dependent helper remains on the Ruby path.
    end
  end
end
session_options = Rails.application.config.session_options
native_session = Rails.application.config.session_store == ActionDispatch::Session::CookieStore &&
  session_options[:expire_after].nil? && session_options[:domain].nil? && !session_options[:secure] &&
  (session_options[:path].nil? || session_options[:path] == "/") &&
  !Rails.application.config.force_ssl && ActionController::Base.per_form_csrf_tokens &&
  Rails.application.config.active_support.key_generator_hash_digest_class == OpenSSL::Digest::SHA256
expected_headers = {
  "X-Frame-Options" => "SAMEORIGIN", "X-XSS-Protection" => "0", "X-Content-Type-Options" => "nosniff",
  "X-Permitted-Cross-Domain-Policies" => "none", "Referrer-Policy" => "strict-origin-when-cross-origin"
}

native_json = begin
  !!(defined?(Jbuilder) && Jbuilder.class_variable_get(:@@key_formatter).nil? &&
    !Jbuilder.class_variable_get(:@@ignore_nil) && !Jbuilder.class_variable_get(:@@deep_format_keys) &&
    ActiveSupport::JSON::Encoding.use_standard_json_time_format && ActiveSupport::JSON::Encoding.time_precision == 3 &&
    ActiveSupport::JSON::Encoding.escape_html_entities_in_json)
rescue StandardError
  false
end

snapshot = {
  version: 1,
  app: {
    name: app_module,
    module_name: app_module,
    default_locale: I18n.default_locale.to_s,
    native_json: native_json,
    json_escape_js_separators: !ActiveSupport::JSON::Encoding.respond_to?(:escape_js_separators_in_json) || ActiveSupport::JSON::Encoding.escape_js_separators_in_json,
    native_i18n: I18n.backend.class.name == "I18n::Backend::Simple" && I18n.locale == I18n.default_locale &&
      I18n.method(:translate).source_location&.first.to_s.match?(%r{/gems/i18n-[^/]+/}),
    time_zone: Time.zone.name.to_s,
    rails_version: Rails.version,
    environment: Rails.env.to_s
  },
  security: {
    allowed_hosts: allowed_hosts,
    session_cookie_name: session_key,
    signed_cookie_salt: "signed cookie",
    encrypted_cookie_salt: "authenticated encrypted cookie",
    key_iterations: 1000,
    csrf_meta_name: "authenticity_token",
    default_security_headers: Rails.application.config.action_dispatch.default_headers == expected_headers,
    native_session: native_session,
    turbo_default_signer: !!(defined?(Turbo) && Rails.application.config.turbo.signed_stream_verifier_key.nil?),
    host_patterns: Array(Rails.application.config.hosts).any? { |h| !h.is_a?(String) }
  },
  models: models,
  skipped_models: skipped_models,
  routes: routes,
  controllers: controllers,
  middleware: Rails.application.middleware.map { |entry| entry.klass.name.to_s },
  i18n: i18n_map,
  views: views,
  assets: { static_helpers: static_helpers }
}

out_path = ARGV[0]
json = JSON.pretty_generate(snapshot)
if out_path && !out_path.empty?
  File.write(out_path, json)
else
  puts json
end
