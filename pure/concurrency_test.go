package pure

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestConcurrencyShims(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()

	mrb := Open()
	mrb.SetEvalCompiler(sub)

	v, err := mrb.EvalString(`
		require "thread"
		require "monitor"
		require "concurrent-ruby"

		# Thread locals & inert Thread.new
		Thread.current[:req_id] = "abc"
		raise "thread local" unless Thread.current[:req_id] == "abc" && Thread.current.key?(:req_id)
		Thread.current.thread_variable_set(:tv, 42)
		raise "tvar" unless Thread.current.thread_variable_get(:tv) == 42
		raise "list" unless Thread.list.length == 1 && Thread.main == Thread.current
		t = Thread.new { 123 }
		raise "inert thread" if t.alive?
		raise "join" unless t.join == t

		# Mutex & double-lock ThreadError
		mx = Mutex.new
		raise "locked?" if mx.locked?
		res = mx.synchronize { mx.owned? ? 99 : 0 }
		raise "sync" unless res == 99 && !mx.locked?
		raised = false
		begin
			mx.synchronize { mx.lock }
		rescue ThreadError
			raised = true
		end
		raise "double lock" unless raised && !mx.locked?

		# Queue & SizedQueue
		q = Queue.new
		q << 1 << 2
		raise "q" unless q.size == 2 && q.pop == 1 && q.pop == 2 && q.empty?
		sq = SizedQueue.new(1)
		sq.push(:only)
		raise "sq" unless sq.pop == :only

		# Monitor reentrancy
		mon = Monitor.new
		mres = mon.synchronize { mon.synchronize { mon.mon_owned? ? 7 : 0 } }
		raise "mon" unless mres == 7 && !mon.mon_owned?

		# Concurrent::Map, Hash, Array, Atomics, ThreadLocalVar, RWLock, ProcessorCounter
		raise "ncpu" unless Concurrent.processor_count > 0
		m = Concurrent::Map.new
		m[:a] = 1
		raise "put_if_absent" unless m.put_if_absent(:a, 2) == 1 && m.compute_if_absent(:b) { 10 } == 10

		ab = Concurrent::AtomicBoolean.new(false)
		raise "ab" unless ab.make_true && !ab.make_true && ab.true?

		af = Concurrent::AtomicFixnum.new(10)
		raise "af" unless af.increment(5) == 15 && af.compare_and_set(15, 20) && af.value == 20

		ar = Concurrent::AtomicReference.new("x")
		raise "ar" unless ar.compare_and_set(ar.get, "y") && ar.get == "y"

		tlv = Concurrent::ThreadLocalVar.new(100)
		bound = tlv.bind(200) { tlv.value }
		raise "tlv" unless bound == 200 && tlv.value == 100

		rw = Concurrent::ReentrantReadWriteLock.new
		rwr = rw.with_read_lock { rw.with_write_lock { 55 } }
		raise "rw" unless rwr == 55

		Concurrent.processor_count
	`, "conc.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatalf("concurrency test failed: %v", err)
	}
	if v.Int() != int64(runtime.NumCPU()) {
		t.Fatalf("got %d, want %d", v.Int(), runtime.NumCPU())
	}
}
