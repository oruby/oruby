module ORuby
  module Rack
    # The routes of a Rails application that Rails itself answers, the same
    # way every time: the health check and fixed redirects. None when
    # anything of the application's own could take part (simple_routes.go).
    module SimpleRoutes
      MIDDLEWARE = %w[
        ActionDispatch::HostAuthorization ActionDispatch::AssumeSSL ActionDispatch::SSL Rack::Sendfile
        ActionDispatch::Static Propshaft::Server ActionDispatch::Executor ActiveSupport::Cache::Strategy::LocalCache ActiveSupport::Cache::Strategy::LocalCache::Middleware
        Rack::Runtime Rack::MethodOverride ActionDispatch::RequestId ActionDispatch::RemoteIp
        Propshaft::QuietAssets Rails::Rack::SilenceRequest Rails::Rack::Logger ActionDispatch::ShowExceptions
        ActionDispatch::DebugExceptions ActionDispatch::Callbacks ActiveRecord::Migration::CheckPending
        ActionDispatch::Cookies ActionDispatch::Session::CookieStore ActionDispatch::Flash
        ActionDispatch::ContentSecurityPolicy::Middleware ActionDispatch::PermissionsPolicy::Middleware
        Rack::Head Rack::ConditionalGet Rack::ETag Rack::TempfileReaper
      ]

      REDIRECT = %r{\A(?:https?://[A-Za-z0-9.\-]+(?::\d+)?)?/[A-Za-z0-9/_.\-]*\z}

      class << self
        # The paths, separated by spaces, or a line that says why there are
        # none. ignored: names of middleware with no part in the answers.
        def find(ignored)
          paths, why = look(ignored.split(","))
          paths.empty? ? "\n#{why}" : paths.join(" ")
        end

        def look(ignored)
          return [[], "not a Rails application"] unless defined?(::Rails) && ::Rails.respond_to?(:application) && (app = ::Rails.application)
          own = app.middleware.map { |m| m.klass.is_a?(Module) ? m.klass.name.to_s : m.klass.class.name.to_s } - MIDDLEWARE - ignored
          return [[], "middleware #{own.join(", ")}"] unless own.empty?
          chains = [app.executor._run_callbacks, app.executor._complete_callbacks, ::ActionDispatch::Callbacks._call_callbacks]
          return [[], "callbacks of the executor"] unless chains.all? { |chain| from_gems?(chain, nil) }

          router = app.routes.router
          quiet = app.config.respond_to?(:silence_healthcheck_path) ? app.config.silence_healthcheck_path : nil
          logs = ::Rails.logger.nil? || ::Rails.logger.info?
          paths = app.routes.routes.filter_map do |route|
            path = route.path.spec.to_s.delete_suffix("(.:format)")
            next if path.match?(/[:*()]/) || !path.start_with?("/") || (logs && path != quiet)
            next unless route.path.anchored && route.verb == "GET" && constant?(route)
            path if first?(router, route, path)
          end
          [paths, "no such routes"]
        rescue StandardError => e
          [[], "#{e.class}: #{e.message}"]
        end

        private
          def constant?(route)
            return false unless (route.constraints.keys - [:request_method]).empty?
            app = route.app
            app = app.app if app.instance_of?(::ActionDispatch::Routing::Mapper::Constraints) && app.constraints.empty?
            case app
            when ::ActionDispatch::Routing::PathRedirect
              app.instance_of?(::ActionDispatch::Routing::PathRedirect) && app.block.is_a?(String) && REDIRECT.match?(app.block)
            when ::ActionDispatch::Routing::RouteSet::Dispatcher
              route.defaults[:controller] == "rails/health" && route.defaults[:action] == "show" && health?
            else
              false
            end
          end

          def health?
            return @health unless @health.nil?
            health = ::Rails::HealthController
            @health = health.instance_methods(false) == [:show] && from_gem?(health.instance_method(:show)) &&
              health.superclass == ::ActionController::Base && from_gems?(health._process_action_callbacks, health)
          end

          def from_gems?(chain, controller)
            chain.all? do |callback|
              filter = callback.filter
              case filter
              when Symbol then controller && from_gem?(controller.instance_method(filter))
              when Proc then from_gem?(filter)
              else
                hook = filter.respond_to?(:hook) ? filter.hook : nil
                hook.respond_to?(:run) && hook.respond_to?(:complete) && from_gem?(hook.method(:run)) && from_gem?(hook.method(:complete))
              end
            end
          end

          def from_gem?(code)
            path = code&.source_location&.first.to_s
            path.include?("/gems/") && !path.start_with?("#{::Rails.root}/app/", "#{::Rails.root}/config/", "#{::Rails.root}/lib/")
          end

          # No route declared before this one may take the path.
          def first?(router, route, path)
            env = { "REQUEST_METHOD" => "GET", "PATH_INFO" => path, "SCRIPT_NAME" => "", "QUERY_STRING" => "", "HTTP_HOST" => "localhost",
                    "SERVER_NAME" => "localhost", "SERVER_PORT" => "80", "rack.url_scheme" => "http" }
            router.recognize(::ActionDispatch::Request.new(env)) { |found, _| return found.equal?(route) }
            false
          end
      end
    end
  end
end
