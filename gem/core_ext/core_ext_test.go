package core_ext

import (
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/assert"
	_ "github.com/oruby/oruby/gem/process"
	_ "github.com/oruby/oruby/gem/thread"
)

func TestGCTotalAllocatedObjects(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      before = GC.stat(:total_allocated_objects)
      objects = Array.new(100) { Object.new }
      after_allocating = GC.stat(:total_allocated_objects)
      objects = nil
      GC.start
      stats = GC.stat
      [after_allocating >= before + 100,
       stats[:total_allocated_objects] >= after_allocating,
       stats[:heap_live_slots] + stats[:heap_free_slots] == stats[:heap_available_slots]]
    `)
	if err != nil {
		t.Fatal(err)
	}
	if result := mrb.Inspect(v).String(); result != "[true, true, true]" {
		t.Fatalf("allocation and heap stats checks returned %s", result)
	}
}

func TestEvalSurvivesTracePointStackGrowth(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      def grow_eval_trace_stack(depth)
        a = b = c = d = e = f = g = h = depth
        return a if depth == 0
        grow_eval_trace_stack(depth - 1)
      end

      seen = []
      source = "40 + 2"
      result = TracePoint.new(:script_compiled) do |event|
        grow_eval_trace_stack(128)
        seen << event.eval_script
      end.enable do
        eval(source)
      end
      result == 42 && seen == [source]
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("eval and TracePoint event = %v, %v; want true", got, err)
	}
}

func TestVisibilityFailureCallsMethodMissing(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      class VisibilityFailure
        private def hidden = :unreachable
        protected def guarded = :unreachable

        private def method_missing(name, *args, **kwargs, &block)
          return [args, kwargs, block.call] if name == :hidden
          super
        end
      end

      obj = VisibilityFailure.new
      visibility_error = begin
        obj.guarded
      rescue NoMethodError => error
        [error.name, error.receiver.equal?(obj), error.message.include?("protected method")]
      end
      expected = [[1], {key: 2}, :block]
      obj.hidden(1, key: 2) { :block } == expected &&
        obj.public_send(:hidden, 1, key: 2) { :block } == expected &&
        visibility_error == [:guarded, true, true]
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("visibility and method_missing = %v, %v; want true", got, err)
	}
}

func TestInheritedVisibilityFollowsRedefinition(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      class VisibilityParent
        private def example = :before
      end
      class VisibilityChild < VisibilityParent
        public :example
      end
      obj = VisibilityChild.new
      before = obj.example
      prior_method = obj.method(:example)
      class VisibilityParent
        private def example = :after
      end
      after = obj.example
      class VisibilityParent
        remove_method :example
      end
      before == :before && after == :after && prior_method.owner == VisibilityChild &&
        prior_method.call == :before && !obj.respond_to?(:example)
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("inherited method visibility = %v, %v; want true", got, err)
	}
}

func TestSplatCallsLegacyRespondTo(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      class LegacySplat
        def respond_to?(name) = name == :to_a
        def to_a = [1, 2, 3]
      end
      [*LegacySplat.new] == [1, 2, 3]
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("splat with one-argument respond_to? = %v, %v; want true", got, err)
	}
}

// TestErrorHighlightSpot: ErrorHighlight is defined, as MRI loads it at
// boot, and its spot answers nil: Rails' error page calls it through
// Thread::Backtrace::Location#spot for every raised exception's frames.
func TestErrorHighlightSpot(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      e = (raise "x" rescue $!)
      [ErrorHighlight.spot(e, backtrace_location: e.backtrace_locations[0]).nil?,
       (ErrorHighlight.spot(1) rescue $!.class) == TypeError].all?
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("ErrorHighlight.spot = %v, %v; want [true, true]", got, err)
	}
}

func TestRuby2KeywordsPromotesOnlySplatCalls(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      def receive(*args, **keywords) = [args, keywords]
      marked = Hash.ruby2_keywords_hash({a: 1})
      positional, keywords = receive(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, marked)
      splatted = receive(*[1, marked])
      positional.length == 15 && positional.last.equal?(marked) && keywords.empty? &&
        splatted == [[1], {a: 1}] && !Hash.ruby2_keywords_hash?(splatted.last)
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("ruby2_keywords argument packing = %v, %v; want true", got, err)
	}
}

func TestLiteralFreezeHonorsOverride(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      class String
        def freeze = :override
      end
      "literal".freeze == :override && (-String.new("literal")).frozen?
    `)
	if err != nil || !v.Bool() {
		t.Fatalf("literal freeze and unary minus = %v, %v; want true", v, err)
	}
}

func TestLiteralFreezeHonorsRefinement(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      module LiteralFreezeRefinement
        refine String do
          def freeze = :refined
        end
      end
      using LiteralFreezeRefinement
      "literal".freeze == :refined
    `)
	if err != nil || !v.Bool() {
		t.Fatalf("refined literal freeze = %v, %v; want true", v, err)
	}
}

func TestStringDedupCopiesSubclassContents(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      class DedupString < String
        def initialize_copy(other)
          raise "unexpected initialize_copy"
        end
      end
      string = DedupString.new("literal".encode("UTF-16LE"))
      string.instance_variable_set(:@tag, 1)
      def string.tag = @tag
      copy = string.dedup
      copy.instance_of?(DedupString) && copy == string && copy.encoding == string.encoding &&
        copy.frozen? && copy.instance_variables.empty? && !copy.respond_to?(:tag) &&
        !string.frozen? && string.tag == 1
    `)
	if err != nil || !v.Bool() {
		t.Fatalf("subclass dedup = %v, %v; want true", v, err)
	}
}

