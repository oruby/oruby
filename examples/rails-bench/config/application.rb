require "rails"
require "active_record/railtie"
require "action_controller/railtie"
require "action_view/railtie"

module Bench
  class Application < Rails::Application
    config.load_defaults 8.1
    config.eager_load = ENV["BENCH_EAGER_LOAD"] == "1"
    config.secret_key_base = "rails-bench-" * 8
    config.logger = Logger.new(nil)
    config.log_level = :fatal
    config.hosts.clear
    config.action_dispatch.show_exceptions = :none
    config.action_controller.allow_forgery_protection = false
    config.active_record.maintain_test_schema = false
  end
end
