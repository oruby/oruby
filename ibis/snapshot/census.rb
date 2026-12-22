# Ibis static census, input side. Runs in the build-time capture process
# after the Rails application has booted (and after extract_rails.rb). It
# collects, without running any request:
#
# - the bytecode of every method defined under the app's app/ and lib/;
# - every template under the app's view paths, compiled into a scratch
#   module (the same compile ActionView does on first render);
# - the body of each named scope;
# - captured state the analyzer needs: route helper names, models with their
#   associations and scopes, instrumentation listeners and the log level.
#
# ibis/census reads the JSON this writes and classifies each call site as
# statically preparable or not. Nothing here changes the application.
#
# ARGV[0]: output path.
require "json"

census_out = ARGV[0]
census_root = Rails.root.to_s.chomp("/") + "/"
census_dirs = %w[app lib].map { |d| census_root + d + "/" }
census_errors = Hash.new(0)
census_methods = []
census_bodies = {}

census_rel = lambda do |file|
  file = file.to_s
  file.start_with?(census_root) ? file[census_root.size..] : file
end

census_body = lambda do |rite|
  key = rite.hash.to_s(16) + ":" + rite.bytesize.to_s
  census_bodies[key] ||= [rite].pack("m0")
  key
end

census_add = lambda do |kind, owner, name, singleton, um|
  file, line = um.source_location
  return unless file
  body = IbisSnapshot.method_body(um)
  return census_errors["no body"] += 1 unless body
  census_methods << { kind: kind, owner: owner, name: name.to_s, singleton: singleton,
                      file: census_rel.(file), line: line, body: census_body.(body[0]) }
rescue StandardError, ScriptError => e
  census_errors["method: #{e.class}"] += 1
end

# Every named module, found through constants (no ObjectSpace walk).
census_seen = {}
census_queue = [Object]
census_mods = []
until census_queue.empty?
  mod = census_queue.shift
  names = begin
    mod.constants(false)
  rescue StandardError
    []
  end
  names.each do |c|
    next if (mod.autoload?(c) rescue true)
    v = begin
      mod.const_get(c, false)
    rescue StandardError, ScriptError
      next
    end
    next unless Module === v && !census_seen[v.__id__]
    census_seen[v.__id__] = true
    census_mods << v
    census_queue << v
  end
end

census_in_app = lambda do |um|
  file = um.source_location&.first.to_s
  census_dirs.any? { |d| file.start_with?(d) }
end

census_mods.each do |mod|
  owner = mod.name.to_s
  [[mod, false], [mod.singleton_class, true]].each do |m, singleton|
    names = (m.instance_methods(false) + m.private_instance_methods(false)).uniq rescue next
    names.each do |n|
      um = (m.instance_method(n) rescue next)
      next unless census_in_app.(um)
      census_add.("method", owner, n, singleton, um)
    end
  end
end

# Models: associations and named scopes (with their lambda bodies).
census_models = []
if defined?(ActiveRecord::Base)
  ActiveRecord::Base.descendants.each do |model|
    next if model.name.nil? || (model.abstract_class? rescue true)
    scopes = []
    model.singleton_class.instance_methods(false).each do |n|
      um = (model.singleton_class.instance_method(n) rescue next)
      next unless um.source_location&.first.to_s.end_with?("active_record/scoping/named.rb")
      scopes << n.to_s
      if (rite = IbisSnapshot.scope_body(um))
        census_methods << { kind: "scope", owner: model.name, name: n.to_s, singleton: true,
                            file: "", line: 0, body: census_body.(rite) }
      end
    end
    assocs = (model.reflect_on_all_associations rescue []).map { |r|
      { name: r.name.to_s, macro: r.macro.to_s, class_name: (r.class_name rescue "").to_s }
    }
    census_models << { name: model.name, table: (model.table_name rescue nil).to_s,
                       associations: assocs, scopes: scopes.sort }
  end
end

# Templates: compile each into a scratch module, as ActionView does on first
# render. A partial gets its object local, as render does for it.
census_templates = 0
if defined?(ActionView::LookupContext) && defined?(ApplicationController)
  paths = ApplicationController.view_paths
  lookup = ActionView::LookupContext.new(paths)
  scratch = Module.new
  paths.each do |resolver|
    base = resolver.respond_to?(:path) ? resolver.path.to_s : nil
    next unless base && base.start_with?(census_root + "app/")
    Dir.glob(File.join(base, "**", "*.*")).sort.each do |file|
      rel = file[(base.chomp("/").size + 1)..]
      dir, leaf = File.split(rel)
      stem = leaf.split(".").first
      partial = stem.start_with?("_")
      name = partial ? stem[1..] : stem
      prefix = dir == "." ? "" : dir
      begin
        keys = partial ? [name.to_sym] : []
        found = lookup.find_all(name, [prefix], partial, keys, {})
        tmpl = found.find { |t| t.identifier.to_s == file }
        next census_errors["template not found"] += 1 unless tmpl
        tmpl.send(:compile, scratch)
        um = scratch.instance_method(tmpl.send(:method_name))
        body = IbisSnapshot.method_body(um)
        next census_errors["template no body"] += 1 unless body
        census_methods << { kind: "template", owner: "", name: tmpl.virtual_path.to_s, singleton: false,
                            file: census_rel.(file), line: 1, body: census_body.(body[0]) }
        census_templates += 1
      rescue StandardError, ScriptError => e
        census_errors["template: #{e.class}"] += 1
      end
    end
  end
end

# Route helpers of the application and of mounted engines.
census_helpers = []
if defined?(Rails.application.routes)
  route_sets = [Rails.application.routes]
  Rails.application.routes.routes.each do |r|
    app = r.app.respond_to?(:app) ? r.app.app : r.app
    route_sets << app.routes if app.respond_to?(:routes) && app.routes.respond_to?(:named_routes) rescue nil
  end
  route_sets.uniq.each do |rs|
    rs.named_routes.names.each { |n| census_helpers << "#{n}_path" << "#{n}_url" }
  end
end

census_events = %w[
  process_action.action_controller start_processing.action_controller
  halted_callback.action_controller redirect_to.action_controller send_data.action_controller
  sql.active_record instantiation.active_record transaction.active_record strict_loading_violation.active_record
  render_template.action_view render_partial.action_view render_collection.action_view render_layout.action_view
  cache_read.active_support cache_fetch_hit.active_support cache_write.active_support cache_generate.active_support
  request.action_dispatch
].map do |e|
  notifier = ActiveSupport::Notifications.notifier
  listeners = (notifier.listeners_for(e).size rescue nil)
  { name: e, listening: (notifier.listening?(e) rescue true), listeners: listeners }
end

File.write(census_out, JSON.generate({
  version: 1,
  root: census_root,
  rails_version: Rails.version.to_s,
  log_level: (Rails.logger.level rescue nil),
  methods: census_methods,
  bodies: census_bodies,
  models: census_models,
  route_helpers: census_helpers.uniq.sort,
  events: census_events,
  modules_seen: census_mods.size,
  templates: census_templates,
  errors: census_errors
}))
