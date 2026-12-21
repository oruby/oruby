# frozen_string_literal: true
# Auto-loaded via RUBYOPT="-r..." by `ibis-verify -cmd` when IBIS_TEST_URL is set.
# Forwards Rails ActionDispatch::IntegrationTest (and Capybara) requests over
# HTTP to the live compiled Ibis executable without modifying the user's app.

if ENV["IBIS_TEST_URL"] && !ENV["IBIS_TEST_URL"].empty?
  require "net/http"
  require "uri"

  class IbisTestProxy
    def initialize(base_url)
      @base = URI.parse(base_url.to_s.sub(%r{/+\z}, ""))
    end

    def call(env)
      method = env["REQUEST_METHOD"].to_s.upcase
      path = env["PATH_INFO"].to_s
      path = "/" if path.empty?
      qs = env["QUERY_STRING"].to_s
      target = qs.empty? ? "#{@base}#{path}" : "#{@base}#{path}?#{qs}"
      uri = URI.parse(target)

      req_class = case method
      when "GET"    then Net::HTTP::Get
      when "HEAD"   then Net::HTTP::Head
      when "POST"   then Net::HTTP::Post
      when "PUT"    then Net::HTTP::Put
      when "PATCH"  then Net::HTTP::Patch
      when "DELETE" then Net::HTTP::Delete
      else Net::HTTP::Get
      end

      req = req_class.new(uri.request_uri)
      env.each do |k, v|
        next unless k.start_with?("HTTP_")
        header = k.delete_prefix("HTTP_").split("_").map(&:capitalize).join("-")
        req[header] = v.to_s
      end
      if env["CONTENT_TYPE"] && !env["CONTENT_TYPE"].empty?
        req["Content-Type"] = env["CONTENT_TYPE"]
      end
      if env["rack.input"]
        body = env["rack.input"].read
        env["rack.input"].rewind if env["rack.input"].respond_to?(:rewind)
        req.body = body if body && !body.empty?
      end

      resp = Net::HTTP.start(uri.host, uri.port, use_ssl: uri.scheme == "https") do |http|
        http.request(req)
      end

      headers = {}
      resp.each_header do |k, v|
        lk = k.downcase
        next if lk == "transfer-encoding" || lk == "set-cookie"
        headers[lk] = v
      end
      cookies = resp.get_fields("set-cookie")
      headers["set-cookie"] = cookies if cookies && !cookies.empty?

      [resp.code.to_i, headers, [resp.body.to_s]]
    end
  end

  if defined?(ActiveSupport) && ActiveSupport.respond_to?(:on_load)
    module IbisIntegrationProxyApp
      def app
        @ibis_test_proxy ||= IbisTestProxy.new(ENV["IBIS_TEST_URL"])
      end
    end

    ActiveSupport.on_load(:action_dispatch_integration_test) do
      prepend IbisIntegrationProxyApp
    end
  end

  if defined?(Capybara)
    Capybara.run_server = false
    Capybara.app_host = ENV["IBIS_TEST_URL"]
  end
end
