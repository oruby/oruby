# Docker test image only (not in ../ducien): EXTRA_HOSTS="localhost,127.0.0.1"
ENV.fetch("EXTRA_HOSTS", "").split(",").map(&:strip).reject(&:empty?).each do |h|
  Rails.application.config.hosts << h
end
# Plain-HTTP browser testing: ASSUME_SSL=0 stops redirects and secure cookies to https://
Rails.application.config.assume_ssl = false if ENV["ASSUME_SSL"] == "0"
