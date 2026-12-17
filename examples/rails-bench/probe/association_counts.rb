# One timed boundary per process, with only the selected render site active.
module IbisCountProbe
  CLOCK = Process::CLOCK_MONOTONIC
  KIND = ENV.fetch("PROFILE_KIND")
  # bench.rb makes one correctness request, then warms the route 50 times.
  FIRST = 52
  FINISH = FIRST + 200
  def self.timed(first)
    start = Process.clock_gettime(CLOCK, :nanosecond)
    value = yield
    elapsed = Process.clock_gettime(CLOCK, :nanosecond) - start
    index = first ? 0 : 1
    @calls[index] += 1
    @ns[index] += elapsed
    value
  end

  def self.install(klass, method)
    wrapper = Module.new do
      define_method(method) do |*args, **kwargs, &block|
        slot = Thread.current[:ibis_count_probe]
        if slot
          IbisCountProbe.timed(slot == :first) { super(*args, **kwargs, &block) }
        else
          super(*args, **kwargs, &block)
        end
      end
    end
    klass.prepend(wrapper)
  end

  @calls = [0, 0]
  @ns = [0, 0]
  def self.report
    puts "COUNT_PROFILE #{KIND} first_calls=#{@calls[0]} first_ns=#{@ns[0]} later_calls=#{@calls[1]} later_ns=#{@ns[1]}"
    @calls = [0, 0]
    @ns = [0, 0]
  end

  module Site
    def read(relation, owner, name, &block)
      first = relation.records.first.equal?(owner)
      if first
        @probe_requests = (@probe_requests || 0) + 1
        IbisCountProbe.report if @probe_requests == IbisCountProbe::FINISH
      end
      return super unless @probe_requests.between?(IbisCountProbe::FIRST, IbisCountProbe::FINISH - 1)
      if IbisCountProbe::KIND == "site"
        return IbisCountProbe.timed(first) { super }
      end
      Thread.current[:ibis_count_probe] = first ? :first : :later
      begin
        super
      ensure
        Thread.current[:ibis_count_probe] = nil
      end
    end
  end
end

IbisAssociationCounts.singleton_class.prepend(IbisCountProbe::Site)
case IbisCountProbe::KIND
when "size"
  IbisCountProbe.install(ActiveRecord::Associations::CollectionProxy, :size)
when "calculate"
  IbisCountProbe.install(ActiveRecord::Relation, :calculate)
when "cache"
  ActiveSupport.on_load(:active_record_sqlite3adapter) { IbisCountProbe.install(self, :cache_sql) }
end