func TestHashCopiesEncodedStringKeys(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      enc = Encoding::UTF_16LE
      utf16 = ->(ascii) { ascii.bytes.pack("v*").force_encoding(enc) }
      key = utf16.call("e")
      key.instance_variable_set(:@tag, true)
      replacements = {}
      replacements[key] = utf16.call("EH!")
      stored = replacements.keys.first
      key.clear
      result = utf16.call("hello").tr(replacements)
      stored.frozen? && stored.instance_variables.empty? && stored.encoding == enc &&
        result == utf16.call("hEH!llo") && result.encoding == enc
    `)
	if err != nil || !v.Bool() {
		t.Fatalf("encoded hash key and translation = %v, %v; want true", v, err)
	}
}

func TestHashKeepsCustomCodesAcrossTableChanges(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      class StoredHashKey
        attr_accessor :code
        attr_reader :calls

        def initialize(code)
          @code = code
          @calls = 0
        end

        def hash
          @calls += 1
          raise "rehash stopped" if @code == :raise
          @code
        end

        def eql?(other)
          raise "eql? called for a different code" if other.is_a?(StoredHashKey)
          false
        end
      end

      key = StoredHashKey.new(7)
      table = {key => :value}
      raise "wrong insert count" unless key.calls == 1
      raise "truncated hash code" if table.key?(StoredHashKey.new((1 << 32) + 7))

      128.times { |i| table[i] = i }
      96.times { |i| table.delete(i) }
      128.times { |i| table[i + 256] = i }
      copy = table.dup
      raise "resize or copy rehashed the key" unless key.calls == 1
      raise "lost key on resize or copy" unless table[key] == :value && copy[key] == :value

      key.code = :raise
      begin
        table.rehash
        raise "expected a rehash failure"
      rescue RuntimeError => error
        raise unless error.message == "rehash stopped"
      end
      key.code = 7
      raise "rehash failure damaged the table" unless table[key] == :value && table[257] == 1
      key.code = 12
      raise "lookup ignored stored code" if table.key?(key)
      raise "shift ignored stored code" unless copy.shift == [key, :value]

      calls = key.calls
      table.compare_by_identity
      raise "identity conversion called hash" unless table[key] == :value && key.calls == calls
      lone = StoredHashKey.new(1)
      empty = {lone => true}
      empty.delete(lone)
      calls = lone.calls
      raise "empty lookup called hash" unless empty[lone].nil? && lone.calls == calls
      begin
        {}[StoredHashKey.new(nil)] = 1
        false
      rescue TypeError
        true
      end
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("custom Hash codes = %v, %v; want true", got, err)
	}
}

func TestHashComparesCustomKeysWithBuiltinKeys(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	got, err := mrb.Eval(`
      key = Object.new
      def key.hash = :match.hash
      def key.eql?(other) = other.equal?(:match)

      small = {match: :value}
      large = small.dup
      64.times { |i| large[i] = i }
      32.times { |i| large.delete(i) }
      raise "missing builtin match" unless small[key] == :value && large[key] == :value
      raise "failed to delete a builtin match" unless large.delete(key) == :value && !large.key?(:match)

      large[:match] = :old
      large[key] = :new
      small[key] = :new
      small.keys == [:match] && small[:match] == :new &&
        large.size == 33 && large[:match] == :new && large[key] == :new
    `)
	if err != nil || !got.Bool() {
		t.Fatalf("mixed Hash keys = %v, %v; want true", got, err)
	}
}

func TestCoreExt(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	mrb.Require("core_ext")

	// Test Encoding
	v, err := mrb.Eval(`Encoding.find("UTF-8").name`)
	assert.NilError(t, err)
	assert.Equal(t, v.String(), "UTF-8")

	// Test Float extensions
	v, err = mrb.Eval(`1.0.prev_float < 1.0`)
	assert.NilError(t, err)
	assert.Equal(t, v.Bool(), true)

	v, err = mrb.Eval(`1.0.next_float > 1.0`)
	assert.NilError(t, err)
	assert.Equal(t, v.Bool(), true)

	// Test Array extensions
	v, err = mrb.Eval(`[1, 2, 3].rotate.to_a`)
	assert.NilError(t, err)
	assert.Equal(t, mrb.AryEntry(v, 0).Int(), 2)
	assert.Equal(t, mrb.AryEntry(v, 1).Int(), 3)
	assert.Equal(t, mrb.AryEntry(v, 2).Int(), 1)

	// Test Thread local storage
	v, err = mrb.Eval(`
		Thread.current[:test_key] = "hello"
		Thread.current[:test_key]
	`)
	assert.NilError(t, err)
	assert.Equal(t, v.String(), "hello")

	// Test Hash extensions
	v, err = mrb.Eval(`{ a: 1, b: 2 }.hash.is_a?(Integer)`)
	assert.NilError(t, err)
	assert.Equal(t, v.Bool(), true)
}

// hostCPU, hostOS: RbConfig's host_cpu and host_os, as MRI has them (its
// MinGW build: x64-mingw-ucrt is an x86_64 mingw32 host)
// hostCPU: the arch's cpu ("x64" on Windows, as MRI's x64-mingw-ucrt has
// it; its "build" is x86_64-w64-mingw32)
func hostCPU() string {
	return strings.SplitN(oruby.RubyArch(), "-", 2)[0]
}

func hostOS() string {
	if runtime.GOOS == "windows" {
		return "mingw32"
	}
	return runtime.GOOS
}

func TestRbConfigPlatformFields(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Resolve("rbconfig"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key  string
		want string
	}{
		{"arch", oruby.RubyArch()},
		{"host_cpu", hostCPU()},
		{"host_os", hostOS()},
	} {
		got, err := mrb.Eval("RbConfig::CONFIG[" + `"` + tc.key + `"` + "]")
		if err != nil || mrb.String(got) != tc.want {
			t.Fatalf("RbConfig::CONFIG[%q] = %q, %v; want %q", tc.key, mrb.String(got), err, tc.want)
		}
	}
	got, err := mrb.Eval(`RbConfig::CONFIG["host"].is_a?(String) && !RbConfig::CONFIG["host"].empty?`)
	if err != nil || !got.Bool() {
		t.Fatalf("RbConfig host must be a non-empty String: %v, %v", got, err)
	}
}

func TestThreadLocalsAndIdentity(t *testing.T) {
	first := oruby.MrbOpen()
	defer first.Close()
	second := oruby.MrbOpen()
	defer second.Close()

	check := func(mrb *oruby.MrbState, code string) {
		t.Helper()
		v, err := mrb.Eval(code)
		if err != nil {
			t.Fatal(err)
		}
		if !v.Bool() {
			t.Fatalf("Ruby assertion failed: %s", code)
		}
	}

	check(first, `
		Thread.current.equal?(Thread.main) &&
		  Thread.current.equal?(Thread.current) &&
		  Thread.current.is_a?(Thread) &&
		  Thread.current[:isolated_test_key].nil?
	`)
	check(first, `
		Thread.current[:isolated_test_key] = "first"
		Thread.main["isolated_test_key"] == "first" &&
		  Thread.main.key?(:isolated_test_key) &&
		  Thread.main.keys.include?(:isolated_test_key)
	`)
	check(second, `
		Thread.current.equal?(Thread.main) &&
		  Thread.current[:isolated_test_key].nil? &&
		  !Thread.current.key?(:isolated_test_key)
	`)
	check(second, `
		Thread.main[:isolated_test_key] = "second"
		Thread.current[:isolated_test_key] == "second"
	`)
	check(first, `Thread.current[:isolated_test_key] == "first"`)
}

func TestThreadAndDetach(t *testing.T) {
	for expression, want := range map[string]string{
		`Thread.new { 1 + 1 }.value`:          "2",
		`Thread.start(3) { |x| x * 2 }.value`: "6",
		`t = Thread.new { Thread.current.report_on_exception = false; raise "x" }; begin; t.join; rescue => e; e.message; end`: `"x"`,
		`q = Queue.new; t = Thread.new { q.pop + 1 }; q << 41; t.value`:                                                        "42",
		`m = Mutex.new; n = 0; 4.times.map { Thread.new { 100.times { m.synchronize { n += 1 } } } }.each(&:join); n`:          "400",
		`t = Thread.new { sleep }; Thread.pass until t.stop?; t.kill; t.join; t.alive?`:                                        "false",
		`Process.detach(2147483647).value`: "nil",
		// go-mutex.c's front ends and the scheduler (thread.go)
		`m = Mutex.new; t = Thread.new { m.lock; :held }; [t.value, m.locked?]`:                                                                   "[:held, false]",
		`m = Mutex.new; m.lock; r = nil; t = Thread.new { m.synchronize { r = 1 } }; Thread.pass until t.stop?; m.unlock; t.join; [r, m.locked?]`: "[1, false]",
		`m = Mutex.new; [m.synchronize { m.owned? }, Thread.new { m.synchronize { Thread.current } }.value.equal?(Thread.main)]`:                  "[true, false]",
		`Thread.current.priority = 2; [Thread.new { Thread.current.priority }.value, Thread.current.send(:priority=, -9)]`:                        "[2, -3]",
	} {
		t.Run(expression, func(t *testing.T) {
			mrb := oruby.MrbOpen()
			defer mrb.Close()
			v, err := mrb.Eval(expression + `.inspect`)
			if err != nil {
				t.Fatal(err)
			}
			if got := mrb.String(v); got != want {
				t.Fatalf("%s = %s, want %s", expression, got, want)
			}
		})
	}
}

// SetThreadEventHook sees each thread start, take and give back the GVL,
// and end, in that order
func TestThreadEventHook(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	var mu sync.Mutex
	seen := map[*oruby.Thread][]oruby.ThreadEvent{}
	mrb.SetThreadEventHook(func(ev oruby.ThreadEvent, th *oruby.Thread) {
		if th.Main() {
			return
		}
		mu.Lock()
		seen[th] = append(seen[th], ev)
		mu.Unlock()
	})
	if _, err := mrb.Eval(`q = Queue.new; t = Thread.new { q.pop }; q << 1; t.join`); err != nil {
		t.Fatal(err)
	}
	mrb.SetThreadEventHook(nil)
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 {
		t.Fatalf("events for %d threads, want 1", len(seen))
	}
	for _, evs := range seen {
		if evs[0] != oruby.ThreadEventStarted || evs[len(evs)-1] != oruby.ThreadEventExited {
			t.Fatalf("events %v: want started first, exited last", evs)
		}
		ready, resumed := 0, 0
		for _, e := range evs {
			switch e {
			case oruby.ThreadEventReady:
				ready++
			case oruby.ThreadEventResumed:
				resumed++
			}
		}
		if ready == 0 || ready != resumed {
			t.Fatalf("events %v: every ready must be followed by a resume", evs)
		}
	}
}

// Shims for older mruby must not shadow what mruby provides natively
// (a BasicObject#method_missing shim once made every NoMethodError recurse).
func TestCoreExtNativeOverlap(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	mrb.Require("core_ext")

	cases := map[string]string{
		`begin; Object.new.no_such; rescue NoMethodError => e; e.name.to_s; end`:                                                   "no_such",
		`class CeBO < BasicObject; end; begin; CeBO.new.zz; rescue ::NoMethodError; "ok"; end`:                                     "ok",
		`class CeMM; def method_missing(n, *a) = super; end; begin; CeMM.new.x; rescue NoMethodError; "ok"; end`:                   "ok",
		`begin; begin; raise KeyError, "in"; rescue; raise; end; rescue => e; e.class.to_s; end`:                                   "KeyError",
		`begin; begin; raise KeyError; rescue => c; raise ArgumentError, "o", cause: c; end; rescue => e; e.cause.class.to_s; end`: "KeyError",
		`class CeN < Numeric; undef_method :coerce; end; 1.coerce(2.5).inspect`:                                                    "[2.5, 1.0]",
		`caller_locations(0, 1).first.class.to_s`:                                                                                  "Thread::Backtrace::Location",
	}
	for code, want := range cases {
		v, err := mrb.Eval(code)
		if err != nil {
			t.Errorf("%s: %v", code, err)
			continue
		}
		if got := mrb.String(v); got != want {
			t.Errorf("%s = %q, want %q", code, got, want)
		}
	}
}

// Encoding is MRI's class of Encoding objects; strings report them.
func TestCoreExtEncoding(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	mrb.Require("core_ext")

	cases := map[string]string{
		`"x".encoding.inspect`:                                      "#<Encoding:UTF-8>",
		`"x".b.encoding.inspect`:                                    "#<Encoding:BINARY (ASCII-8BIT)>",
		`"x".force_encoding("ISO-8859-1").encoding.name`:            "ISO-8859-1",
		`"x".force_encoding("ISO-8859-1").dup.encoding.name`:        "ISO-8859-1",
		`"x".force_encoding("US-ASCII").b.encoding.name`:            "ASCII-8BIT",
		`"x".force_encoding("ISO-8859-1").instance_variables.size`:  "0",
		`:a.encoding.name`:                                          "US-ASCII",
		`__ENCODING__.name`:                                         "UTF-8",
		`Encoding.find("binary").equal?(Encoding::ASCII_8BIT).to_s`: "true",
		`(Encoding::UTF_8 == "UTF-8").to_s`:                         "false",
		`Encoding.compatible?("abc", "é").name`:                     "UTF-8",
		`(Encoding.find("nope") rescue $!.class).to_s`:              "ArgumentError",
		`("a".force_encoding(:BINARY) rescue $!.class).to_s`:        "TypeError",
		`(Encoding.allocate rescue $!.class).to_s`:                  "TypeError",
		`200.chr("ISO-8859-1").encoding.name`:                       "ISO-8859-1",
		`Encoding.list.size.to_s`:                                   "103",
	}
	for code, want := range cases {
		v, err := mrb.Eval(code)
		if err != nil {
			t.Errorf("%s: %v", code, err)
			continue
		}
		if got := mrb.String(v); got != want {
			t.Errorf("%s = %q, want %q", code, got, want)
		}
	}
}

func TestCoreExtRailsEcosystemRegressions(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	mrb.Require("core_ext")

	_, err := mrb.Eval(`
		# 1. Frozen Set#each must not raise FrozenError
		s = Set[1, 2, 3].freeze
		out = []
		s.each { |x| out << x }
		raise "frozen set" unless out.sort == [1, 2, 3]

		# 2. Hash subclass overriding #size or #[] must not recurse in #each
		class SizeHash < Hash
			def size; keys.sum { |k| self[k].to_s.bytesize }; end
		end
		sh = SizeHash.new
		sh["a"] = "hello"
		pairs = []
		sh.each { |k, v| pairs << [k, v] }
		raise "size hash" unless pairs == [["a", "hello"]]

		class ArefHash < Hash
			def [](k)
				each { |ek, ev| return ev if ek.to_s.downcase == k.to_s.downcase }
				nil
			end
		end
		ah = ArefHash.new
		ah["Content-Type"] = "text/plain"
		raise "aref hash" unless ah["content-type"] == "text/plain"

		# 3. Frozen anonymous Module assigned to a constant (Zeitwerk pattern)
		FROZEN_MOD_CONST = Module.new.freeze
		raise "frozen const" unless FROZEN_MOD_CONST.frozen?

		# 4. Module#append_features / prepend_features on singleton class (ActiveJob pattern)
		module SingletonMixin; def ping; :pong; end; end
		class SingletonHost
			class << self
				include SingletonMixin
			end
		end
		raise "sclass include" unless SingletonHost.ping == :pong

		# 5. prepend + module_function must not corrupt ancestors or instance_method.owner
		module PrepMod; end
		module TargetMod
			def helper; :ok; end
		end
		TargetMod.prepend(PrepMod)
		module TargetMod
			module_function
			def mf; :mf_ok; end
		end
		raise "prepend+mf ancestors" unless TargetMod.ancestors == [PrepMod, TargetMod]
		raise "prepend+mf owner" unless TargetMod.instance_method(:helper).owner == TargetMod
		raise "prepend+mf call" unless TargetMod.mf == :mf_ok
	`)
	if err != nil {
		t.Fatalf("Rails ecosystem regressions failed: %v", err)
	}
}

func TestEnumerableDoesNotDefineHash(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	_, err := mrb.Eval(`
		raise "Enumerable should not define #hash" if Enumerable.instance_methods(false).include?(:hash)
		called = false
		cls = Class.new do
			include Enumerable
			define_method(:each) { |&b| called = true; b.call(self) }
		end
		obj = cls.new
		h = obj.hash
		raise "hash should be Integer" unless h.is_a?(Integer)
		raise "Object#hash must not iterate #each" if called
		raise "Array#hash" unless [1, 2].hash == [1, 2].hash
		raise "Hash#hash" unless {a: 1}.hash == {a: 1}.hash
		raise "Range#hash" unless (1..5).hash == (1..5).hash
	`)
	if err != nil {
		t.Fatalf("Enumerable#hash check failed: %v", err)
	}
}

// Array#sort_by compares Integer, Float and String keys in Go only while
// their <=> is the builtin one; a redefined one, or a String subclass's own,
// orders the keys as in CRuby.
func TestSortByHonorsRedefinedCompare(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      class SubStr < String; def <=>(o) = -super; end
      r = [[1, 3, 2].sort_by { |x| x }]
      class Integer; alias __o <=>; def <=>(o) = -__o(o); end
      r << [1, 3, 2].sort_by { |x| x }
      class Integer; alias <=> __o; end
      class Float; alias __o <=>; def <=>(o) = -__o(o); end
      r << [1.5, 3.5, 2.5].sort_by { |x| x }
      class Float; alias <=> __o; end
      r << [SubStr.new("a"), SubStr.new("c"), SubStr.new("b")].sort_by { |x| x }.map(&:to_s)
      r << [3, 1, 2].sort_by { |x| x }
      r
    `)
	if err != nil {
		t.Fatal(err)
	}
	want := `[[1, 2, 3], [3, 2, 1], [3.5, 2.5, 1.5], ["c", "b", "a"], [1, 2, 3]]`
	if got := mrb.Inspect(v).String(); got != want {
		t.Fatalf("sort_by gave %s, want %s", got, want)
	}
}

