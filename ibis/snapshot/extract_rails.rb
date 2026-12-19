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
    native_scopes = []
    if defined?(IbisSnapshot) && !m.default_scopes? && m.method(:all).owner == ActiveRecord::Base.method(:all).owner &&
        m.method(:all).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}) &&
        m.method(:scope).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/scoping/named\.rb\z})
      scope_names = m.singleton_methods(false).select do |name|
        m.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/scoping/named\.rb\z})
      end
      unless scope_names.empty?
        relation = m.all
        if [:where, :order, :limit, :offset].all? { |op|
          relation.method(op).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
        }
          native_scopes = scope_names.filter_map do |name|
            delegate = relation.method(name)
            next unless delegate.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/delegation\.rb\z})
            method = m.method(name)
            rite = IbisSnapshot.scope_body(method.unbind)
            { name: name.to_s, source: method.source_location.first, rite_base64: [rite].pack("m0") } if rite
          rescue StandardError
            nil
          end
        end
      end
    end
    {
      name: m.name,
      table_name: m.table_name,
      adapter: m.connection_db_config.adapter,
      primary_key: m.primary_key.to_s,
      native_read: m.connection_db_config.name == "primary" && !m.default_scopes? &&
        !m.column_names.include?(m.inheritance_column) && m._find_callbacks.to_a.empty? &&
        m._initialize_callbacks.to_a.empty? && native_read_issues.empty? && [:all, :find, :includes, :order].all? { |name|
          method = m.method(name)
          method.owner == ActiveRecord::Base.method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
        },
      native_find_by: [:find_by, :cached_find_by, :cached_find_by_statement].all? { |name|
        method = m.method(name)
        method.owner == ActiveRecord::Base.method(name).owner &&
          method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/core\.rb\z})
      } && !m.attribute_aliases.key?(m.primary_key.to_s) && !m.reflect_on_aggregation(m.primary_key) &&
        !m.reflect_on_association(m.primary_key) &&
        ActiveRecord::Relation.instance_method(:find_by).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}),
      native_read_issues: native_read_issues,
      native_form: [:errors, :persisted?, :new_record?, :to_key, :to_param].all? { |name|
        m.instance_method(name).owner == ActiveRecord::Base.instance_method(name).owner
      },
      native_new: m._initialize_callbacks.to_a.empty? && m.method(:new).owner == ActiveRecord::Base.method(:new).owner &&
        m.instance_method(:initialize).owner == ActiveRecord::Base.instance_method(:initialize).owner,
      native_relation_methods: [:where, :order, :limit, :offset, :find].select { |name|
        method = m.method(name)
        relation_method = ActiveRecord::Relation.instance_method(name)
        method.owner == ActiveRecord::Base.method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}) &&
          relation_method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
      }.map(&:to_s),
      native_scopes: native_scopes,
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
    info[:top_level_constants] = IbisSnapshot.top_level_constants?(method)
  end
  info
end

# Compare actual CurrentAttributes methods with the same Rails-generated
# methods on an isolated reference class. Custom accessors, reset callbacks,
# defaults and custom delegates cannot become native request state.
def same_method_shape(left, right)
  a = IbisSnapshot.method_shape(left)
  a && a == IbisSnapshot.method_shape(right)
end

