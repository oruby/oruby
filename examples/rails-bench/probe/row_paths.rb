# Install only in a verification process. Change one routing input between
# the title and Delete links to the same Post, then compare the complete page.
module RowPathProbe
  def link_to(name = nil, options = nil, *args, &block)
    if options.is_a?(Post)
      case ENV["ROW_PATH_CASE"]
      when "options"
        unless singleton_methods(false).include?(:url_options)
          define_singleton_method(:url_options) do
            value = super()
            @probe_delete ? value.merge(trailing_slash: true) : value
          end
        end
      when "param"
        options.define_singleton_method(:to_param) { @probe_slug } unless options.instance_variable_defined?(:@probe_slug)
        options.instance_variable_set(:@probe_slug, "#{options.id}-#{name == 'Delete' ? 'second' : 'first'}")
      when "helper"
        if name == "Delete" && !singleton_methods(false).include?(:post_path)
          define_singleton_method(:post_path) do |record, *rest|
            @probe_delete ? "/custom/#{record.id}" : super(record, *rest)
          end
        end
      end
    end
    old = @probe_delete
    begin
      @probe_delete = name == "Delete"
      super
    ensure
      @probe_delete = old
    end
  end

end
ActionView::Base.prepend(RowPathProbe)
