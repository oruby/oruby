# Mount as a Rails initializer for the single-client seeded GET /posts benchmark.
module LinkProfile
  KIND = ENV.fetch("LINK_PROFILE")
  FIRST = 52 # After the correctness request and 50 warm-ups.
  PAGES = 200
  @pages = 0
  @samples = Hash.new { |hash, key| hash[key] = [0, 0] }

  def self.page
    @pages += 1
    @active = @pages >= FIRST && @pages < FIRST + PAGES
    yield
  ensure
    @active = false
    if @pages == FIRST + PAGES - 1
      @samples.each do |key, (calls, ns)|
        puts "LINK_PROFILE #{KIND} #{key} calls=#{calls} ns=#{ns} pages=#{PAGES}"
      end
    end
  end

  def self.active? = @active

  def self.bucket(label)
    case label
    when "Edit" then :edit
    when "Delete" then :delete
    when "Home", "New post", "All posts" then :fixed
    else :title
    end
  end

  def self.measure(key)
    start = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond)
    value = yield
    elapsed = Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond) - start
    sample = @samples[key]
    sample[0] += 1
    sample[1] += elapsed
    value
  end
end

ActionController::Base.around_action { |_controller, action| LinkProfile.page { action.call } }

case LinkProfile::KIND
when "link_to", "url_target"
  method = LinkProfile::KIND.to_sym
  wrapper = Module.new do
    define_method(method) do |label, *args, &block|
      return super(label, *args, &block) unless LinkProfile.active?
      LinkProfile.measure(LinkProfile.bucket(label)) { super(label, *args, &block) }
    end
    private method if method == :url_target
  end
  ActionView::Helpers::UrlHelper.prepend(wrapper)
when "content_tag"
  ActionView::Helpers::TagHelper.prepend(Module.new do
    def content_tag(name, label = nil, *args, &block)
      return super unless name == "a" && LinkProfile.active?
      LinkProfile.measure(LinkProfile.bucket(label)) { super }
    end
  end)
when "named_path"
  ActionDispatch::Routing::RouteSet::NamedRouteCollection::UrlHelper::OptimizedUrlHelper.prepend(Module.new do
    def call(target, method_name, args, options, strategy)
      return super unless LinkProfile.active?
      LinkProfile.measure(method_name) { super }
    end
  end)
else
  raise "unknown LINK_PROFILE: #{LinkProfile::KIND}"
end
