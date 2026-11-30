require "bundler/setup"

require_relative "config/application"
require_relative "lib/blog_store"
require_relative "app/controllers/blog_controller"
require_relative "app/controllers/health_controller"
require_relative "app/controllers/posts_controller"
require_relative "app/controllers/comments_controller"

BlogStore.open(ENV.fetch("BLOG_DATABASE", "blog.sqlite3"))
Rails.application.initialize!
require_relative "config/routes"
if ENV["RAILS_RACK_BENCH"] == "1"
  require_relative "bench_rack"
elsif RUBY_ENGINE == "oruby"
  require "oruby/rack"
  Rack::Handler::ORuby.run(Rails.application, Host: "0.0.0.0", Port: 3000)
end
