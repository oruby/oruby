# Entry of the Ducien test binary (bench/ducien/tests): runs what bin/rails
# would (`ducien-test test test/models`, `ducien-test db:test:prepare`).
# The app and its tests are in the binary, under __dir__; the working
# directory is the app copy on disk, where tmp/, log/ and storage/ live.
APP_PATH = File.expand_path("config/application", __dir__)
require_relative "config/boot"

require "rake"
bundled_rakefile = File.expand_path("Rakefile", __dir__)
Rake::Application.prepend(Module.new do
  define_method(:find_rakefile_location) { super() || [bundled_rakefile, Dir.pwd] }
end)

if ARGV.first == "test"
  # test paths name the bundled tests, not the working directory's
  ARGV[1..] = ARGV[1..].map { |a| a.start_with?("test/") || a == "test" ? File.join(__dir__, a) : a }
  require_relative "json_reporter"
  require_relative "browser_debug" if ENV["BROWSER_DEBUG"]

  # System tests attach fixture files (attach_file Rails.root.join(...)):
  # Chrome reads them by path, and a bundled file has none on disk, so a
  # copy under the working directory's tmp/ is what it gets.
  module IbisExternalFiles
    def select_file(value)
      super(Array(value).map do |path|
        next path unless path.to_s.start_with?("/@orb/")
        copy = File.join(Dir.pwd, "tmp", "ibis-files", path.to_s.delete_prefix("/@orb/"))
        FileUtils.mkdir_p(File.dirname(copy))
        File.binwrite(copy, File.binread(path))
        copy
      end)
    end
  end
  module Ferrum
    class Node
      prepend IbisExternalFiles
    end
  end
end

begin
  require "rails/commands"
rescue SystemExit
  raise
rescue Exception => e
  # the error with its backtrace, as MRI prints an uncaught one
  warn e.full_message(highlight: false)
  exit 1
end
