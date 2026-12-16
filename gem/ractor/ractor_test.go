//go:build !oruby_pure

package ractor_test

import (
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/ractor"
	_ "github.com/oruby/oruby/gem/thread"
)

func evalRactor(t *testing.T, code string) (*oruby.MrbState, oruby.Value) {
	t.Helper()
	mrb := oruby.MrbOpen()
	t.Cleanup(func() { mrb.Close() })
	v, err := mrb.Eval(code)
	if err != nil {
		t.Fatalf("eval failed: %v\ncode:\n%s", err, code)
	}
	return mrb, v.Value()
}

func TestRactorMainAndCurrent(t *testing.T) {
	mrb, v := evalRactor(t, `
		[
			Ractor.main == Ractor.current,
			Ractor.main?,
			Ractor.main.name,
			Ractor.count >= 1,
			Ractor.current.inspect.start_with?("#<Ractor:#")
		]
	`)
	if v.Len() != 5 {
		t.Fatalf("unexpected len %d", v.Len())
	}
	for i := 0; i < 5; i++ {
		if !mrb.AryEntry(v, i).Bool() {
			t.Fatalf("entry %d was false", i)
		}
	}
}

func TestRactorNewValueAndArgs(t *testing.T) {
	mrb, v := evalRactor(t, `
		r = Ractor.new(20, 22, name: "adder") { |a, b|
			[Ractor.current.name, Ractor.main?, a + b]
		}
		res = r.value
		[r.name, res]
	`)
	if s := mrb.AryEntry(v, 0).String(); s != "adder" {
		t.Fatalf("r.name = %q, want adder", s)
	}
	inner := mrb.AryEntry(v, 1)
	if mrb.AryEntry(inner, 0).String() != "adder" || mrb.AryEntry(inner, 1).Bool() != false || mrb.AryEntry(inner, 2).Int() != 42 {
		t.Fatalf("unexpected result: %v", inner)
	}
}

func TestRactorParallelExecution(t *testing.T) {
	mrb, v := evalRactor(t, `
		ractors = (1..4).map do |i|
			Ractor.new(i) do |n|
				sum = 0
				j = 0
				while j < 10_000
					sum += j
					j += 1
				end
				[n, sum]
			end
		end
		ractors.map(&:value)
	`)
	if v.Len() != 4 {
		t.Fatalf("expected 4 results, got %d", v.Len())
	}
	for i := 0; i < 4; i++ {
		pair := mrb.AryEntry(v, i)
		if mrb.AryEntry(pair, 0).Int() != i+1 || mrb.AryEntry(pair, 1).Int() != 49995000 {
			t.Fatalf("unexpected pair %d: %d, %d", i, mrb.AryEntry(pair, 0).Int(), mrb.AryEntry(pair, 1).Int())
		}
	}
}

func TestRactorSendReceiveAndYieldTake(t *testing.T) {
	mrb, v := evalRactor(t, `
		r = Ractor.new do
			a = Ractor.receive
			b = Ractor.receive
			Ractor.yield(a * 10)
			a + b
		end
		r.send(3)
		r << 4
		first = r.take
		second = r.take
		[first, second]
	`)
	if mrb.AryEntry(v, 0).Int() != 30 || mrb.AryEntry(v, 1).Int() != 7 {
		t.Fatalf("got [%d, %d], want [30, 7]", mrb.AryEntry(v, 0).Int(), mrb.AryEntry(v, 1).Int())
	}
}

func TestRactorReceiveIf(t *testing.T) {
	mrb, v := evalRactor(t, `
		r = Ractor.new do
			b = Ractor.receive_if { |msg| msg.is_a?(String) }
			a = Ractor.receive
			[b, a]
		end
		r.send(123)
		r.send("hello")
		r.value
	`)
	if mrb.AryEntry(v, 0).String() != "hello" || mrb.AryEntry(v, 1).Int() != 123 {
		t.Fatalf("unexpected receive_if result: %v, %v", mrb.AryEntry(v, 0), mrb.AryEntry(v, 1))
	}
}

