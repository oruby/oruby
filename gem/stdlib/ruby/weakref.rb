require "delegate"

class WeakRef < Delegator
  VERSION = "0.1.3"
  REFERENTS = ::ObjectSpace::WeakMap.new
  private_constant :REFERENTS

  class RefError < StandardError; end

  def __getobj__
    referent = REFERENTS[self]
    # nil.equal?: no method call on the referent (a BasicObject has no
    # nil?, and one it defines must not run), as MRI's weakref
    return referent unless nil.equal?(referent)
    return nil if REFERENTS.key?(self)
    return yield if block_given?

    raise RefError, "Invalid Reference - probably recycled"
  end

  def __setobj__(obj)
    REFERENTS[self] = obj
  end

  def weakref_alive?
    REFERENTS.key?(self)
  end
end
