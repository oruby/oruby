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

# Rails owns the SQL for joins, including through reflections. Check the
# complete unscoped reflection chain and the key mapping before replaying it.
def ibis_join_models(reflection)
  return [] unless [:has_many, :belongs_to, :has_one].include?(reflection.macro) &&
    !reflection.has_scope? && !reflection.polymorphic? && !reflection.options[:as]
  standard = ->(part, names) {
    names.all? { |name| part.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/reflection\.rb\z}) }
  }
  return [] unless standard.call(reflection, [:chain, :has_scope?, :join_scope, :join_scopes])
  owner = reflection.active_record
  chain = reflection.chain.reverse
  return [] if chain.empty?
  chain.each do |part|
    return [] if part.has_scope? || part.polymorphic? || part.options[:as] ||
      !part.options.keys.all? { |key| [:class_name, :foreign_key, :inverse_of, :dependent, :optional, :required, :through, :source, :touch, :counter_cache, :autosave].include?(key) }
    return [] unless standard.call(part, [:join_scope, :join_scopes, :join_primary_key, :join_foreign_key, :klass])
    target = part.klass
    pk, fk = part.join_primary_key, part.join_foreign_key
    return [] unless pk.is_a?(String) && fk.is_a?(String) && target.columns_hash.key?(pk) && owner.columns_hash.key?(fk)
    actual = part.through_reflection? ? part.source_reflection : part
    if actual.macro == :belongs_to
      return [] unless pk == target.primary_key
    elsif [:has_many, :has_one].include?(actual.macro)
      return [] unless fk == owner.primary_key
    else
      return []
    end
    owner = target
  end
  chain.map { |part| part.klass.name }