// go-fast.c's C Enumerable for a plain Array, Hash or Integer Range (and
// Hash#each, Range#each) against the Ruby it stands in for: block shapes
// (|kv|, |k, v|, lambdas, Symbol procs), a Hash changed while iterated,
// break/next/raise, subclasses with their own #each, Integer limits. The
// expected output is MRI 4.1's.
func TestEnumerableCPathsMatchMRI(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`$out = []
def t(name)
  r = begin
    yield
  rescue Exception => e
    e.class
  end
  $out << "#{name}: #{r.inspect}"
end
h = {a: 1, b: 2, c: 3}
t("each kv") { o = []; h.each { |kv| o << kv }; o }
t("each k,v") { o = []; h.each { |k, v| o << [k, v] }; o }
t("each k,v,x") { o = []; h.each { |k, v, x| o << [k, v, x] }; o }
t("each *a") { o = []; h.each { |*a| o << a }; o }
t("each k,*r") { o = []; h.each { |k, *r| o << [k, r] }; o }
t("each (k,v),x") { o = []; h.each { |(k, v), x| o << [k, v, x] }; o }
t("each k, kw:") { o = []; h.each { |k, v, z: 1| o << [k, v, z] }; o }
t("each lambda2") { o = []; h.each(&->(k, v) { o << k }); o }
t("each lambda1") { o = []; h.each(&->(kv) { o << kv }); o }
t("each sym") { h.each(&:first) }
t("each_pair") { o = []; h.each_pair { |k, v| o << v }; o }
t("each ret") { h.each { } .equal?(h) }
t("each delete later") { g = h.dup; o = []; g.each { |k, v| g.delete(:c) if k == :a; o << k }; o }
t("each modify later") { g = h.dup; o = []; g.each { |k, v| g[:c] = 30 if k == :a; o << v }; o }
t("each break") { h.each { |k, v| break k if v == 2 } }
t("each next") { o = []; h.each { |k, v| next if v == 2; o << k }; o }
t("each raise") { h.each { |k, v| raise "x#{v}" } }
t("each nil default") { g = Hash.new(5); g[:a] = nil; o = []; g.each { |k, v| o << v }; o }
t("each cbi") { g = {}.compare_by_identity; s = "a"; g[s] = 1; g["a".dup] = 2; o = []; g.each { |k, v| o << v }; o }
class SubH < Hash; def each; yield [:x, 9]; self; end; end
t("sub each map") { s = SubH.new; s[:a] = 1; s.map { |k, v| [k, v] } }
class SubH2 < Hash; end
t("sub2 map") { s = SubH2[a: 1]; s.map { |k, v| [k, v] } }
t("map") { h.map { |k, v| [v, k] } }
t("map kv") { h.map { |kv| kv } }
t("map lambda") { h.map(&->(k, v) { v }) }
t("map sym") { h.map(&:last) }
t("collect") { h.collect { |k, v| v * 2 } }
t("find") { h.find { |k, v| v == 2 } }
t("find none") { h.find { |k, v| v == 9 } }
t("detect") { h.detect { |k, v| v > 1 } }
t("any?") { [h.any? { |k, v| v > 2 }, h.any? { |k, v| v > 3 }, h.any?, {}.any?] }
t("any? pat") { h.any?([:a, 1]) }
t("all?") { [h.all? { |k, v| v > 0 }, h.all? { |k, v| v > 1 }, h.all?, {}.all?] }
t("none?") { [h.none? { |k, v| v > 5 }, h.none? { |k, v| v > 1 }, h.none?, {}.none?] }
t("sum") { [h.sum { |k, v| v }, h.sum(0.0) { |k, v| v }, h.sum(10) { |k, v| v * 1.5 }] }
t("sum arr") { h.sum([]) }
t("sum big") { {a: 2**62, b: 2**62}.sum { |k, v| v } }
t("sum kahan") { (1..10).to_h { |i| [i, 0.1] }.sum { |k, v| v } }
t("sum inf") { {a: Float::INFINITY, b: -Float::INFINITY}.sum { |k, v| v } }
t("sum str") { h.sum("") { |k, v| k.to_s } }
t("inject") { [h.inject { |a, b| [a, b].flatten }, h.inject(0) { |a, (k, v)| a + v }] }
t("inject sym") { h.inject(:+) }
t("inject init sym") { h.inject([], :+) }
t("reduce") { h.reduce(1) { |a, kv| a * kv[1] } }
t("inject empty") { [{}.inject(:+), {}.inject { }] }
t("ewi") { o = []; h.each_with_index { |(k, v), i| o << [k, v, i] }; o }
t("ewi kv") { o = []; h.each_with_index { |kv, i| o << [kv, i] }; o }
t("ewo") { h.each_with_object([]) { |(k, v), m| m << v } }
t("ewo kv") { h.each_with_object([]) { |kv, m| m << kv } }
t("min_by") { [h.min_by { |k, v| -v }, h.max_by { |k, v| -v }, {}.min_by { }] }
t("min_by tie") { {a: 1, b: 1}.min_by { |k, v| v } }
t("max_by tie") { {a: 1, b: 1}.max_by { |k, v| v } }
t("partition") { h.partition { |k, v| v.odd? } }
t("group_by") { h.group_by { |k, v| v.odd? } }
t("each_slice") { o = []; h.each_slice(2) { |s| o << s }; o }
t("each_slice r") { h.each_slice(2) { } }
t("each_slice 0") { h.each_slice(0) { } }
t("each_slice f") { o = []; h.each_slice(2.5) { |s| o << s }; o }
t("each_cons") { o = []; h.each_cons(2) { |s| o << s }; o }
t("each_cons big") { o = []; h.each_cons(5) { |s| o << s }; o }
r = (1..5)
t("r each") { o = []; r.each { |i| o << i }; o }
t("r each excl") { o = []; (1...5).each { |i| o << i }; o }
t("r each empty") { o = []; (5..1).each { |i| o << i }; o }
t("r each neg") { o = []; (-3..-1).each { |i| o << i }; o }
t("r max") { o = []; ((2**63 - 3)..(2**63 - 1)).each { |i| o << i }; o }
t("r max excl") { o = []; ((2**63 - 3)...(2**63 - 1)).each { |i| o << i }; o }
t("r min") { o = []; (-2**63...(-2**63 + 2)).each { |i| o << i }; o }
t("r ret") { r.each { }.equal?(r) }
t("r map") { r.map { |i| i * i } }
t("r map lambda") { r.map(&->(i) { i }) }
t("r select") { [r.select(&:odd?), r.reject(&:odd?), r.filter { |i| i > 3 }] }
t("r find") { r.find { |i| i > 2 } }
t("r q") { [r.any? { |i| i > 4 }, r.all? { |i| i > 0 }, r.none? { |i| i > 9 }, r.any?, (1...1).all?] }
t("r sum") { [r.sum, r.sum { |i| i * 2 }, r.sum(0.5) { |i| i }, (1..3).sum { |i| i / 2.0 }] }
t("r inject") { [r.inject(:+), r.inject(:*), r.inject { |a, b| a - b }, r.inject(10, :+), r.reduce(:-)] }
t("r inject big") { (1..30).inject(:*) }
t("r ewi") { o = []; r.each_with_index { |a, i| o << a * i }; o }
t("r ewo") { r.each_with_object({}) { |i, m| m[i] = 1 } }
t("r minby") { [r.min_by { |i| (i - 3).abs }, r.max_by { |i| -i }] }
t("r part") { r.partition(&:even?) }
t("r gb") { r.group_by { |i| i % 2 } }
t("r slice") { o = []; r.each_slice(2) { |a| o << a }; o }
t("r cons") { o = []; r.each_cons(3) { |a| o << a }; o }
class SubR < Range; def each; yield 42; self; end; end
t("subr") { SubR.new(1, 3).map { |x| x } }
a = [1, 2, 3, 4, 5]
t("a cons") { o = []; a.each_cons(2) { |x, y| o << x + y }; o }
t("a cons big") { o = []; a.each_cons(9) { |x| o << x }; o }
t("a cons mut") { b = a.dup; o = []; b.each_cons(2) { |x| b.pop if b.size > 3; o << x }; o }
t("a cons ret") { a.each_cons(2) { }.equal?(a) }
t("a slice") { o = []; a.each_slice(2) { |x| o << x }; o }
t("a part") { a.partition(&:odd?) }
t("a ewo") { a.each_with_object([]) { |x, m| m.unshift(x) } }
t("a by") { [a.min_by { |x| -x }, a.max_by { |x| -x }, [[1, 2], [3, 4]].min_by { |x, y| y }] }
t("a q") { [a.any? { |x| x > 4 }, a.all?(&:positive?), a.none?(&:zero?), [nil, false].any?, [nil].all?, [].none?] }
t("a q pat") { [a.any?(Integer), a.all?(1..5), a.none?(String)] }
t("a q kv") { [[[1, 2]].any? { |x, y| y == 2 }, [[1, 2]].all? { |x| x == [1, 2] }] }
class SubA < Array; def each; yield 7; self; end; end
class Bag; include Enumerable; def each; yield 1; yield 2; end; end
s = Struct.new(:a, :b).new(1, 2)
t("nested") { h.map { |k, v| h.map { |k2, v2| v * v2 }.sum } }
t("nested break") { r.map { |i| r.each { |j| break j if j > i } } }

$out.join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `each kv: [[:a, 1], [:b, 2], [:c, 3]]
each k,v: [[:a, 1], [:b, 2], [:c, 3]]
each k,v,x: [[:a, 1, nil], [:b, 2, nil], [:c, 3, nil]]
each *a: [[[:a, 1]], [[:b, 2]], [[:c, 3]]]
each k,*r: [[:a, [1]], [:b, [2]], [:c, [3]]]
each (k,v),x: [[:a, nil, 1], [:b, nil, 2], [:c, nil, 3]]
each k, kw:: [[:a, 1, 1], [:b, 2, 1], [:c, 3, 1]]
each lambda2: ArgumentError
each lambda1: [[:a, 1], [:b, 2], [:c, 3]]
each sym: {a: 1, b: 2, c: 3}
each_pair: [1, 2, 3]
each ret: true
each delete later: [:a, :b]
each modify later: [1, 2, 30]
each break: :b
each next: [:a, :c]
each raise: RuntimeError
each nil default: [nil]
each cbi: [1, 2]
sub each map: [[:x, 9]]
sub2 map: [[:a, 1]]
map: [[1, :a], [2, :b], [3, :c]]
map kv: [[:a, 1], [:b, 2], [:c, 3]]
map lambda: [1, 2, 3]
map sym: [1, 2, 3]
collect: [2, 4, 6]
find: [:b, 2]
find none: nil
detect: [:b, 2]
any?: [true, false, true, false]
any? pat: true
all?: [true, false, true, true]
none?: [true, false, false, true]
sum: [6, 6.0, 19.0]
sum arr: [:a, 1, :b, 2, :c, 3]
sum big: 9223372036854775808
sum kahan: 1.0
sum inf: NaN
sum str: "abc"
inject: [[:a, 1, :b, 2, :c, 3], 6]
inject sym: [:a, 1, :b, 2, :c, 3]
inject init sym: [:a, 1, :b, 2, :c, 3]
reduce: 6
inject empty: [nil, nil]
ewi: [[:a, 1, 0], [:b, 2, 1], [:c, 3, 2]]
ewi kv: [[[:a, 1], 0], [[:b, 2], 1], [[:c, 3], 2]]
ewo: [1, 2, 3]
ewo kv: [[:a, 1], [:b, 2], [:c, 3]]
min_by: [[:c, 3], [:a, 1], nil]
min_by tie: [:a, 1]
max_by tie: [:a, 1]
partition: [[[:a, 1], [:c, 3]], [[:b, 2]]]
group_by: {true => [[:a, 1], [:c, 3]], false => [[:b, 2]]}
each_slice: [[[:a, 1], [:b, 2]], [[:c, 3]]]
each_slice r: {a: 1, b: 2, c: 3}
each_slice 0: ArgumentError
each_slice f: [[[:a, 1], [:b, 2]], [[:c, 3]]]
each_cons: [[[:a, 1], [:b, 2]], [[:b, 2], [:c, 3]]]
each_cons big: []
r each: [1, 2, 3, 4, 5]
r each excl: [1, 2, 3, 4]
r each empty: []
r each neg: [-3, -2, -1]
r max: [9223372036854775805, 9223372036854775806, 9223372036854775807]
r max excl: [9223372036854775805, 9223372036854775806]
r min: [-9223372036854775808, -9223372036854775807]
r ret: true
r map: [1, 4, 9, 16, 25]
r map lambda: [1, 2, 3, 4, 5]
r select: [[1, 3, 5], [2, 4], [4, 5]]
r find: 3
r q: [true, true, true, true, true]
r sum: [15, 30, 15.5, 3.0]
r inject: [15, 120, -13, 25, -13]
r inject big: 265252859812191058636308480000000
r ewi: [0, 2, 6, 12, 20]
r ewo: {1 => 1, 2 => 1, 3 => 1, 4 => 1, 5 => 1}
r minby: [3, 1]
r part: [[2, 4], [1, 3, 5]]
r gb: {1 => [1, 3, 5], 0 => [2, 4]}
r slice: [[1, 2], [3, 4], [5]]
r cons: [[1, 2, 3], [2, 3, 4], [3, 4, 5]]
subr: [42]
a cons: [3, 5, 7, 9]
a cons big: []
a cons mut: [[1, 2], [2, 3]]
a cons ret: true
a slice: [[1, 2], [3, 4], [5]]
a part: [[1, 3, 5], [2, 4]]
a ewo: [5, 4, 3, 2, 1]
a by: [5, 1, [1, 2]]
a q: [true, true, true, false, false, true]
a q pat: [true, true, true]
a q kv: [true, true]
nested: [6, 12, 18]
nested break: [2, 3, 4, 5, 1..5]`
	got := v.String()
	if got != want {
		gl, wl := strings.Split(got, "\n"), strings.Split(want, "\n")
		for i := 0; i < len(gl) || i < len(wl); i++ {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Errorf("got  %s\nwant %s", g, w)
			}
		}
	}
}

// MRI's iter_lev: adding a key to a Hash a block iterates over raises (C and
// Ruby iterators; replace, rehash and compare_by_identity too), and a Hash
// left unchanged is iterated from its snapshot; writes and deletes mid-way
// are seen as MRI sees them. Also MRI 4.1's coerce and comparison messages
// for sum and min_by/max_by. The expected output is MRI 4.1's.
func TestHashIterationAndMessagesMatchMRI(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`$out = []
def t(name)
  r = begin
    yield
  rescue Exception => e
    "#{e.class}: #{e.message}"
  end
  $out << "#{name}: #{r.inspect}"
end
def ret_in(h) = h.each { |k, v| return k }
h0 = {a: 1, b: 2, c: 3, d: 4}
t("each add") { g = h0.dup; g.each { |k, v| g[:z] = 0 if k == :a }; g }
t("each_pair add") { g = h0.dup; g.each_pair { g[:z] = 0 } }
t("each_key add") { g = h0.dup; g.each_key { g[:z] = 0 } }
t("each_value add") { g = h0.dup; g.each_value { g[:z] = 0 } }
t("delete+readd") { g = h0.dup; g.each { g.delete(:a); g[:a] = 1 } }
t("store") { g = h0.dup; g.each { g.store(:z, 1) } }
t("merge!") { g = h0.dup; g.each { g.merge!(z: 1) } }
t("replace") { g = h0.dup; g.each { g.replace({x: 1}) } }
t("rehash") { g = h0.dup; g.each { g.rehash } }
t("compare_by_identity") { g = h0.dup; g.each { g.compare_by_identity } }
t("default proc") { g = Hash.new { |hh, k| hh[k] = 0 }; g[:a] = 1; g.each { g[:missing] } }
t("nested") { g = h0.dup; g.each { |k, v| g.each { }; g[:q] = 1 if k == :b }; g }
t("other each") { g = h0.dup; o = {x: 1}; g.each { o.each { g[:z] = 1 } } }
t("map") { g = h0.dup; g.map { g[:z] = 0 } }
t("sum") { g = h0.dup; g.sum { g[:z] = 1; 0 } }
t("each_with_object") { g = h0.dup; g.each_with_object([]) { g[:z] = 1 } }
t("count") { g = h0.dup; g.count { g[:z] = 1 } }
t("lambda") { g = h0.dup; g.each(&->((k, v)) { g[:z] = 1 }) }
t("fiber") { g = h0.dup; Fiber.new { g.each { g[:z] = 1 } }.resume }
t("enum next") { g = h0.dup; e = g.each; e.next; g[:z] = 1 }
t("select copy") { g = h0.dup; g.select { g[:z] = 1; true }.size }
t("existing ok") { g = h0.dup; g.each { |k, v| g[k] = v * 10 }; g }
t("delete ok") { g = h0.dup; g.each { |k, v| g.delete(k) }; g }
t("after break") { g = h0.dup; g.each { break }; g[:z] = 1; g.size }
t("after raise") { g = h0.dup; (g.each { raise "x" } rescue nil); g[:z] = 1; g.size }
t("after return") { g = h0.dup; ret_in(g); g[:z] = 1; g.size }
t("after throw") { g = h0.dup; catch(:t) { g.each { throw :t } }; g[:z] = 1; g.size }
t("after failed add") { g = h0.dup; (g.each { g[:q] = 1 } rescue nil); g[:z] = 1; g.size }
t("after nested") { g = h0.dup; g.each { g.each { } }; g[:z] = 1; g.size }
t("after fiber") { g = h0.dup; Fiber.new { g.each { } }.resume; g[:z] = 1; g.size }
t("dup in each") { g = h0.dup; d = nil; g.each { d = g.dup }; d[:z] = 1; d.size }
t("write later") { g = h0.dup; o = []; g.each { |k, v| g[:c] = 30 if k == :a; o << v }; o }
t("write later each_value") { g = h0.dup; o = []; g.each_value { |v| g[:d] = 40 if v == 1; o << v }; o }
t("write later map") { g = h0.dup; g.map { |k, v| g[:b] = 20 if k == :a; v } }
t("write self") { g = h0.dup; o = []; g.each { |k, v| g[k] = v + 100; o << g[k] }; o }
t("delete later") { g = h0.dup; o = []; g.each { |k, v| g.delete(:c) if k == :a; o << k }; o }
t("delete later each_key") { g = h0.dup; o = []; g.each_key { |k| g.delete(:d) if k == :b; o << k }; o }
t("delete later each_value") { g = h0.dup; o = []; g.each_value { |v| g.delete(:b) if v == 1; o << v }; o }
t("nested write") { g = h0.dup; o = []; g.each { |k, v| g.each { |k2, v2| g[:d] = 44 if k2 == :a }; o << v }; o }
t("transform_values! in") { g = h0.dup; o = []; g.each { |k, v| g.transform_values! { |x| x * 2 } if k == :a; o << v }; o }
t("shift") { g = h0.dup; o = []; g.each { |k, v| g.shift if k == :a; o << k }; o }
t("sum str") { {a: "x"}.sum { |k, v| v } }
t("sum nil") { [1, nil].sum }
t("int + sym") { 1 + :a }
t("float - str") { 1.5 - "x" }
t("int * str") { 1 * "x" }
t("big + str") { 2**70 + "x" }
t("int <=> str") { 1 <=> "x" }
t("int + rational") { 1 + 1r }
t("min_by") { {a: 1, b: "x"}.min_by { |k, v| v } }
t("max_by") { [1, 2].max_by { |x| x == 1 ? 1.5 : "x" } }
t("min_by sym") { [1, 2].min_by { |x| x == 1 ? :a : 1 } }
t("min_by obj") { [1, 2].min_by { |x| x == 1 ? "s" : 1 } }
t("range min_by") { (1..2).min_by { |x| x == 1 ? 1 : "x" } }
t("enum min_by") { [1, 2].each.min_by { |x| x == 1 ? 1 : "x" } }
class NilCmp; include Comparable; def <=>(o) = nil; end
t("comparable") { NilCmp.new < 1 }
$out.join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `each add: "RuntimeError: can't add a new key into hash during iteration"
each_pair add: "RuntimeError: can't add a new key into hash during iteration"
each_key add: "RuntimeError: can't add a new key into hash during iteration"
each_value add: "RuntimeError: can't add a new key into hash during iteration"
delete+readd: "RuntimeError: can't add a new key into hash during iteration"
store: "RuntimeError: can't add a new key into hash during iteration"
merge!: "RuntimeError: can't add a new key into hash during iteration"
replace: "RuntimeError: can't replace hash during iteration"
rehash: "RuntimeError: rehash during iteration"
compare_by_identity: "RuntimeError: compare_by_identity during iteration"
default proc: "RuntimeError: can't add a new key into hash during iteration"
nested: "RuntimeError: can't add a new key into hash during iteration"
other each: "RuntimeError: can't add a new key into hash during iteration"
map: "RuntimeError: can't add a new key into hash during iteration"
sum: "RuntimeError: can't add a new key into hash during iteration"
each_with_object: "RuntimeError: can't add a new key into hash during iteration"
count: "RuntimeError: can't add a new key into hash during iteration"
lambda: "RuntimeError: can't add a new key into hash during iteration"
fiber: "RuntimeError: can't add a new key into hash during iteration"
enum next: "RuntimeError: can't add a new key into hash during iteration"
select copy: 4
existing ok: {a: 10, b: 20, c: 30, d: 40}
delete ok: {}
after break: 5
after raise: 5
after return: 5
after throw: 5
after failed add: 5
after nested: 5
after fiber: 5
dup in each: 5
write later: [1, 2, 30, 4]
write later each_value: [1, 2, 3, 40]
write later map: [1, 20, 3, 4]
write self: [101, 102, 103, 104]
delete later: [:a, :b, :d]
delete later each_key: [:a, :b, :c]
delete later each_value: [1, 3, 4]
nested write: [1, 2, 3, 44]
transform_values! in: [1, 4, 6, 8]
shift: [:a, :b, :c, :d]
sum str: "TypeError: String can't be coerced into Integer"
sum nil: "TypeError: nil can't be coerced into Integer"
int + sym: "TypeError: :a can't be coerced into Integer"
float - str: "TypeError: String can't be coerced into Float"
int * str: "TypeError: String can't be coerced into Integer"
big + str: "TypeError: String can't be coerced into Integer"
int <=> str: nil
int + rational: (2/1)
min_by: "ArgumentError: comparison of String with 1 failed: comparator returned nil"
max_by: "ArgumentError: comparison of String with 1.5 failed: comparator returned nil"
min_by sym: "ArgumentError: comparison of Integer with :a failed: comparator returned nil"
min_by obj: "ArgumentError: comparison of Integer with String failed: comparator returned nil"
range min_by: "ArgumentError: comparison of String with 1 failed: comparator returned nil"
enum min_by: "ArgumentError: comparison of String with 1 failed: comparator returned nil"
comparable: "ArgumentError: comparison of NilCmp with 1 failed: comparator returned nil"`
	gl, wl := strings.Split(v.String(), "\n"), strings.Split(want, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("got  %s\nwant %s", g, w)
		}
	}
}

