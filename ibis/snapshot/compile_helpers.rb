# frozen_string_literal: true

require "json"
require "erb"

# The compiler has already verified the helper definition and its typed
# arguments. These probes capture only the helper's output composition.
def ibis_render_helper(spec, sample)
  slots = {}
  resolve = ->(arg) do
    case arg.fetch("kind")
    when "string" then arg.fetch("value", "")
    when "symbol" then arg.fetch("value").to_sym
    when "nil" then nil
    when "slot"
      index = arg.fetch("slot", 0)
      prefix = arg["path"] ? "/" : ""
      slots[index] = sample == 3 ? prefix : "#{prefix}__ibis_#{spec.fetch('key')}_#{sample}_#{index}__" + %q{&<>"'é}
    else
      raise "unknown helper argument"
    end
  end
  args = spec.fetch("args").map { |arg| resolve.call(arg) }
  options = spec.fetch("options", []).to_h { |opt| [opt.fetch("name").to_sym, resolve.call(opt.fetch("arg"))] }
  # Rails' helper method runs in its normal view context, including the
  # application's resolved helper modules and configured escaping.
  controller = spec.fetch("controller").constantize
  html = controller.renderer.render(inline: "<%= send(ibis_name, *ibis_args, **ibis_options) %>",
    locals: { ibis_name: spec.fetch("name").to_sym, ibis_args: args, ibis_options: options }, layout: false).to_s
  [html, slots.transform_values { |value| ERB::Util.html_escape(value).to_s }]
end

def ibis_capture_helper(spec)
  first, slots = ibis_render_helper(spec, 1)
  second, second_slots = ibis_render_helper(spec, 2)
  parts = []
  offset = 0
  used = []
  while offset < first.length
    matches = slots.filter_map do |index, escaped|
      position = first.index(escaped, offset)
      [position, index, escaped.length] if position
    end
    if matches.empty?
      parts << { text: first[offset..] }
      break
    end
    position, index, length = matches.min_by(&:first)
    parts << { text: first[offset...position] } if position > offset
    parts << { slot: index }
    used << index
    offset = position + length
  end
  raise "unrecognized helper input transformation" unless used.uniq.sort == slots.keys.sort
  replay = parts.map { |part| part.key?(:slot) ? second_slots.fetch(part[:slot]) : part[:text] }.join
  raise "helper output shape depends on input values" unless replay == second
  empty, empty_slots = ibis_render_helper(spec, 3)
  empty_replay = parts.map { |part| part.key?(:slot) ? empty_slots.fetch(part[:slot]) : part[:text] }.join
  raise "helper output shape depends on empty inputs" unless empty_replay == empty
  { parts: parts }
rescue StandardError => error
  { error: "#{error.class}: #{error.message}" }
end

specs = JSON.parse(File.read(ARGV.fetch(0)))
result = specs.to_h { |spec| [spec.fetch("key"), ibis_capture_helper(spec)] }
File.write(ARGV.fetch(1), JSON.generate(result))
