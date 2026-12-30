# frozen_string_literal: true

# Ruby 4.1.0's weakref.rb without its documentation:
# scripts/gen_release_libs.rb writes this file.
require "delegate"

class WeakRef < Delegator

  VERSION = "0.1.4"

  class RefError < StandardError
  end

  @@__map = ::ObjectSpace::WeakMap.new

  def initialize(orig)
    case orig
    when true, false, nil
      @delegate_sd_obj = orig
    else
      @@__map[self] = orig
    end
    super
  end

  def __getobj__(&_block)
    @@__map[self] or defined?(@delegate_sd_obj) ? @delegate_sd_obj :
      Kernel::raise(RefError, "Invalid Reference - probably recycled", Kernel::caller(2))
  end

  def __setobj__(obj)
  end

  def weakref_alive?
    @@__map.key?(self) or defined?(@delegate_sd_obj)
  end
end
