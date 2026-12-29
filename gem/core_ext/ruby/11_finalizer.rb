module ObjectSpace
  @finalizers = {}

  def self.define_finalizer(obj, callable = nil, &block)
    callable ||= block
    raise ArgumentError, "callable or block required" if callable.nil? || !callable.respond_to?(:call)
    case obj
    when Symbol, Numeric, true, false, nil
      raise ArgumentError, "cannot define finalizer on #{obj.class}"
    end

    warn_self = false
    if callable.is_a?(Method) && callable.receiver.equal?(obj)
      warn_self = true
    elsif callable.is_a?(Proc)
      caller_recv = _caller_receiver rescue nil
      if caller_recv && caller_recv.equal?(obj)
        warn_self = true
      end
    end
    warn "warning: finalizer references object to be finalized" if warn_self

    id = obj.object_id
    @finalizers[id] ||= []
    existing = @finalizers[id].find { |f| f == callable }
    if existing
      return [0, existing]
    end

    @finalizers[id] << callable
    [0, callable]
  end

  def self.undefine_finalizer(obj)
    raise FrozenError, "can't modify frozen #{obj.class}" if obj.frozen?
    @finalizers.delete(obj.object_id)
    obj
  end

  def self._finalizers
    @finalizers ||= {}
  end

  def self._run_finalizers
    return unless @finalizers
    until @finalizers.empty?
      keys = @finalizers.keys
      keys.each do |k|
        procs = @finalizers.delete(k) || []
        procs.each do |pr|
          begin
            pr.call(k)
          rescue SystemExit
          rescue Exception => e
            warn "warning: Exception in finalizer: #{e.message} (#{e.class})" unless $VERBOSE.nil?
          end
        end
      end
    end
  end
end

at_exit { ObjectSpace._run_finalizers }

# in Kernel, as MRI: Delegator, a BasicObject, includes a copy of it
module Kernel
  alias __orig_dup__ dup
  private :__orig_dup__
  def dup
    copy = __orig_dup__
    if !equal?(copy) && (fins = ObjectSpace._finalizers[object_id])
      fins.each { |f| ObjectSpace.define_finalizer(copy, f) }
    end
    copy
  end

  alias __orig_clone__ clone
  private :__orig_clone__
  def clone(freeze: nil)
    if Numeric === self
      unless freeze.nil? || true.equal?(freeze) || false.equal?(freeze)
        raise ArgumentError, "unexpected value for freeze: #{Kernel.__cname(freeze)}"
      end
      raise ArgumentError, "can't unfreeze #{Kernel.__cname(self)}" if false.equal?(freeze)
      return self
    end
    copy = freeze.nil? ? __orig_clone__ : __orig_clone__(freeze: freeze)
    if !equal?(copy) && (fins = ObjectSpace._finalizers[object_id])
      fins.each { |f| ObjectSpace.define_finalizer(copy, f) }
    end
    copy
  end
end
