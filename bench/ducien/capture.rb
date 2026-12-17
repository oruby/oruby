# Run with the ORuby CLI: capture.rb BOOT_FILE SNAPSHOT_JSON
boot_file, output = ARGV
abort "usage: capture.rb BOOT_FILE SNAPSHOT_JSON" unless ARGV.size == 2
require File.expand_path(boot_file)

require "digest"
require "json"
require "objspace"
require "ibis/snapshot"

def ibis_capture_methods(owner, bodies)
  instance_method = Module.instance_method(:instance_method)
  %i[public protected private].flat_map do |visibility|
    names = Module.instance_method("#{visibility}_instance_methods").bind_call(owner, false)
    names.sort.map do |name|
      method = instance_method.bind_call(owner, name)
      method = method.super_method while method && !method.owner.equal?(owner)
      entry = { name: name, visibility: visibility }
      if method.nil?
        entry[:kind] = "unresolved"
      elsif (body = IbisSnapshot.method_body(method))
        rite, has_environment = body
        digest = Digest::SHA256.hexdigest(rite)
        bodies[digest] ||= [rite].pack("m0")
        entry.merge!(kind: "ruby", body: digest, original_name: method.original_name, environment: has_environment,
                     source: method.source_location)
      else
        entry[:kind] = "runtime"
      end
      entry
    end
  end
end

modules = ObjectSpace.each_object(Module).to_a
module_name = Module.instance_method(:name)
module_ancestors = Module.instance_method(:ancestors)
module_constants = Module.instance_method(:constants)
class_superclass = Class.instance_method(:superclass)
named = modules.filter_map do |mod|
  name = module_name.bind_call(mod)
  [name, mod] if name && !name.empty?
end.sort_by(&:first)
bodies = {}
definitions = named.map do |name, mod|
  is_class = IbisSnapshot.class_object?(mod)
  superclass = is_class ? class_superclass.bind_call(mod) : nil
  {
    name: name,
    kind: is_class ? "class" : "module",
    superclass: superclass && module_name.bind_call(superclass),
    ancestors: module_ancestors.bind_call(mod).map { |ancestor| module_name.bind_call(ancestor) },
    singleton_ancestors: module_ancestors.bind_call(mod.singleton_class).map { |ancestor| module_name.bind_call(ancestor) },
    constants: module_constants.bind_call(mod, false).sort,
    instance_methods: ibis_capture_methods(mod, bodies),
    singleton_methods: ibis_capture_methods(mod.singleton_class, bodies)
  }
end

snapshot = { version: 1, anonymous_modules: modules.size - named.size,
             definitions: definitions, rite_base64_by_sha256: bodies }
File.write(output, JSON.generate(snapshot))
methods = definitions.sum { |d| d[:instance_methods].size + d[:singleton_methods].size }
puts "#{definitions.size} named definitions, #{methods} methods, #{bodies.size} unique RITE images"
