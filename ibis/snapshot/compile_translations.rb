# frozen_string_literal: true

require "json"

specs = JSON.parse(File.read(ARGV.fetch(0)))
result = {}
specs.each do |spec|
  locale = spec.fetch("locale")
  key = spec.fetch("key")
  entry = begin
    value = I18n.translate(key, locale: locale.to_sym, raise: true)
    raise "unsupported translation value" unless value.class == String && !value.include?("%{")
    { value: value }
  rescue StandardError => error
    { value: "", error: "#{error.class}: #{error.message}" }
  end
  (result[locale] ||= {})[key] = entry
end
File.write(ARGV.fetch(1), JSON.generate(result))