// A TracePoint handler that calls deep enough to grow the context's callinfo
// array (realloc) ran while the VM held the frame it had: the VM went on with
// a stale one (mruby_vm_compat.rb's vm patch reads ci/regs again).
func TestTracePointHandlerGrowsCallStack(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := mrb.Eval(`
      def __deep(n) = n == 0 ? 0 : 1 + __deep(n - 1)
      hits = 0
      tp = TracePoint.new(:line) { |t| hits += 1; __deep(5000) if hits == 1 }
      x = nil
      tp.enable do
        x = [1, 2].map { |i| i + 1 }
      end
      [x, hits > 0]
    `)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.Inspect(v).String(); got != "[[2, 3], true]" {
		t.Fatalf("got %s", got)
	}
}

// Enumerator::Yielder#yield passes keywords to the block (CRuby's results).
func TestYielderKeywords(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
[
  Enumerator.new { |y| y.yield(1, a: 2) }.each { |x, a: 0| break [x, a] },
  Enumerator.new { |y| y.yield(1, a: 2); y.yield(a: 3); y << 4; y.yield }.to_a,
  Enumerator.new { |y| y.yield(1, a: 2) }.next,
  Enumerator.new { |y| y.yield({a: 2}) }.each { |x = 7, a: 0| break [x, a] },
  Enumerator.new { |y| y.to_proc.call(1, a: 2) }.each { |x, a: 0| break [x, a] },
  Enumerator.new { |y| [5, 6].each(&y) }.to_a
].inspect
`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mrb.String(v), `[[1, 2], [[1, {a: 2}], {a: 3}, 4, nil], [1, {a: 2}], [{a: 2}, 0], [1, 2], [5, 6]]`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// Keywords given to a new thread, or to the resume or transfer that starts a
// fiber, are its block's keywords (the expected text is CRuby's).
func TestBlockTakesKeywords(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
def kk(x = nil, a: 0) = [x, a]
seen = []
seen << Thread.new(1, a: 2) { |x, a: 0| [x, a] }.value
seen << Thread.start(1, a: 2) { |x, **k| [x, k] }.value
seen << Thread.fork(a: 2, &method(:kk)).value
seen << Thread.new(1, a: 2) { |*x| x }.value
seen << Thread.new({a: 2}) { |x = 7, a: 0| [x, a] }.value
seen << Thread.new(1, **{}) { |*x, **k| [x, k] }.value
seen << Class.new(Thread) { def initialize(x, a:) = super(x, b: a) { |y, b: 0| [y, b] } }.new(1, a: 2).value
seen << (Thread.new(1, z: 2) { |x, a: 0| Thread.current.report_on_exception = false; [x, a] }.value rescue $!.message)
seen << Fiber.new { |x, a: 0| [x, a] }.resume(1, a: 2)
seen << Fiber.new { |x = nil, **k| [x, k] }.resume(a: 2)
seen << Fiber.new { |x = 7, a: 0| [x, a] }.resume({a: 2})
seen << Fiber.new { |*x| x }.resume(1, a: 2)
seen << Fiber.new { |x, y| [x, y] }.resume(1, a: 2)
seen << Fiber.new { |*x, **k, &b| [x, k, b] }.resume(1, **{})
seen << Fiber.new(&method(:kk)).resume(1, a: 2)
seen << (Fiber.new { |x, a: 0| [x, a] }.resume(1, z: 2) rescue $!.message)
seen << Fiber.new { |x, a: 0| [x, a] }.transfer(1, a: 2)
[12, 13, 14, 15, 16, 40].each do |n|
  seen << Fiber.new { |*x, a: 0, &b| [x.size, x.last, a, b] }.resume(*(1..n), a: 2)
  seen << [1].map { Fiber.new { |x, *y, a: 0, &b| [x, y.size, y.last, a, b] }.resume(*(1..n), a: 2) }
  seen << Fiber.new { |*x| [x.size, x.last] }.resume(*(1..n), a: 2)
end
f = Fiber.new { |a:| b = Fiber.yield(a); Fiber.yield(b); GC.start; [a, b] }
seen << f.resume(a: 2) << f.resume(3, a: 4) << f.resume(5) << f.alive?
seen << Fiber.new { |a: 0| Fiber.new { |b: 0| [a, b] }.resume(b: 3) }.resume(a: 2)
seen << Enumerator.new { |y| y << Fiber.new { |a: 0| a }.resume(a: 2) }.next
h = {a: 1}
Fiber.new { |**k| k[:b] = 2 }.resume(**h); Thread.new(**h) { |**k| k[:b] = 2 }.join
seen << h
seen.map(&:inspect).join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[1, 2]
[1, {a: 2}]
[nil, 2]
[1, {a: 2}]
[{a: 2}, 0]
[[1], {}]
[1, 2]
"unknown keyword: :z"
[1, 2]
[nil, {a: 2}]
[{a: 2}, 0]
[1, {a: 2}]
[1, {a: 2}]
[[1], {}, nil]
[1, 2]
"unknown keyword: :z"
[1, 2]
[12, 12, 2, nil]
[[1, 11, 12, 2, nil]]
[13, {a: 2}]
[13, 13, 2, nil]
[[1, 12, 13, 2, nil]]
[14, {a: 2}]
[14, 14, 2, nil]
[[1, 13, 14, 2, nil]]
[15, {a: 2}]
[15, 15, 2, nil]
[[1, 14, 15, 2, nil]]
[16, {a: 2}]
[16, 16, 2, nil]
[[1, 15, 16, 2, nil]]
[17, {a: 2}]
[40, 40, 2, nil]
[[1, 39, 40, 2, nil]]
[41, {a: 2}]
2
[3, {a: 4}]
[2, [3, {a: 4}]]
false
[2, 3]
2
{a: 1}`
	if got := v.String(); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A clone is frozen after its initialize_clone ran, not before, and without
// calling its #freeze (CRuby's results).
func TestCloneFreezesAfterHook(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
$out = []
def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message.sub(/0x\h+/, '')}"; end; $out << r; end
class F; attr_reader :log; def initialize_clone(o, freeze: :none) = (super(o); @log = freeze); end
class C; attr_reader :c; def initialize_copy(o) = @c = 1; end
class B; attr_reader :c; def initialize_clone(o, **k) = (super; @c = [@c, frozen?]); def initialize_copy(o) = @c = 1; end
class Z; attr_reader :c; def freeze = raise("called"); def initialize_clone(o, **) = @c = 1; end
class R; def initialize_clone(o) = raise("boom"); end
class A < Array; attr_reader :c; def initialize_clone(o, **) = (super; push(9)); end
class T < String; def initialize_clone(o, **) = (super; self << "!"); end
[F, C, B].each { |k| [nil, true, false].each { |f| t { o = k.new.freeze; x = o.clone(freeze: f); [x.frozen?, x.instance_variables, x.instance_variable_get(:@c), o.frozen?] }; t { x = k.new.clone(freeze: f); [x.frozen?, x.instance_variables] } } }
t { x = F.new.freeze.clone; [x.log, x.frozen?] }
t { o = Object.instance_method(:freeze).bind_call(Z.new); x = o.clone; [x.c, x.frozen?] }
t { x = Z.new.clone(freeze: true); [x.c, x.frozen?] }
t { R.new.freeze.clone }
t { x = A.new([1]).freeze.clone; [x, x.frozen?] }
t { x = T.new("a").freeze.clone; [x, x.frozen?] }
t { o = F.new; def o.s = 1; o.freeze; x = o.clone; [x.s, x.frozen?, x.singleton_class.frozen?] }
t { x = F.new.freeze.dup; [x.frozen?, x.log] }
$out.join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `[true, [:@log], nil, true]
[false, [:@log]]
[true, [:@log], nil, true]
[true, [:@log]]
[false, [:@log], nil, true]
[false, [:@log]]
[true, [:@c], 1, true]
[false, [:@c]]
[true, [:@c], 1, true]
[true, [:@c]]
[false, [:@c], 1, true]
[false, [:@c]]
[true, [:@c], [1, false], true]
[false, [:@c]]
[true, [:@c], [1, false], true]
[true, [:@c]]
[false, [:@c], [1, false], true]
[false, [:@c]]
[:none, true]
[1, true]
[1, true]
RuntimeError: boom
[[1, 9], true]
["a!", true]
[1, true, true]
[false, nil]`
	if got := mrb.String(v); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Argument count errors and arity of methods with keywords and **nil, and
// frozen singleton classes (CRuby's results).
func TestCountsArityFrozen(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
$out = []
def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message.sub(/0x\h+/, "")}"; end; $out << r; end
def req1(a, k: 0) = [a, k]
def rk(a, k:) = [a, k]
def two(a:, b:) = [a, b]
def ob(a, b = 1, *c, k:) = k
def oo(a, b = 1, k:, j: 2) = k
def kr(a, **o) = [a, o]
def nn(a, **nil) = a
def n0(**nil) = 1
def pl(a) = a
t { req1(k: 1) }
t { req1(1, 2, k: 1) }
t { req1(1, 2, 3) }
t { req1 }
t { rk }
t { rk(k: 1) }
t { rk(1, 2, k: 1) }
t { two(1, a: 1, b: 2) }
t { two({a: 1}) }
t { ob }
t { ob(k: 1) }
t { oo(1, 2, 3, k: 1) }
t { oo }
t { kr(z: 1) }
t { kr }
t { nn(a: 1) }
t { nn }
t { nn(1, 2) }
t { n0(1) }
t { pl(k: 1) }
t { pl(1, k: 1) }
t { pl }
t { ->(a, k: 1) { a }.call(k: 2) }
t { ->(a, k:) { a }.call }
t { ->(a, k:) { a }.call(*(1..20), k: 3) }
class Object; define_method(:dm) { |a, k:| a }; end
t { dm }
t { dm(k: 1) }
class C; def initialize(a, k:) = 1; end
t { C.new }
t { C.new(k: 1) }
t { C.new(1, 2, k: 1) }
t { send(:rk, k: 1) }
t { method(:rk).call(k: 1) }
t { ruby = ->(a, b = 2, k:, j:) { 1 }; ruby.call(1, 2, 3, k: 1, j: 2) }
t { [method(:nn).arity, method(:n0).arity, ->(**nil) {}.arity, ->(a, **nil) {}.arity, ->(a, b = 1, **nil) {}.arity, proc { |a, **nil| }.arity, method(:nn).unbind.arity] }
t { [method(:rk).arity, method(:kr).arity, method(:req1).arity, method(:oo).arity, ->(a, *b, **nil) {}.arity] }
t { [method(:nn).to_proc.arity, ->(k: 1) {}.arity, ->(k:) {}.arity] }
class M; def nn(a, **nil) = a; end
t { M.instance_method(:nn).arity }
t { "a".clone(freeze: 3) }
t { "a".clone(freeze: "x") }
t { 5.clone(freeze: 1) }
t { Object.new.clone(freeze: []) }
t { Object.new.clone(1) }
t { Object.new.clone(z: 1) }
t { 5.clone(freeze: false) }
t { o = Object.new; def o.s = 1; o.freeze; [o.singleton_class.frozen?, o.clone.singleton_class.frozen?, o.clone(freeze: false).singleton_class.frozen?, o.dup.singleton_class.frozen?] }
t { o = Object.new; def o.s = 1; c = o.clone(freeze: true); [c.singleton_class.frozen?, o.singleton_class.frozen?] }
t { o = Object.new.freeze; [o.singleton_class.frozen?, o.clone.singleton_class.frozen?] }
t { o = Object.new; def o.s = 1; o.freeze; c = o.clone; def c.z = 1 }
t { o = Object.new.freeze; def o.z = 1 }
t { o = Object.new; o.singleton_class; o.freeze; o.singleton_class.frozen? }
t { [method(:nn).to_proc.parameters, method(:rk).to_proc.parameters, method(:rk).to_proc.lambda?] }
t { [->(a = 1, **nil) {}.arity, ->(*a, **nil) {}.arity, ->(a, b = {x: 1}, **nil) { a }.arity, ->(a = 1, **r) {}.arity] }
t { String.singleton_class.frozen? }
$out.join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 3, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 2, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 1, expected 0; required keywords: a, b)
ArgumentError: wrong number of arguments (given 1, expected 0; required keywords: a, b)
ArgumentError: wrong number of arguments (given 0, expected 1+; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1+; required keyword: k)
ArgumentError: wrong number of arguments (given 3, expected 1..2; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1..2; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: no keywords accepted
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 1, expected 0)
{k: 1}
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 20, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 2, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 3, expected 1..2; required keywords: k, j)
[1, 0, 0, 1, -2, 1, 1]
[2, -2, -2, -3, -2]
[1, -1, 1]
1
ArgumentError: unexpected value for freeze: Integer
ArgumentError: unexpected value for freeze: String
ArgumentError: unexpected value for freeze: Integer
ArgumentError: unexpected value for freeze: Array
ArgumentError: wrong number of arguments (given 1, expected 0)
ArgumentError: unknown keyword: :z
ArgumentError: can't unfreeze Integer
[true, true, false, false]
[true, false]
[true, true]
FrozenError: can't modify frozen Object: #<Object:>
FrozenError: can't modify frozen Object: #<Object:>
true
[[[:req, :a], [:nokey]], [[:req, :a], [:keyreq, :k]], true]
[-1, -1, -2, -1]
false`
	if got := mrb.String(v); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// send(:define_method), Data's keyword errors, keywords given with an Array
// to a block, the default of a **h (CRuby's results).
func TestDefineMethodSplats(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
$out = []
def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; $out << r; end
class K
  send(:define_method, :a1) { |a| a }
  send(:define_method, :a2) { |a, b| [a, b] }
  __send__(:define_method, :a3) { |a, k:| [a, k] }
  public_send(:define_method, :a4) { |a, b = 2| return [a, b] }
  send("define_method", :a5) { |a, b| [a, b] }
  [:a6, :a7].each { |n| send(:define_method, n) { |a, b| return [n, a, b] } }
end
K.send(:define_method, :b1) { |a, b| [a, b] }
K.send(:define_method, :b2) { |a| return a }
o = K.new
o.send(:define_singleton_method, :s1) { |a, b| return [a, b] }
x = :define_method
K.send(x, :b3) { |a, b| [a, b] }
t { o.a1 }
t { o.a1([1, 2]) }
t { o.a2([1, 2]) }
t { o.a2(1, 2) }
t { o.a3(k: 1) }
t { o.a4([1, 2]) }
t { o.a4 }
t { o.a5([1, 2]) }
t { o.a6([1, 2]) }
t { o.a7(1, 2) }
t { o.b1([1, 2]) }
t { o.b2(4) }
t { o.b2 }
t { o.s1([1]) }
t { o.s1(1, 2) }
t { o.b3([1, 2]) }
t { [o.method(:a1).arity, o.method(:a2).arity, o.method(:a4).arity, o.method(:b1).arity, o.method(:b3).arity] }
t { o.method(:b1).parameters }
t { [1, 2].send(:each_with_index) { |a, i| } }
t { [[1, 2]].send(:map) { |a, b| b } }
D = Data.define(:x, :y, :w)
t { D.new(x: 1, z: 2, q: 3) }
t { D.new(x: 1, y: 2, w: 3, z: 4, q: 5) }
t { D.new(x: 1, y: 2) }
t { D.new(1, 2, 3).with(z: 1) }
t { D.new(1, 2, 3, 4) }
t { proc { |a, b = 5, *c, k: 1| [a, b, c, k] }.call([1, 2, 3], k: 4) }
t { proc { |a, b = 5, *c, k: 1| [a, b, c, k] }.call([1, 2, 3]) }
t { proc { |a, b, k: 1| [a, b, k] }.call([1, 2], k: 3) }
t { proc { |a, k: 1| [a, k] }.call([1, 2], k: 3) }
t { proc { |a, b, **k| [a, b, k] }.call([1, 2], k: 3) }
t { proc { |a, b, **k| [a, b, k] }.call([1, 2], **{}) }
t { proc { |a, b| [a, b] }.call([1, 2], k: 3) }
t { proc { |a, *b, k: 0| [a, b, k] }.call([1, 2], k: 3) }
t { proc { |a, b, k:| [a, b, k] }.call([1, 2], k: 3) }
def y1 = yield([1, 2], k: 3)
def y2 = yield([1, 2])
t { y1 { |a, b, k: 0| [a, b, k] } }
t { y2 { |a, b, k: 0| [a, b, k] } }
t { y1 { |a, *b, **k| [a, b, k] } }
t { instance_exec([1, 2], k: 3) { |a, b, k: 0| [a, b, k] } }
def rk(**k) = k
def ra(a, *r, j: 0, **k) = k
def rb(k: 1, **o) = o
def fw(**) = rk(**)
def df(h) = [h.default, h.default_proc.nil?, h.compare_by_identity?]
$d = Hash.new(5); $d[:a] = 1
$p = Hash.new { |h, q| 7 }; $p[:a] = 1
$i = {}.compare_by_identity; $i["a"] = 1
t { df(rk(**$d)) }
t { df(rk(**$p)) }
t { df(rk(**$i)) }
t { df(ra(1, **$d)) }
t { df(rb(**$d)) }
t { df(rk(**$d, b: 1)) }
t { df(rk(b: 1, **$d)) }
t { df(rk(**$d, **$i)) }
t { df(fw(**$d)) }
t { df({**$d}) }
t { df({**$i}) }
t { df(rk(a: 1)) }
def sb(**k) = [k, k.size]
t { sb(**$i, "a" => 2, c: 3) }
t { h = {}.compare_by_identity; h["a".dup] = 1; h["a".dup] = 2; [{**h}.size, {**h, b: 1}] }
t { h = {**$i, b: 1}; [h.compare_by_identity?, {**$d, **$i}.compare_by_identity?, {b: 1, **$i}.compare_by_identity?] }
t { h = $d; df(rk(**h)) }
t { h = $d; a = [1]; df(ra(*a, **h)) }
t { h = {a: 1}; k = rk(**h); k[:b] = 1; h }
t { e = Hash.new(3); df(rk(**e)) }
t { rk(**nil) }
t { o = Object.new; def o.to_hash = {q: 1}; rk(**o) }
t { x, y = {a: 1}, {a: 3, b: 4}; {**x, a: 2, **y} }
t { x = rk(**$d); x[:n] = 1; $d.key?(:n) }
t { $d.freeze; rk(**$d).frozen? }
t { proc { |**k| df(k) }.call(**$d) }
t { df(method(:rk).call(**$d)) }
t { df(send(:rk, **$d)) }
$out.join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `ArgumentError: wrong number of arguments (given 0, expected 1)
[1, 2]
ArgumentError: wrong number of arguments (given 1, expected 2)
[1, 2]
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
[[1, 2], 2]
ArgumentError: wrong number of arguments (given 0, expected 1..2)
ArgumentError: wrong number of arguments (given 1, expected 2)
ArgumentError: wrong number of arguments (given 1, expected 2)
[:a7, 1, 2]
ArgumentError: wrong number of arguments (given 1, expected 2)
4
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 1, expected 2)
[1, 2]
ArgumentError: wrong number of arguments (given 1, expected 2)
[1, 2, -2, 2, 2]
[[:req, :a], [:req, :b]]
[1, 2]
[2]
ArgumentError: missing keywords: :y, :w
ArgumentError: unknown keywords: :z, :q
ArgumentError: missing keyword: :w
ArgumentError: unknown keyword: :z
ArgumentError: wrong number of arguments (given 4, expected 0..3)
[[1, 2, 3], 5, [], 4]
[1, 2, [3], 1]
[[1, 2], nil, 3]
[[1, 2], 3]
[[1, 2], nil, {k: 3}]
[[1, 2], nil, {}]
[[1, 2], {k: 3}]
[[1, 2], [], 3]
[[1, 2], nil, 3]
[[1, 2], nil, 3]
[1, 2, 0]
[[1, 2], [], {k: 3}]
[[1, 2], nil, 3]
[5, true, false]
[nil, false, false]
[nil, true, true]
[5, true, false]
[5, true, false]
[nil, true, false]
[nil, true, false]
[nil, true, false]
[5, true, false]
[5, true, false]
[nil, true, true]
[nil, true, false]
[{"a" => 1, "a" => 2, c: 3}, 3]
[2, {"a" => 1, "a" => 2, b: 1}]
[true, false, false]
[5, true, false]
[5, true, false]
{a: 1}
[3, true, false]
{}
{q: 1}
{a: 3, b: 4}
false
false
[5, true, false]
[5, true, false]
[5, true, false]`
	if got := mrb.String(v); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// TestInterruptedWaits: Thread#raise and Timeout end a wait for a child with
// their exception, and a later wait still finds the child, as in MRI.
func TestInterruptedWaits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep(1)")
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	for _, tc := range []struct{ name, wait, again string }{
		{"system", `system("sleep 0.5")`, `Process.wait > 0`},
		{"backtick", "`sleep 0.5`", `Process.wait > 0`},
		{"wait", `Process.wait($pid = spawn("sleep 0.5"))`, `Process.wait($pid) == $pid && $?.success?`},
		{"wait2", `Process.wait2($pid = spawn("sleep 0.5"))`, `Process.wait2($pid)[0] == $pid`},
		{"wait any", `$pid = spawn("sleep 0.5"); Process.wait`, `Process.wait == $pid`},
		{"waitall", `$pid = spawn("sleep 0.5"); Process.waitall`, `Process.waitall.map(&:first) == [$pid]`},
		{"WNOHANG", `Process.wait($pid = spawn("sleep 0.5"))`,
			`r = Process.wait($pid, Process::WNOHANG); sleep 0.8; r.nil? && Process.wait($pid, Process::WNOHANG) == $pid`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ret, err := mrb.Eval(`
th = Thread.new do
  Thread.current.report_on_exception = false
  begin; ` + tc.wait + `; :returned; rescue ArgumentError => e; e.message; end
end
sleep 0.1
th.raise(ArgumentError, "hey")
[th.value, (begin; ` + tc.again + `; end), (begin; Process.wait; rescue Errno::ECHILD; :none; end)].inspect`)
			assert.NilError(t, err)
			if ret.String() != `["hey", true, :none]` {
				t.Error(ret.String())
			}
		})
	}
}
