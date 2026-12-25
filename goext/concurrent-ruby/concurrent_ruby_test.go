//go:build !oruby_pure

package concurrentruby_test

import (
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/stdlib"
	_ "github.com/oruby/oruby/goext/concurrent-ruby"
)

func TestConcurrentRuby(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	_, err := mrb.Eval(`
		require "concurrent"
		require "concurrent-ruby"
		require "concurrent/map"

		# AtomicFixnum
		af = Concurrent::AtomicFixnum.new(10)
		raise "af init" unless af.value == 10
		raise "af inc" unless af.increment(5) == 15
		raise "af dec" unless af.decrement(3) == 12
		raise "af cas fail" if af.compare_and_set(99, 100)
		raise "af cas ok" unless af.compare_and_set(12, 42)
		raise "af update" unless af.update { |v| v * 2 } == 84

		# AtomicBoolean
		ab = Concurrent::AtomicBoolean.new(false)
		raise "ab false?" unless ab.false? && !ab.true?
		raise "ab make_true" unless ab.make_true
		raise "ab make_true 2" if ab.make_true
		raise "ab make_false" unless ab.make_false

		# AtomicReference + GC stress
		ar = Concurrent::AtomicReference.new("hello")
		GC.start
		raise "ar get" unless ar.get == "hello"
		world = String.new("world")
		old = ar.get_and_set(world)
		raise "ar swap" unless old == "hello" && ar.value.equal?(world)
		raise "ar distinct string cas" if ar.compare_and_set(world.dup, "wrong")
		raise "ar cas" unless ar.compare_and_set(world, "oruby")
		ar.update { |v| v + "!" }
		GC.start
		raise "ar update" unless ar.get == "oruby!"

		# Concurrent::Map + re-entrant compute_if_absent + GC
		m = Concurrent::Map.new
		m["a"] = 1
		m[:b] = "two"
		GC.start
		raise "map []" unless m["a"] == 1 && m[:b] == "two"
		raise "map fetch" unless m.fetch("missing", 99) == 99
		raise "map put_if_absent" unless m.put_if_absent("a", 2) == 1
		raise "map put_if_absent new" unless m.put_if_absent("c", 3).nil? && m["c"] == 3
		v = m.compute_if_absent("nested") do
			m["inner"] = 42
			100
		end
		raise "map compute_if_absent" unless v == 100 && m["inner"] == 42
		raise "map delete_pair" unless m.delete_pair("a", 1) && !m.key?("a")

		# ThreadLocalVar across threads + bind exception safety
		tlv = Concurrent::ThreadLocalVar.new("default")
		raise "tlv default" unless tlv.value == "default"
		begin
			tlv.bind("bound") do
				raise "tlv bound" unless tlv.value == "bound"
				raise "boom"
			end
		rescue RuntimeError
		end
		raise "tlv restore" unless tlv.value == "default"

		t_val = nil
		th = Thread.new do
			tlv.value = "child"
			t_val = tlv.value
		end
		th.join
		raise "tlv thread" unless t_val == "child" && tlv.value == "default"

		# ReadWriteLock across threads
		rw = Concurrent::ReadWriteLock.new
		shared = []
		writers = (0..3).map do |i|
			Thread.new do
				rw.with_write_lock { shared << i }
			end
		end
		writers.each(&:join)
		raise "rw write" unless shared.sort == [0, 1, 2, 3]
		r_sum = rw.with_read_lock { shared.sum }
		raise "rw read" unless r_sum == 6
	`)
	if err != nil {
		t.Fatalf("concurrent-ruby Ruby test failed: %v", err)
	}
}