func TestRactorPortAndSelect(t *testing.T) {
	mrb, v := evalRactor(t, `
		p1 = Ractor::Port.new
		p2 = Ractor::Port.new
		r1 = Ractor.new(p1) { |port| port.send(:from_p1); :r1_done }
		r2 = Ractor.new(p2) { |port| port << :from_p2; :r2_done }

		targets = [p1, p2, r1, r2]
		seen = []
		4.times do
			src, val = Ractor.select(*targets)
			seen << val
			targets.delete(src) if src.is_a?(Ractor)
		end
		p1.close
		closed_ok = p1.closed?
		closed_err = false
		begin
			p1.receive
		rescue Ractor::ClosedError
			closed_err = true
		end
		[seen.size, closed_ok, closed_err, seen.include?(:from_p1), seen.include?(:from_p2), seen.include?(:r1_done), seen.include?(:r2_done)]
	`)
	if mrb.AryEntry(v, 0).Int() != 4 {
		t.Fatalf("expected 4 select events, got %d", mrb.AryEntry(v, 0).Int())
	}
	for i := 1; i < 7; i++ {
		if !mrb.AryEntry(v, i).Bool() {
			t.Fatalf("check %d failed", i)
		}
	}
}

func TestRactorPortOwnerCheck(t *testing.T) {
	mrb, v := evalRactor(t, `
		p = Ractor::Port.new
		r = Ractor.new(p) do |port|
			begin
				port.receive
				:no_error
			rescue Ractor::Error
				:owner_error
			end
		end
		r.value
	`)
	if mrb.String(v) != "owner_error" {
		t.Fatalf("got %q, want owner_error", mrb.String(v))
	}
}

func TestRactorTransferGraphsAndCycles(t *testing.T) {
	mrb, v := evalRactor(t, `
		shared = ["x".freeze]
		cyclic = [shared, shared]
		cyclic << cyclic
		h = { a: (1..5), b: "str", c: 3.5 }
		h[:self] = h

		r = Ractor.new(cyclic, h) do |arr, map|
			[
				arr[0].equal?(arr[1]),
				arr[2].equal?(arr),
				map[:self].equal?(map),
				map[:a] == (1..5),
				map[:b] == "str",
				map[:c] == 3.5
			]
		end
		r.value
	`)
	for i := 0; i < 6; i++ {
		if !mrb.AryEntry(v, i).Bool() {
			t.Fatalf("cycle/graph check %d failed", i)
		}
	}
}

func TestRactorIsolationAndShareable(t *testing.T) {
	mrb, v := evalRactor(t, `
		mutable = +"hello"
		r1_err = false
		begin
			Ractor.new { mutable }
		rescue Ractor::IsolationError
			r1_err = true
		end

		a = [1, +"two", { k: +"v" }]
		before = Ractor.shareable?(a)
		c = Ractor.make_shareable(a, copy: true)
		after_orig = Ractor.shareable?(a)
		after_copy = Ractor.shareable?(c)
		Ractor.make_shareable(a)
		after_freeze = Ractor.shareable?(a)

		r = Ractor.new(a) { |x| [Ractor.shareable?(x), x[1], x[2][:k]] }
		[r1_err, before, after_orig, after_copy, after_freeze, r.value]
	`)
	if !mrb.AryEntry(v, 0).Bool() || mrb.AryEntry(v, 1).Bool() || mrb.AryEntry(v, 2).Bool() || !mrb.AryEntry(v, 3).Bool() || !mrb.AryEntry(v, 4).Bool() {
		t.Fatalf("shareable checks failed")
	}
	res := mrb.AryEntry(v, 5)
	if !mrb.AryEntry(res, 0).Bool() || mrb.AryEntry(res, 1).String() != "two" || mrb.AryEntry(res, 2).String() != "v" {
		t.Fatalf("unexpected child shareable result")
	}
}

func TestRactorMakeShareableObjectsAndRegexp(t *testing.T) {
	mrb, v := evalRactor(t, `
		rx = /foo/
		Ractor.make_shareable(rx)

		parser_cls = Class.new do
			def initialize
				@pat = +"abc"
				@re = /def/
			end
		end
		obj = parser_cls.new
		Ractor.make_shareable(obj)

		checker = Class.new.new
		h = { "NameError" => checker }
		h.default = Object.new
		Ractor.make_shareable(h)

		pr = proc { 1 }
		Ractor.make_shareable(pr)

		[
			Ractor.shareable?(rx),
			rx.frozen?,
			Ractor.shareable?(obj),
			obj.frozen?,
			obj.instance_variable_get(:@pat).frozen?,
			obj.instance_variable_get(:@re).frozen?,
			Ractor.shareable?(h),
			h.frozen?,
			h.default.frozen?,
			checker.frozen?,
			Ractor.shareable?(pr),
			pr.frozen?,
		]
	`)
	for i := 0; i < 12; i++ {
		if !mrb.AryEntry(v, i).Bool() {
			t.Fatalf("shareable check[%d] failed", i)
		}
	}
}

