# Makes the site and vendor library directories of the oruby running this
# (RbConfig of its prefix), empty, as MRI's install does: they are on the
# default $LOAD_PATH, and code takes File.realdirpath of them (RubyGems,
# setup-ruby, ruby/spec on Windows).
#   bin/oruby scripts/make_site_dirs.rb
require "rbconfig"
require "fileutils"

%w[sitelibdir sitearchdir vendorlibdir vendorarchdir].each do |key|
  dir = RbConfig::CONFIG[key]
  next if dir.nil? || dir.empty? || File.directory?(dir)
  FileUtils.mkdir_p(dir)
end