func TestConcurrentRubyMapContention(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	mrb.EnableGoFibers()

	_, err := mrb.Eval(`
		require "concurrent-ruby"

		map = Concurrent::Map.new
		calls = []
		initializer = Fiber.new do
			map.compute_if_absent(:fiber) do
				calls << :fiber
				Fiber.yield :paused
				:first
			end
		end
		raise "initializer did not suspend" unless initializer.resume == :paused
		begin
			map.compute_if_absent(:fiber) { calls << :second; :second }
			raise "competing fiber did not raise ThreadError"
		rescue ThreadError
		end
		raise "fiber result" unless initializer.resume == :first
		raise "fiber initialized twice" unless map.compute_if_absent(:fiber) { :wrong } == :first
		raise "competing fiber ran the initializer" unless calls == [:fiber]

		begin
			map.compute_if_absent(:recursive) do
				map.compute_if_absent(:recursive) { raise "recursive initializer ran" }
			end
			raise "recursive initializer did not raise ThreadError"
		rescue ThreadError
		end
		raise "recursive failure left key reserved" unless map.compute_if_absent(:recursive) { :ok } == :ok

		entered = Queue.new
		release = Queue.new
		attempted = Queue.new
		owner = Thread.new do
			map.compute_if_absent(:thread) do
				calls << :thread
				entered << true
				release.pop
				nil
			end
		end
		entered.pop
		waiter = Thread.new do
			attempted << true
			map.compute_if_absent(:thread) { calls << :waiter; :wrong }
		end
		attempted.pop
		Thread.pass while waiter.status == "run"
		waiting = waiter.status == "sleep"
		release << true
		raise "competing thread did not wait" unless waiting
		raise "second thread did not receive stored nil" unless owner.value.nil? && waiter.value.nil? && map.key?(:thread)
		raise "competing thread ran initializer" unless calls == [:fiber, :thread]

		first = Thread.new do
			begin
				map.compute_if_absent(:retry) do
					entered << true
					release.pop
					raise "initializer failed"
				end
			rescue RuntimeError => e
				raise unless e.message == "initializer failed"
			end
		end
		entered.pop
		retry_thread = Thread.new do
			attempted << true
			map.compute_if_absent(:retry) { :recovered }
		end
		attempted.pop
		Thread.pass while retry_thread.status == "run"
		release << true
		first.join
		raise "waiting initializer could not retry" unless retry_thread.value == :recovered

		require "timeout"
		owner = Thread.new do
			map.compute_if_absent(:timeout) do
				entered << true
				release.pop
				:finished
			end
		end
		entered.pop
		begin
			Timeout.timeout(0.02) do
				map.compute_if_absent(:timeout) { raise "timed wait ran initializer" }
			end
			raise "competing wait did not time out"
		rescue Timeout::Error
		ensure
			release << true
		end
		raise "timed wait disturbed owner" unless owner.value == :finished
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentRubyAtomicReferenceCAS(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	mrb.EnableGoFibers()

	_, err := mrb.Eval(`
		require "concurrent-ruby"
		ref = Concurrent::AtomicReference.new
		value = Object.new
		value.define_singleton_method(:==) { |_| ref.get; raise "CAS invoked user equality" }
		ref.set(value)
		raise "CAS compared distinct objects by value" if ref.compare_and_set(Object.new, :wrong)
		raise "CAS failed for identical objects" unless ref.compare_and_set(value, 1)
		raise "CAS failed for equivalent numbers" unless ref.compare_and_set(1.0, 2)
		ref.set(0.0 / 0.0)
		raise "CAS failed for NaN" unless ref.compare_and_set(0.0 / 0.0, :ok)

		original = String.new("value")
		ref.set(original)
		calls = 0
		updater = Fiber.new do
			ref.update do |current|
				calls += 1
				Fiber.yield :paused if calls == 1
				current + "!"
			end
		end
		raise "updater did not suspend" unless updater.resume == :paused
		ref.set(original.dup)
		GC.start
		raise "update missed distinct equal replacement" unless updater.resume == "value!" && calls == 2
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentRubyReleasedReferences(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	_, err := mrb.Eval(`
		require "concurrent-ruby"
		def fill_map(map, weak)
			weak[:overwritten] = old = Object.new
			weak[:current] = new_value = Object.new
			map[:replace] = old
			map[:replace] = new_value
			weak[:deleted_key] = slow_key = Object.new
			weak[:deleted_value] = value = Object.new
			map[slow_key] = value
			map.delete(slow_key)
			nil
		end

		def set_locals(local, weak)
			weak[:local_old] = old = Object.new
			local.value = old
			weak[:local_current] = current = Object.new
			local.value = current
			weak[:bound] = bound = Object.new
			local.bind(bound) do
				GC.start
				raise "temporary value lost" unless local.value.equal?(bound)
			end
			nil
		end

		def drop_local(weak)
			discarded = Concurrent::ThreadLocalVar.new
			discarded.value = weak[:discarded_local] = Object.new
			nil
		end

		map = Concurrent::Map.new
		weak = ObjectSpace::WeakMap.new
		fill_map(map, weak)
		local = Concurrent::ThreadLocalVar.new
		set_locals(local, weak)
		drop_local(weak)
		child = Thread.new do
			weak[:finished_thread] = v = Object.new
			local.value = v
			nil
		end
		child.join
		3.times { GC.start }
		[:overwritten, :deleted_key, :deleted_value, :local_old, :bound, :discarded_local, :finished_thread].each do |key|
			raise "retained #{key}" unless weak[key].nil?
		end
		raise "lost live map value" unless weak[:current] && map[:replace].equal?(weak[:current])
		raise "lost restored local" unless weak[:local_current] && local.value.equal?(weak[:local_current])
		raise "child was not kept alive for this test" if child.alive?

		def fill_snapshot_map(map)
			map[:a] = String.new("first")
			map[:b] = String.new("second")
		end
		map.clear
		fill_snapshot_map(map)
		seen = []
		map.each_pair do |_, value|
			map.clear
			GC.start
			seen << value
		end
		raise "iteration lost rooted snapshot" unless seen.sort == ["first", "second"]
	`)
	if err != nil {
		t.Fatal(err)
	}
}
