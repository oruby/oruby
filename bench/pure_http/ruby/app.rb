require_relative "helper"
require "json"
require "digest"

def handle_request(method, path, id)
  JSON.generate(PureHTTP.build_payload(method, path, id))
end