func TestRactorRemoteError(t *testing.T) {
	mrb, v := evalRactor(t, `
		r = Ractor.new { raise "boom" }
		begin
			r.value
			nil
		rescue Ractor::RemoteError => e
			[e.ractor == r, e.message.include?("boom")]
		end
	`)
	if !mrb.AryEntry(v, 0).Bool() || !mrb.AryEntry(v, 1).Bool() {
		t.Fatalf("unexpected RemoteError result")
	}
}

func TestRactorLocalStorage(t *testing.T) {
	mrb, v := evalRactor(t, `
		Ractor[:k] = :main_val
		child_res = Ractor.new do
			was_nil = Ractor[:k].nil?
			v1 = Ractor.store_if_absent(:k) { :child_val }
			v2 = Ractor.store_if_absent(:k) { :other }
			[was_nil, v1, v2]
		end.value

		other_err = false
		r2 = Ractor.new { Ractor.receive }
		begin
			r2[:x]
		rescue Ractor::IsolationError
			other_err = true
		ensure
			r2.send(nil)
			r2.value
		end
		[Ractor[:k], child_res, other_err]
	`)
	if mrb.String(mrb.AryEntry(v, 0)) != "main_val" || !mrb.AryEntry(v, 2).Bool() {
		t.Fatalf("Ractor local storage failed")
	}
	cr := mrb.AryEntry(v, 1)
	if !mrb.AryEntry(cr, 0).Bool() || mrb.String(mrb.AryEntry(cr, 1)) != "child_val" || mrb.String(mrb.AryEntry(cr, 2)) != "child_val" {
		t.Fatalf("child Ractor local storage failed")
	}
}

func TestRactorWithThreads(t *testing.T) {
	_, v := evalRactor(t, `
		r = Ractor.new do
			q = Thread::Queue.new
			t = Thread.new { q.push(Ractor.receive * 2) }
			res = q.pop
			t.join
			res
		end
		t_main = Thread.new { r.send(21) }
		val = r.value
		t_main.join
		val
	`)
	if v.Int() != 42 {
		t.Fatalf("got %d, want 42", v.Int())
	}
}

func TestRactorRichTypesAndMove(t *testing.T) {
	mrb, v := evalRactor(t, `
		PairStruct = Struct.new(:x, :y)
		big = 1 << 100
		rat = Rational(3, 4)
		cmp = Complex(1, 2)
		tm  = Time.utc(2026, 12, 16, 1, 2, 3)
		rx  = /abc\d+/i
		st  = PairStruct.new(10, "ok")

		r = Ractor.new(big, rat, cmp, tm, rx, st) do |b, q, c, t0, re, s|
			[
				b == (1 << 100),
				q == Rational(3, 4),
				c == Complex(1, 2),
				t0.to_i == Time.utc(2026, 12, 16, 1, 2, 3).to_i && t0.utc?,
				re.match?("ABC123"),
				s.x == 10 && s.y == "ok"
			]
		end
		checks = r.value

		buf = +"secret"
		r2 = Ractor.new { Ractor.receive }
		r2.send(buf, move: true)
		moved_err = false
		begin
			r2.send(buf)
		rescue Ractor::MovedError
			moved_err = true
		end
		[checks, buf.frozen?, r2.value == "secret", moved_err]
	`)
	checks := mrb.AryEntry(v, 0)
	for i := 0; i < 6; i++ {
		if !mrb.AryEntry(checks, i).Bool() {
			t.Fatalf("rich type check %d failed", i)
		}
	}
	if !mrb.AryEntry(v, 1).Bool() || !mrb.AryEntry(v, 2).Bool() || !mrb.AryEntry(v, 3).Bool() {
		t.Fatalf("move: true check failed")
	}
}

func TestRactorReuseIsolation(t *testing.T) {
	mrb, v := evalRactor(t, `
		r1 = Ractor.new { Ractor[:secret] = :leaked; :ok1 }.value
		r2 = Ractor.new { Ractor[:secret].nil? }.value
		r3 = Ractor.new { $ractor_dirty_gv = 123; :ok3 }.value
		r4 = Ractor.new { $ractor_dirty_gv.nil? }.value
		[r1 == :ok1, r2, r3 == :ok3, r4]
	`)
	for i := 0; i < 4; i++ {
		if !mrb.AryEntry(v, i).Bool() {
			t.Fatalf("reuse isolation check %d failed", i)
		}
	}
}

func BenchmarkRactorParallel(b *testing.B) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := mrb.Eval(`
			(1..4).map { |k|
				Ractor.new(k) { |n|
					s = 0; j = 0
					while j < 5000; s += j; j += 1; end
					s + n
				}
			}.map(&:value)
		`)
		if err != nil || v.Value().Len() != 4 {
			b.Fatalf("bench failed: %v", err)
		}
	}
}
