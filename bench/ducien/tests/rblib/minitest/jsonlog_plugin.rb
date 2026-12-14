# Minitest loads this plugin from the load path (run.sh: RUBYOPT=-I).
require_relative "../../json_reporter"
require_relative "../../browser_debug" if ENV["BROWSER_DEBUG"]
