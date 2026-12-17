require "monitor"
require "concurrent/collection/map/non_concurrent_map_backend"

module Concurrent
  module Collection
    class SynchronizedMapBackend < NonConcurrentMapBackend
      MISSING = Object.new.freeze
      private_constant :MISSING

      def initialize(*args, &block)
        super
        @monitor = Monitor.new
      end

      def compute_if_absent(key)
        if !MISSING.equal?(stored_value = @backend.fetch(key, MISSING))
          stored_value
        else
          @monitor.synchronize { super }
        end
      end

      def []=(key, value)
        @monitor.synchronize { super }
      end

      def compute_if_present(key)
        @monitor.synchronize { super }
      end

      def compute(key)
        @monitor.synchronize { super }
      end

      def merge_pair(key, value)
        @monitor.synchronize { super }
      end

      def replace_pair(key, old_value, new_value)
        @monitor.synchronize { super }
      end

      def replace_if_exists(key, new_value)
        @monitor.synchronize { super }
      end

      def get_and_set(key, value)
        @monitor.synchronize { super }
      end

      def clear
        @monitor.synchronize { super }
      end

      def initialize_copy(other)
        super
        @monitor = Monitor.new
      end
    end
  end
end
