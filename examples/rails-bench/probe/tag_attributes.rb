# Mount as a Rails initializer to exercise Delete link attributes and escaping.
ActionView::Helpers::UrlHelper.prepend(Module.new do
  def link_to(name = nil, options = nil, html_options = nil, &block)
    if name == "Delete"
      html_options = html_options.merge(data: { turbo_method: :patch, turbo_confirm: 'Say "yes" & <ok>' })
    end
    super(name, options, html_options, &block)
  end
end)

ActionView::Helpers::TagHelper::TagBuilder.prepend(Module.new do
  private

  def prefix_tag_option(prefix, key, value, escape)
    value = "Override #{value}" if key.to_s == "turbo_confirm"
    super(prefix, key, value, escape)
  end
end)
