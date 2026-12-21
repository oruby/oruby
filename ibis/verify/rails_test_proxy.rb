# frozen_string_literal: true
# Auto-loaded via RUBYOPT="-r..." by `ibis-verify -cmd` when IBIS_TEST_URL is set.
# Forwards Rails ActionDispatch::IntegrationTest (and Capybara) requests over
# HTTP to the live compiled Ibis executable without modifying the user's app.

if ENV["IBIS_TEST_URL"] && !ENV["IBIS_TEST_URL"].empty?
  class IbisTestProxy
    def initialize(base_url, real_app = nil)
      require "net/http"
      require "uri"
      @base = URI.parse(base_url.to_s.sub(%r{/+\z}, ""))
      @real_app = real_app
    end

    def method_missing(name, *args, &block)
      return @real_app.public_send(name, *args, &block) if @real_app&.respond_to?(name)

      super
    end

    def respond_to_missing?(name, include_private = false)
      (@real_app&.respond_to?(name, include_private)) || super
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
      if (!req["Host"] || req["Host"].empty?) && env["SERVER_NAME"] && !env["SERVER_NAME"].empty?
        host = env["SERVER_NAME"].to_s
        port = env["SERVER_PORT"].to_s
        req["Host"] = (port.empty? || port == "80" || port == "443") ? host : "#{host}:#{port}"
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
      if defined?(ActiveRecord::Base) && ActiveRecord::Base.respond_to?(:clear_query_caches_for_current_thread)
        ActiveRecord::Base.clear_query_caches_for_current_thread
      end

      headers = {}
      resp.each_header do |k, v|
        lk = k.downcase
        next if lk == "transfer-encoding" || lk == "set-cookie"
        headers[lk] = v
      end
      cookies = resp.get_fields("set-cookie")
      headers["set-cookie"] = cookies if cookies && !cookies.empty?

      body_str = resp.body.to_s
      ct = headers["content-type"].to_s.downcase
      if ct.include?("charset=utf-8") || ct.include?("text/") || ct.include?("application/json")
        body_str = body_str.dup.force_encoding(Encoding::UTF_8)
      end

      [resp.code.to_i, headers, [body_str]]
    end
  end

  module IbisIntegrationProxyApp
    def app
      @ibis_test_proxy ||= IbisTestProxy.new(ENV["IBIS_TEST_URL"], super)
    end
  end

  install_hooks = proc do
    if defined?(ActiveSupport) && ActiveSupport.respond_to?(:on_load) && !@ibis_as_hooked
      @ibis_as_hooked = true
      ActiveSupport.on_load(:action_dispatch_integration_test) do
        prepend IbisIntegrationProxyApp
        self.use_transactional_tests = false unless ENV["IBIS_KEEP_TRANSACTIONS"] == "1"
      end
    end
    if defined?(Capybara) && !@ibis_capy_hooked
      @ibis_capy_hooked = true
      Capybara.run_server = false
      Capybara.app_host = ENV["IBIS_TEST_URL"]
    end
  end

  install_hooks.call
  unless @ibis_as_hooked
    tp = TracePoint.new(:end) do
      install_hooks.call
      tp.disable if @ibis_as_hooked && (!defined?(Capybara) || @ibis_capy_hooked)
    end
    tp.enable
  end
end