rescue StandardError
  []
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
      type = m.type_for_attribute(c.name)
      native_null_filter = begin
        actual = type.class.name == "ActiveRecord::AttributeMethods::TimeZoneConversion::TimeZoneConverter" ? type.__getobj__ : type
        [:datetime, :date, :time].include?(c.type) && actual.class.name.to_s.match?(/\AActive(?:Record|Model)::/) &&
          actual.method(:serialize).source_location&.first.to_s.match?(%r{/gems/(activerecord|activemodel)-[^/]+/}) && actual.serialize(nil).nil?
      rescue StandardError
        false
      end
      {
        name: c.name,
        sql_type: c.sql_type.to_s,
        type: c.type.to_s,
        value_type: type.class.name.to_s,
        native_null_filter: !!native_null_filter,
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
      native_collection = begin
        a.macro == :has_many && !m.strict_loading_by_default && !a.scope &&
          a.options.keys.all? { |key| [:class_name, :foreign_key, :inverse_of, :dependent].include?(key) } &&
          a.active_record_primary_key == m.primary_key && a.foreign_key.is_a?(String) &&
          a.join_primary_key == a.foreign_key && a.join_foreign_key == m.primary_key &&
          [:active_record_primary_key, :foreign_key, :join_primary_key, :join_foreign_key].all? { |name|
            a.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/reflection\.rb\z})
          } &&
          m.instance_method(a.name).owner == m.send(:generated_association_methods) &&
          [[ActiveRecord::Associations::CollectionProxy, :scope], [ActiveRecord::Associations::CollectionProxy, :find],
           [ActiveRecord::Associations::CollectionProxy, :take], [ActiveRecord::Associations::Association, :scope],
           [ActiveRecord::Associations::HasManyAssociation, :scope],
           [ActiveRecord::Associations::HasManyAssociation, :association_scope],
           [ActiveRecord::Associations::HasManyAssociation, :target_scope],
           [ActiveRecord::Associations::AssociationScope, :scope]].all? { |klass, method|
            klass.instance_method(method).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/associations/})
          } && [:find_by, :find_by!].all? { |name|
            ActiveRecord::Associations::CollectionProxy.instance_method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/finder_methods\.rb\z})
          }
      rescue StandardError
        false
      end
      join_models = ibis_join_models(a)
      native_source = begin
        proxy = join_models.empty? ? nil : a.klass.relation_delegate_class(ActiveRecord::Associations::CollectionProxy)
        proxy && a.klass.method(:relation_delegate_class).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/delegation\.rb\z}) &&
          !join_models.empty? && a.macro == :has_many && !m.strict_loading_by_default &&
          m.instance_method(a.name).owner == m.send(:generated_association_methods) &&
          m.method(:instantiate).owner == ActiveRecord::Base.method(:instantiate).owner &&
          m.method(:instantiate).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/persistence\.rb\z}) &&
          m.instance_method(:association).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/associations\.rb\z}) &&
          a.method(:association_class).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/reflection\.rb\z}) &&
          [:where, :order, :limit, :offset, :includes, :joins, :left_joins, :left_outer_joins, :distinct, :select,
           :find, :find_by, :find_by!, :method_missing].all? { |method|
            proxy.instance_method(method).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/})
          } &&
          [[proxy, :scope],
           [ActiveRecord::Associations::AssociationScope, :scope],
           [ActiveRecord::Associations::AssociationScope, :last_chain_scope],
           [ActiveRecord::Associations::AssociationScope, :next_chain_scope],
           [a.association_class, :reader], [a.association_class, :scope], [a.association_class, :association_scope],
           [a.association_class, :target_scope]].all? { |klass, method|
            klass.instance_method(method).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/associations/})
          }
      rescue StandardError
        false
      end
      {
        macro: a.macro.to_s,
        name: a.name.to_s,
        class_name: (a.options[:polymorphic] ? "" : a.klass.name rescue a.class_name.to_s),
        foreign_key: (a.foreign_key.to_s rescue ""),
        polymorphic: !!a.options[:polymorphic],
        native_collection: !!native_collection,
        native_join: !join_models.empty?,
        native_source: !!native_source,
        join_models: join_models,
        scoped: !!(a.scope || a.options[:through] || a.options[:class_name] || a.options[:primary_key] ||
          m.instance_method(a.name).owner != m.send(:generated_association_methods))
      }
    end
    default_scopes = []
    if defined?(IbisSnapshot) && m.default_scopes? && !m.default_scope_override &&
        [:default_scope, :build_default_scope, :default_scopes?].all? { |name|
          m.method(name).owner == ActiveRecord::Base.method(name).owner &&
            m.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/scoping/default\.rb\z})
        }
      bodies = m.default_scopes.map do |item|
        body = IbisSnapshot.proc_body(item.scope)
        { name: "default_scope", rite_base64: [body].pack("m0") } if body
      end
      default_scopes = bodies if !bodies.empty? && bodies.all?
    end
    native_scopes = []
    if defined?(IbisSnapshot) && (!m.default_scopes? || !default_scopes.empty?) && m.method(:all).owner == ActiveRecord::Base.method(:all).owner &&
        m.method(:all).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}) &&
        m.method(:scope).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/scoping/named\.rb\z})
      scope_names = m.singleton_methods(false).select do |name|
        m.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/scoping/named\.rb\z})
      end
      unless scope_names.empty?
        relation = m.default_scopes? ? m.unscoped : m.all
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
    native_exists = begin
      if !m.default_scopes? && m.method(:all).owner == ActiveRecord::Base.method(:all).owner &&
          m.method(:exists?).owner == ActiveRecord::Base.method(:exists?).owner &&
          m.method(:all).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}) &&
          m.method(:exists?).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
        relation = m.all
        [:exists?, :construct_relation_for_exists].all? { |name|
          relation.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/finder_methods\.rb\z})
        } && [:where, :where!].all? { |name|
          relation.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/query_methods\.rb\z})
        }
      end
    rescue StandardError
      false
    end
    native_lookup = begin
      if !m.default_scopes? && m.method(:all).owner == ActiveRecord::Base.method(:all).owner &&
          m.method(:all).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}) &&
          [:find_by, :find_by!, :cached_find_by, :cached_find_by_statement].all? { |name|
            m.method(name).owner == ActiveRecord::Base.method(name).owner &&
              m.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/core\.rb\z})
          }
        relation = m.all
        [:find_by, :find_by!, :take, :take!, :find_take].all? { |name|
          relation.method(name).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/finder_methods\.rb\z})
        } && relation.method(:where).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/query_methods\.rb\z})
      end
    rescue StandardError
      false
    end
    native_relation_methods = [:all, :unscope, :where, :order, :limit, :offset, :find, :eager_load, :joins, :left_joins, :left_outer_joins, :distinct, :select].select do |name|
      method = m.method(name)
      relation_method = ActiveRecord::Relation.instance_method(name)
      method.owner == ActiveRecord::Base.method(name).owner &&
        method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/}) &&
        relation_method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
    rescue StandardError
      false
    end.map(&:to_s)
    begin
      if ActiveRecord::QueryMethods::WhereChain.instance_method(:not).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/relation/query_methods\.rb\z})
        native_relation_methods << "where_not"
      end
    rescue StandardError
      # Older or customized relation implementations keep this step in Rails.
    end
    native_read_base = m.connection_db_config.name == "primary" &&
        !m.column_names.include?(m.inheritance_column) && m._find_callbacks.to_a.empty? &&
        m._initialize_callbacks.to_a.empty? && native_read_issues.empty? && [:all, :find, :includes, :order].all? { |name|
          method = m.method(name)
          method.owner == ActiveRecord::Base.method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})
        }
    validations = []
    native_write = m.respond_to?(:validators)
    if native_write
      m.validators.each do |v|
        opts = v.respond_to?(:options) ? v.options : {}
        if opts[:if] || opts[:unless] || opts[:on]
          native_write = false
          break
        end
        case v.class.name
        when "ActiveRecord::Validations::PresenceValidator", "ActiveModel::Validations::PresenceValidator"
          v.attributes.each { |attr| validations << { column: attr.to_s, kind: "presence" } }
        when "ActiveRecord::Validations::LengthValidator", "ActiveModel::Validations::LengthValidator"
          v.attributes.each do |attr|
            validations << {
              column: attr.to_s,
              kind: "length",
              min: opts[:minimum].is_a?(Integer) ? opts[:minimum] : 0,
              max: opts[:maximum].is_a?(Integer) ? opts[:maximum] : 0
            }
          end
        when "ActiveModel::Validations::InclusionValidator"
          in_vals = opts[:in] || opts[:within]
          if in_vals.is_a?(Array) && in_vals.all? { |x| x.is_a?(String) }
            v.attributes.each { |attr| validations << { column: attr.to_s, kind: "inclusion", in: in_vals } }
          else
            native_write = false
            break
          end
        else
          native_write = false
          break
        end
      end
      if native_write && m.respond_to?(:_save_callbacks)
        has_custom_cb = %i[_save_callbacks _create_callbacks _update_callbacks _destroy_callbacks _commit_callbacks].any? do |cb_name|
          m.respond_to?(cb_name) && !m.public_send(cb_name).empty?
        end
        native_write = false if has_custom_cb
      end
    end
    {
      name: m.name,
      table_name: m.table_name,
      adapter: m.connection_db_config.adapter,
      primary_key: m.primary_key.to_s,
      native_read: native_read_base && !m.default_scopes?,
      native_scoped_read: native_read_base && !default_scopes.empty?,
      default_scopes: default_scopes,
      native_try: m.instance_method(:try).source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/core_ext/object/try\.rb\z}) &&
        (m.instance_method(:respond_to?).source_location.nil? || m.instance_method(:respond_to?).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/})),
      native_present: m.instance_method(:present?).owner == ActiveRecord::Base.instance_method(:present?).owner &&
        m.instance_method(:present?).source_location&.first.to_s.match?(%r{/gems/activerecord-[^/]+/lib/active_record/core\.rb\z}),
      native_exists: !!native_exists,
      native_lookup: !!native_lookup,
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
      native_relation_methods: native_relation_methods,
      native_scopes: native_scopes,
      human_name: m.model_name.human,
      partial_path: m._to_partial_path,
      route_key: m.model_name.route_key,
      singular_key: m.model_name.singular_route_key,
      native_write: native_write,
      columns: cols,
      associations: assocs,
      validations: validations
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
  dyn_constraint = r.app.respond_to?(:constraints) && !r.app.constraints.empty?
  constraints = {}
  r.constraints.each do |k, v|
    key = k.to_s
    if v.is_a?(Regexp)
      constraints[key] = v.casefold? ? "(?i)#{v.source}" : v.source
    elsif v.is_a?(String)
      constraints[key] = v
    else
      dyn_constraint = true
      constraints[key] = v.to_s
    end
  end
  redirect_status = nil
  redirect_target = nil
  if defined?(ActionDispatch::Routing::Redirect) && r.app.is_a?(ActionDispatch::Routing::Redirect) &&
     r.app.respond_to?(:status) && r.app.respond_to?(:block) && r.app.block.is_a?(String)
    redirect_status = r.app.status
    redirect_target = r.app.block
  end
  {
    name: r.name.to_s,
    verb: verb,
    pattern: r.path.spec.to_s,
    controller: ctrl,
    action: act,
    required_parts: r.required_parts.map(&:to_s),
    defaults: r.defaults.transform_keys(&:to_s).transform_values(&:to_s),
    requirements: reqs.transform_keys(&:to_s).transform_values(&:to_s),
    constraints: constraints,
    dynamic_constraint: dyn_constraint,
    endpoint: r.app.class.name.to_s,
    redirect_status: redirect_status,
    redirect_target: redirect_target
  }.compact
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
            next name.to_s
          end
          matched_alt = klass.defaults.keys.any? do |other|
            next false if other == attribute
            alt_ref = Class.new(base)
            alt_ref.attribute(*klass.defaults.keys)
            alt_ref.class_eval("def #{name}; #{other} || #{attribute}&.#{name}; end")
            same_method_shape(klass.instance_method(name), alt_ref.instance_method(name))
          end
          name.to_s if matched_alt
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
    leading_actions = ->(condition) do
      next [] unless condition && action_filter.call(condition)
      next [] unless condition.method(:match?).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/abstract_controller/callbacks\.rb\z})
      names = condition.instance_variable_get(:@actions).to_a
      names.all? { |name| controller.action_methods.include?(name) } ? names : []
    end
    source = method ? method.source_location&.first : (filter.source_location&.first if filter.respond_to?(:source_location))
    browser_policy = if source.to_s.end_with?("/action_controller/metal/allow_browser.rb") && filter.respond_to?(:binding)
      begin
        "modern" if filter.binding.local_variable_get(:versions) == :modern
      rescue StandardError
        nil
      end
    end
    cancan = if filter.is_a?(Proc) && source.to_s.end_with?("/cancan/controller_resource.rb") && filter.respond_to?(:binding)
      begin
        cc_method = filter.binding.local_variable_get(:method).to_s
        cc_res = filter.binding.local_variable_get(:resource_name)&.to_s || path.split("/").last.singularize
        cc_opts = filter.binding.local_variable_get(:options)
        cc_class = cc_opts.is_a?(Hash) && cc_opts[:class] ? cc_opts[:class].to_s : nil
        {
          method: cc_method,
          resource: cc_res,
          class_name: cc_class
        }.compact unless cc_method.empty?
      rescue StandardError
        nil
      end
    end
    capture_procs = ->(list) do
      next nil unless defined?(IbisSnapshot)
      procs = list.select { |c| c.is_a?(Proc) }.filter_map do |p|
        body = IbisSnapshot.proc_body(p)
        { name: "proc", rite_base64: [body].pack("m0") } if body
      end
      procs.empty? ? nil : procs
    end
    {
      kind: callback.kind.to_s,
      filter: filter.is_a?(Symbol) ? filter.to_s : filter.class.name.to_s,
      conditional: ifs.present? || unlesses.present?,
      dynamic_condition: ifs.size > 1 || (ifs + unlesses).any? { |condition| !action_filter.call(condition) },
      leading_only: leading_actions.call(ifs.first),
      leading_except: ifs.empty? ? leading_actions.call(unlesses.first) : [],
      resolved_conditions: (ifs + unlesses).all? { |condition| condition.is_a?(Symbol) || action_filter.call(condition) },
      if_methods: ifs.grep(Symbol).map(&:to_s),
      unless_methods: unlesses.grep(Symbol).map(&:to_s),
      if_procs: capture_procs.call(ifs),
      unless_procs: capture_procs.call(unlesses),
      only: ifs.select(&action_filter).flat_map { |condition| condition.instance_variable_get(:@actions).to_a },
      except: unlesses.select(&action_filter).flat_map { |condition| condition.instance_variable_get(:@actions).to_a },
      source: source,
      browser_policy: browser_policy,
      cancan: cancan,
      method: method && capture_method(method)
    }.compact
  end
  layout = controller._layout
  default_layout = File.exist?(Rails.root.join("app/views/layouts/#{path}.html.erb")) ? path : "application"
  layout_method = layout.is_a?(Symbol) ? layout.to_s : nil
  layout_proc = if layout.is_a?(Proc) && !layout.source_location&.first.to_s.include?("/turbo/frames/frame_request.rb") && defined?(IbisSnapshot)
    body = IbisSnapshot.proc_body(layout)
    { name: "layout", rite_base64: [body].pack("m0") } if body
  end
  layout_name = if layout.is_a?(Proc) && layout.source_location&.first.to_s.include?("/turbo/frames/frame_request.rb")
    default_layout
  elsif layout.is_a?(String)
    layout
  end
  native_view = [:process_action, :render, :default_render, :params].all? do |name|
    method = controller.instance_method(name)
    method.owner == ActionController::Base.instance_method(name).owner && method.source_location&.first.to_s.match?(%r{/gems/(actionpack|activerecord)-[^/]+/})
  end
  custom_default_url_options = begin
    duo = controller.instance_method(:default_url_options)
    !(duo.owner == ActionController::Base.instance_method(:default_url_options).owner &&
      duo.source_location&.first.to_s.match?(%r{/gems/(actionpack|activerecord)-[^/]+/}))
  rescue StandardError
    true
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
  native_browser_request = begin
    native_cookie_access && controller.instance_method(:initialize).owner == ActionController::Base.instance_method(:initialize).owner &&
      controller.instance_method(:initialize).source_location&.first.to_s.match?(%r{/gems/(actionpack|activerecord)-[^/]+/}) &&
      [:headers, :authorization, :format, :formats].all? { |name|
        ActionDispatch::Request.instance_method(name).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/})
      } &&
      ActionDispatch::Request.instance_method(:content_type).source_location&.first.to_s.match?(%r{/gems/rack-[^/]+/lib/rack/request\.rb\z}) &&
      ActionDispatch::Http::Headers.instance_method(:[]).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/headers\.rb\z}) &&
      Mime::Type.instance_method(:method_missing).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/mime_type\.rb\z}) &&
      [:json?, :jsonapi?].none? { |name| Mime::Type.method_defined?(name) || Mime::Type.private_method_defined?(name) } &&
      Mime::Type.method(:lookup).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/mime_type\.rb\z}) &&
      Mime::Type.instance_method(:to_sym).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/mime_type\.rb\z}) &&
      Mime::Type.lookup("text/html").symbol == :html &&
      %w[application/xhtml+xml application/xml text/xml image/avif image/webp image/apng application/signed-exchange */*].none? { |type|
        [:json, :jsonapi].include?(Mime::Type.lookup(type).symbol)
      } &&
      [NilClass, String].all? { |klass|
        [:present?, :blank?].all? { |name|
          klass.instance_method(name).source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/core_ext/object/blank\.rb\z})
        }
      } && NilClass.instance_method(:nil?).source_location.nil? && NilClass.instance_method(:==).source_location.nil? &&
      String.instance_method(:==).source_location.nil?
  rescue StandardError
    false
  end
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
    default_layout: default_layout,
    layout_method: layout_method,
    layout_proc: layout_proc,
    native_view: native_view,
    custom_default_url_options: custom_default_url_options || nil,
    native_session_access: !!native_session_access,
    native_cookie_access: !!native_cookie_access,
    native_browser_request: !!native_browser_request,
    methods: methods,
    actions: actions.select { |action| controller.action_methods.include?(action) }.map { |action| capture_method(controller.instance_method(action)) },
    callbacks: callbacks
  }.compact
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

allowed_hosts = []
allowed_host_patterns = []
allowed_host_cidrs = []
has_dynamic_hosts = false
Array(Rails.application.config.hosts).each do |h|
  if h.is_a?(String)
    allowed_hosts << h
  elsif h.is_a?(Regexp)
    allowed_host_patterns << (h.casefold? ? "(?i)#{h.source}" : h.source)
  elsif defined?(IPAddr) && h.is_a?(IPAddr)
    allowed_host_cidrs << "#{h.to_s}/#{h.prefix}"
  else
    has_dynamic_hosts = true
  end
end

csp_header_name = nil
csp_header_value = nil
csp_nonce = false
csp_dynamic = false
if (csp_policy = Rails.application.config.content_security_policy)
  csp_header_name = Rails.application.config.content_security_policy_report_only ? "Content-Security-Policy-Report-Only" : "Content-Security-Policy"
  nonce_gen = Rails.application.config.content_security_policy_nonce_generator
  nonce_dirs = Array(Rails.application.config.content_security_policy_nonce_directives).map(&:to_s)
  nonce_auto = !!Rails.application.config.content_security_policy_nonce_auto
  if nonce_gen
    if nonce_auto
      csp_dynamic = true
    else
      begin
        csp_header_value = csp_policy.build(nil, "__IBIS_CSP_NONCE__", nonce_dirs.empty? ? nil : nonce_dirs).to_s
        csp_nonce = true
      rescue StandardError
        csp_dynamic = true
      end
    end
  else
    begin
      csp_header_value = csp_policy.build(nil).to_s
    rescue StandardError
      csp_dynamic = true
    end
  end
end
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

standard_middleware = %w[
  ActionDispatch::HostAuthorization Rack::Sendfile ActionDispatch::Static Propshaft::Server
  ActionDispatch::Executor ActionDispatch::ServerTiming ActiveSupport::Cache::Strategy::LocalCache
  Rack::Runtime Rack::MethodOverride ActionDispatch::RequestId ActionDispatch::RemoteIp
  Propshaft::QuietAssets Rails::Rack::Logger ActionDispatch::ShowExceptions
  ActionDispatch::DebugExceptions ActionDispatch::ActionableExceptions ActionDispatch::Callbacks
  ActiveRecord::Migration::CheckPending ActionDispatch::Cookies ActionDispatch::Session::CookieStore
  ActionDispatch::Flash ActionDispatch::ContentSecurityPolicy::Middleware Rack::Head
  Rack::ConditionalGet Rack::ETag Rack::TempfileReaper
].freeze

middleware_probes = {}
Rails.application.middleware.each do |entry|
  klass_name = entry.klass.name.to_s
  next if standard_middleware.include?(klass_name) || middleware_probes.key?(klass_name)

  probe = { pass_through: false }
  if klass_name == "OmniAuth::Builder"
    prefix = (defined?(OmniAuth) && OmniAuth.respond_to?(:config) && OmniAuth.config.respond_to?(:path_prefix)) ? OmniAuth.config.path_prefix.to_s : "/auth"
    probe[:exclude_prefix] = prefix unless prefix.empty?
  elsif klass_name == "WebConsole::Middleware"
    probe[:exclude_prefix] = "/__web_console"
  elsif klass_name == "ViteRuby::DevServerProxy"
    probe[:exclude_prefix] = "/vite-dev"
  end

  begin
    called = false
    inner = lambda do |_env|
      called = true
      [200, { "content-type" => "text/html; charset=utf-8" }, ["IBIS_PROBE"]]
    end
    app = entry.build(inner)
    env = if defined?(Rack::MockRequest)
      Rack::MockRequest.env_for("http://127.0.0.1/__ibis_middleware_probe", "HTTP_ACCEPT" => "text/html", "rack.session" => {})
    else
      {
        "REQUEST_METHOD" => "GET",
        "PATH_INFO" => "/__ibis_middleware_probe",
        "SCRIPT_NAME" => "",
        "QUERY_STRING" => "",
        "SERVER_NAME" => "127.0.0.1",
        "SERVER_PORT" => "80",
        "HTTP_HOST" => "127.0.0.1",
        "HTTP_ACCEPT" => "text/html",
        "rack.url_scheme" => "http",
        "rack.session" => {},
        "rack.input" => StringIO.new("")
      }
    end
    status, headers, body = app.call(env)
    chunks = []
    body.each { |c| chunks << c.to_s }
    body.close if body.respond_to?(:close)
    norm_headers = headers.transform_keys { |k| k.to_s.downcase }
    if called && status == 200 && chunks.join == "IBIS_PROBE" && norm_headers == { "content-type" => "text/html; charset=utf-8" }
      probe[:pass_through] = true
    else
      probe[:mutates_headers] = norm_headers != { "content-type" => "text/html; charset=utf-8" }
    end
  rescue StandardError => e
    probe[:error] = "#{e.class}: #{e.message}"
  end
  middleware_probes[klass_name] = probe.compact
end

snapshot = {
  version: 1,
  app: {
    name: app_module,
    module_name: app_module,
    default_locale: I18n.default_locale.to_s,
    native_json: native_json,
    native_path_params: Hash.instance_method(:[]).source_location.nil? &&
      ActionDispatch::Request.instance_method(:path_parameters).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/parameters\.rb\z}),
    native_string_downcase: String.instance_method(:downcase).owner == String && String.instance_method(:downcase).source_location.nil?,
    native_integer_equality: Integer.instance_method(:==).owner == Integer && Integer.instance_method(:==).source_location.nil?,
    native_string_helpers: [String, Integer, NilClass].all? { |klass| klass.instance_method(:to_s).source_location.nil? },
    native_query_presence: [NilClass, String].all? { |klass|
      [:present?, :blank?].all? { |name|
        klass.instance_method(name).source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/core_ext/object/blank\.rb\z})
      }
    },
    native_query_params: [:expect, :[], :require, :permit_filters].all? { |name|
      (ActionController::Parameters.instance_method(name).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/}) rescue false)
    } && String.instance_method(:to_i).source_location.nil?,
    json_escape_js_separators: !ActiveSupport::JSON::Encoding.respond_to?(:escape_js_separators_in_json) || ActiveSupport::JSON::Encoding.escape_js_separators_in_json,
    available_locales: I18n.available_locales.map(&:to_s).sort,
    native_locale: I18n.backend.class.name == "I18n::Backend::Simple" && I18n.config.class == I18n::Config &&
      I18n.backend.method(:translate).source_location&.first.to_s.match?(%r{/gems/i18n-[^/]+/lib/i18n/backend/}) &&
      I18n.config.method(:locale=).source_location&.first.to_s.match?(%r{/gems/i18n-[^/]+/lib/i18n/config\.rb\z}) &&
      I18n.locale == I18n.default_locale &&
      [:locale, :locale=, :default_locale, :available_locales, :translate].all? { |name|
        I18n.method(name).source_location&.first.to_s.match?(%r{/gems/i18n-[^/]+/})
      } &&
      [NilClass, String].all? { |klass|
        [:presence, :present?, :blank?].all? { |name|
          klass.instance_method(name).source_location&.first.to_s.match?(%r{/gems/activesupport-[^/]+/lib/active_support/core_ext/object/blank\.rb\z})
        }
      } && Array.instance_method(:include?).source_location.nil? && String.instance_method(:==).source_location.nil?,
    native_request_host: [:host, :raw_host_with_port].all? { |name|
      ActionDispatch::Request.instance_method(name).source_location&.first.to_s.match?(%r{/gems/actionpack-[^/]+/lib/action_dispatch/http/url\.rb\z})
    },
    native_i18n: I18n.backend.class.name == "I18n::Backend::Simple" && I18n.locale == I18n.default_locale &&
      I18n.method(:translate).source_location&.first.to_s.match?(%r{/gems/i18n-[^/]+/}),
    time_zone: Time.zone.name.to_s,
    rails_version: Rails.version,
    environment: Rails.env.to_s
  },
  security: {
    allowed_hosts: allowed_hosts,
    allowed_host_patterns: allowed_host_patterns.empty? ? nil : allowed_host_patterns,
    allowed_host_cidrs: allowed_host_cidrs.empty? ? nil : allowed_host_cidrs,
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
    host_patterns: has_dynamic_hosts,
    csp_header_name: csp_header_name,
    csp_header_value: csp_header_value,
    csp_nonce: csp_nonce || nil,
    csp_dynamic: csp_dynamic || nil
  }.compact,
  models: models,
  skipped_models: skipped_models,
  routes: routes,
  controllers: controllers,
  current_contexts: current_contexts,
  middleware: Rails.application.middleware.map { |entry| entry.klass.name.to_s },
  middleware_probes: middleware_probes,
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