current_contexts = []
if defined?(IbisSnapshot) && defined?(ActiveSupport::CurrentAttributes)
  base = ActiveSupport::CurrentAttributes
  base.descendants.dup.each do |klass|
    begin
      next unless klass.name.to_s.match?(/\A[A-Z]\w*\z/) && klass.superclass == base
      next unless !klass.defaults.empty? && klass._reset_callbacks.to_a.empty?
      next unless klass.method(:new).owner == Class &&
        [:initialize, :resolve_defaults, :reset, :attributes].all? { |name|
          klass.instance_method(name).source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/current_attributes\.rb\z})
        }
      next unless klass.defaults.all? { |name, value|
        name.to_s.match?(/\A[a-z_]\w*\z/) && (value.equal?(base::NOT_SET) || value.nil?)
      }
      next unless [:attribute, :instance, :current_instances, :current_instances_key, :method_missing].all? { |name|
        klass.method(name).source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/current_attributes\.rb\z})
      }
      next unless [:instance, :current_instances, :current_instances_key, :method_missing].all? { |name|
        klass.method(name).owner == base.method(name).owner
      } && [:initialize, :resolve_defaults, :reset, :attributes, :attributes=].all? { |name|
        klass.instance_method(name).owner == base.instance_method(name).owner
      }
      ref = Class.new(base)
      ref.attribute(*klass.defaults.keys)
      klass.defaults.each_key do |attribute|
        next unless [attribute, :"#{attribute}="].all? { |name|
          same_method_shape(klass.instance_method(name), ref.instance_method(name)) &&
            same_method_shape(klass.method(name).unbind, ref.method(name).unbind)
        }
        delegates = klass.public_instance_methods(false).filter_map do |name|
          next unless name.to_s.match?(/\A[a-z_]\w*\z/) && !klass.defaults.key?(name)
          ref.delegate(name, to: attribute, allow_nil: true)
          if same_method_shape(klass.instance_method(name), ref.instance_method(name)) &&
              same_method_shape(klass.method(name).unbind, ref.method(name).unbind)
            name.to_s
          end
        rescue StandardError
          nil
        end
        current_contexts << { name: klass.name, attribute: attribute.to_s, delegates: delegates }
      end
    rescue StandardError
      next
    end
  end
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
  view_class = controller.respond_to?(:view_context_class) ? controller.view_context_class : nil
  session_reader = controller.instance_method(:session) rescue nil
  native_session_access = session_reader && session_reader.owner == ActionController::Metal &&
    session_reader.source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_controller/metal\.rb\z}) &&
    ActionDispatch::Request::Session.instance_method(:[]).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/request/session\.rb\z})
  cookie_reader = controller.instance_method(:cookies) rescue nil
  native_cookie_access = cookie_reader && controller.instance_method(:request).owner == ActionController::Metal &&
    cookie_reader.source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_controller/metal/cookies\.rb\z}) &&
    ActionDispatch::Request.instance_method(:cookie_jar).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/middleware/cookies\.rb\z})
  methods = (controller.instance_methods + controller.private_instance_methods + controller.protected_instance_methods).uniq.filter_map do |name|
    method = controller.instance_method(name)
    source = method.source_location&.first.to_s
    next unless source.start_with?("/@orb/0/app/controllers/", "#{Rails.root.join('app/controllers')}/", "app/controllers/")
    capture_method(method)
  end
  native_html_helpers = [:link_to, :content_tag].to_h do |name|
    method = view_class&.instance_method(name) rescue nil
    [name.to_s, !!(method && method.source_location&.first.to_s.match?(%r{/gems/actionview-[^/]+/}))]
  end
  helpers = controller._helpers.instance_methods.filter_map do |name|
    method = view_class&.instance_method(name) rescue nil
    source = method&.source_location&.first.to_s
    next unless method && source.start_with?("/@orb/0/app/helpers/", "#{Rails.root.join('app/helpers')}/", "app/helpers/")
    capture_method(method)
  end
  {
    name: controller.name,
    path: path,
    native_html_helpers: native_html_helpers,
    helpers: helpers,
    layout: layout_name,
    native_view: native_view,
    native_session_access: !!native_session_access,
    native_cookie_access: !!native_cookie_access,
    methods: methods,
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
cookie_config = Rails.application.config.action_dispatch
native_session = Rails.application.config.session_store == ActionDispatch::Session::CookieStore &&
  session_options[:expire_after].nil? && session_options[:domain].nil? && !session_options[:secure] &&
  session_options[:httponly] != false && (session_options[:same_site].nil? || session_options[:same_site] == :lax) &&
  session_options[:cookie_only] != false && !session_options[:renew] && !session_options[:drop] && !session_options[:defer] && !session_options[:partitioned] &&
  (session_options[:path].nil? || session_options[:path] == "/") &&
  !Rails.application.config.force_ssl && ActionController::Base.per_form_csrf_tokens &&
  cookie_config.cookies_serializer == :json && cookie_config.use_authenticated_cookie_encryption &&
  cookie_config.use_cookies_with_metadata && cookie_config.authenticated_encrypted_cookie_salt == "authenticated encrypted cookie" &&
  cookie_config.cookies_same_site_protection == :lax &&
  Rails.application.config.active_support.key_generator_hash_digest_class == OpenSSL::Digest::SHA256
# The native request state starts empty. Application executor or dispatch
# hooks can populate CurrentAttributes or change authentication semantics.
native_executor = begin
  executor = Rails.application.executor
  [:run, :complete].all? do |phase|
    executor.send("_#{phase}_callbacks").all? do |cb|
      filter = cb.filter
      standard = if filter.is_a?(Proc)
        filter.source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/railtie\.rb\z})
      elsif ["ActiveSupport::ExecutionWrapper::RunHook", "ActiveSupport::ExecutionWrapper::CompleteHook"].include?(filter.class.name)
        hook = filter.hook
        [:run, :complete].all? { |name|
          hook.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/(query_cache|asynchronous_queries_tracker|connection_adapters/abstract/connection_pool)\.rb\z})
        }
      end
      standard && cb.instance_variable_get(:@if).empty? && cb.instance_variable_get(:@unless).empty?
    end
  end && ActionDispatch::Callbacks._call_callbacks.to_a.empty?
rescue StandardError
  false
end
signed_digest = cookie_config.signed_cookie_digest || "SHA1"
native_signed_cookies = native_executor && native_session && ["SHA1", "SHA256"].include?(signed_digest) &&
  cookie_config.signed_cookie_salt == "signed cookie" && cookie_config.cookies_rotations.signed.empty? &&
  Rails.application.method(:key_generator).source_location&.first.to_s.match?(%r{/gems/railties-[^/]+/lib/rails/application\.rb\z}) &&
  [[ActionDispatch::Cookies::CookieJar, :signed], [ActionDispatch::Cookies::CookieJar, :[]],
   [ActionDispatch::Cookies::AbstractCookieJar, :[]],
   [ActionDispatch::Cookies::SignedKeyRotatingCookieJar, :initialize], [ActionDispatch::Cookies::SignedKeyRotatingCookieJar, :parse]].all? { |klass, name|
    klass.instance_method(name).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/middleware/cookies\.rb\z})
  }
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
    native_string_helpers: [String, Integer, NilClass].all? { |klass| klass.instance_method(:to_s).source_location.nil? },
    native_query_params: [:expect, :[], :require, :permit_filters].all? { |name|
      (ActionController::Parameters.instance_method(name).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/}) rescue false)
    } && String.instance_method(:to_i).source_location.nil?,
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
    signed_cookie_digest: signed_digest,
    native_signed_cookies: !!native_signed_cookies,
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
  current_contexts: current_contexts,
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
