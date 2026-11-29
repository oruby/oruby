require "rails"
require "action_controller/railtie"

module RailsSmoke
  class Application < Rails::Application
    config.load_defaults 8.1
    config.api_only = true
    config.public_file_server.enabled = false
    config.eager_load = false
    config.secret_key_base = "rails-docker-fixture-" * 4
    config.logger = ActiveSupport::Logger.new($stdout)
    config.log_level = ENV.fetch("RAILS_LOG_LEVEL", "info")
  end
end
