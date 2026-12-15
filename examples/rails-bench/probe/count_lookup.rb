# Mutate the second row after the first row populated the Rails query cache.
module CountLookupProbe
  def link_to(label = nil, target = nil, *args, &block)
    if ENV["COUNT_LOOKUP_CASE"] == "zero" && target.is_a?(Post)
      if label == "Post number 1" && !Thread.current[:ibis_probe_zero_seeded]
        Comment.where(post_id: 2).delete_all
        Thread.current[:ibis_probe_zero_seeded] = true
      elsif target.id == 2
        loaded = target.association(:comments).loaded?
        raise "zero count association already loaded" if label == "Post number 2" && loaded
        raise "zero count did not mark association loaded" if label == "Delete" && !loaded
      end
    end
    if label == "Post number 2" && target.is_a?(Post)
      case ENV.fetch("COUNT_LOOKUP_CASE")
      when "write"
        Comment.where(post_id: target.id).delete_all
      when "loaded"
        target.comments.load_target
        target.association(:comments).target.pop
      when "unsaved"
        target.comments.build(body: "unsaved")
      when "uncached"
        target.comments.define_singleton_method(:size) do
          Comment.uncached { super() }
        end
      when "clear"
        Comment.connection_pool.clear_query_cache
      when "current_scope"
        target.comments.define_singleton_method(:size) do
          Comment.where(body: "absent").scoping(all_queries: true) { super() }
        end
      when "count_records"
        target.association(:comments).define_singleton_method(:count_records) { 37 }
      when "reader"
        target.define_singleton_method(:comments) { Array.new(37) }
      when "scope"
        target.define_singleton_method(:comments) { super().where(body: "absent") }
      end
    end
    super
  end
end

ActionView::Base.prepend(CountLookupProbe)
if defined?(IbisCountLookup)
  ActiveSupport.on_load(:active_record_sqlite3adapter) do
    prepend(Module.new do
      private

      def lookup_sql_cache(sql, name, binds)
        result = super
        puts "Count lookup hit" if result && Thread.current[IbisCountLookup::SLOT]
        result
      end
    end)
  end
end

if defined?(IbisSizeLookup)
  IbisSizeLookup.prepend(Module.new do
    def positive_size(association)
      count = super
      puts "Size lookup hit" if count
      count
    end
  end)
end
