# frozen_string_literal: true

# Used only by the staged Action Pack and template.
module IbisRowPaths
  TRACE = ENV["IBIS_TRACE_ROW_PATHS"] == "1"

  # Action Pack's formatter for /literal/:id(.:format). Keep user code live:
  # Rails has already called to_param, and the segment escaper and optional
  # formatter run even on a hit. The caller applies current URL options.
  def self.format(slot, formatter, template, index, child, params)
    # Guard before invoking any callbacks, so a fallback never invokes one twice.
    return unless index == template.size - 2 && child == index + 1
    return if slot[0] && !slot[0].equal?(formatter)
    # Snapshot before callbacks, just as Rails does. A nested render cannot
    # change the set of parts used by an in-flight formatting operation.
    parts = template.dup
    prefix = parts[0...index]
    return unless prefix.all? { |s| s.instance_of?(String) && s.frozen? && s.encoding == Encoding::UTF_8 }
    parameter = parts[index]
    value = params[parameter.name]
    return "" if value.nil?
    segment = parameter.escape(value)
    suffix = parts[child].evaluate(params)
    # Route pieces may have different encodings, and Rails permits custom
    # escapers. Only compare ordinary strings; preserve Array#join semantics.
    reusable = segment.instance_of?(String) && suffix.instance_of?(String) && ($,).nil?
    if reusable && slot[0].equal?(formatter) && slot[1] == prefix && slot[4] &&
        segment == slot[2] && segment.encoding == slot[2].encoding &&
        suffix == slot[3] && suffix.encoding == slot[3].encoding
      puts "Ibis row path hit" if TRACE
      return slot[4].dup
    end
    parts[index], parts[child] = segment, suffix
    result = parts.join
    if reusable
      slot.replace([formatter, prefix, segment.dup, suffix.dup, result.dup])
    else
      slot[4] = nil
    end
    result
  end
end
