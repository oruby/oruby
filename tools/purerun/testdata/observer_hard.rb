require "observer"

class Subject
  include Observable
  attr_reader :value
  def value=(v)
    @value = v
    changed
    notify_observers(v)
  end
end

class Recorder
  attr_reader :events
  def initialize(tag = :rec)
    @tag = tag
    @events = []
  end
  def update(*args, **kw)
    @events << (kw.empty? ? [@tag, args] : [@tag, args, kw])
  end
  def custom_cb(*args)
    @events << [:custom, @tag, args]
  end
  def kw_cb(a:, b: 2)
    @events << [:kw, a, b]
  end
end

class NoUpdate; end

# --- add_observer / count_observers / delete_observer / delete_observers ---
t("count_observers: starts at 0") { Subject.new.count_observers }
t("add_observer: increments count") {
  s = Subject.new
  s.add_observer(Recorder.new)
  s.count_observers
}
t("add_observer: multiple observers") {
  s = Subject.new
  s.add_observer(Recorder.new(:a))
  s.add_observer(Recorder.new(:b))
  s.count_observers
}
t("add_observer: duplicate observer does not double count") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.add_observer(r)
  s.count_observers
}
t("add_observer: duplicate overwrites callback method") {
  s = Subject.new
  r = Recorder.new(:a)
  s.add_observer(r, :update)
  s.add_observer(r, :custom_cb)
  s.changed
  s.notify_observers(1)
  [s.count_observers, r.events]
}
t("add_observer: string method name works") {
  s = Subject.new
  r = Recorder.new(:str)
  s.add_observer(r, "custom_cb")
  s.changed
  s.notify_observers(42)
  r.events
}
t("add_observer: missing method raises NoMethodError") {
  Subject.new.add_observer(NoUpdate.new)
}
t("add_observer: missing custom method raises NoMethodError") {
  Subject.new.add_observer(Recorder.new, :no_such_cb)
}
t("add_observer: Proc with :call") {
  seen = []
  s = Subject.new
  s.add_observer(proc { |x| seen << x }, :call)
  s.changed
  s.notify_observers(:ping)
  seen
}
t("add_observer: lambda with :call") {
  seen = []
  s = Subject.new
  s.add_observer(->(a, b) { seen << [a, b] }, :call)
  s.changed
  s.notify_observers(1, 2)
  seen
}
t("delete_observer: removes observer and returns it") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  ret = s.delete_observer(r)
  [ret.equal?(r), s.count_observers]
}
t("delete_observer: unknown observer is safe") {
  s = Subject.new
  s.add_observer(Recorder.new)
  s.delete_observer(Recorder.new)
  s.count_observers
}
t("delete_observers: clears all observers") {
  s = Subject.new
  s.add_observer(Recorder.new(:a))
  s.add_observer(Recorder.new(:b))
  s.delete_observers
  s.count_observers
}
t("delete_observer: stops future notifications") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed; s.notify_observers(1)
  s.delete_observer(r)
  s.changed; s.notify_observers(2)
  r.events
}

# --- changed / changed? ---
t("changed?: starts false") { Subject.new.changed? }
t("changed: sets changed? to true") { s = Subject.new; s.changed; s.changed? }
t("changed: explicit true") { s = Subject.new; s.changed(true); s.changed? }
t("changed: explicit false clears") { s = Subject.new; s.changed; s.changed(false); s.changed? }
t("changed: nil sets false") { s = Subject.new; s.changed; s.changed(nil); s.changed? }
t("changed: truthy integer sets true") { s = Subject.new; s.changed(1); s.changed? }
t("changed: returns true when set true") { Subject.new.changed(true) }
t("changed: returns false when set false") { Subject.new.changed(false) }

# --- notify_observers ---
t("notify_observers: no-op when not changed") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.notify_observers(123)
  r.events
}
t("notify_observers: resets changed? to false") {
  s = Subject.new
  s.add_observer(Recorder.new)
  s.changed
  s.notify_observers
  s.changed?
}
t("notify_observers: resets changed? even with 0 observers") {
  s = Subject.new
  s.changed
  s.notify_observers
  s.changed?
}
t("notify_observers: zero args") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed
  s.notify_observers
  r.events
}
t("notify_observers: single arg") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed
  s.notify_observers(:hello)
  r.events
}
t("notify_observers: multiple args") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed
  s.notify_observers(1, "two", :three)
  r.events
}
t("notify_observers: nil arg passed through") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed
  s.notify_observers(nil)
  r.events
}
t("notify_observers: false arg passed through") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed
  s.notify_observers(false)
  r.events
}
t("notify_observers: calling twice without re-marking notifies once") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed
  s.notify_observers(1)
  s.notify_observers(2)
  r.events
}
t("notify_observers: notifies all registered observers") {
  s = Subject.new
  r1 = Recorder.new(:r1)
  r2 = Recorder.new(:r2)
  r3 = Recorder.new(:r3)
  s.add_observer(r1)
  s.add_observer(r2)
  s.add_observer(r3)
  s.changed
  s.notify_observers(:ev)
  [r1.events, r2.events, r3.events]
}
t("notify_observers: setter helper triggers update") {
  s = Subject.new
  r = Recorder.new(:s)
  s.add_observer(r)
  s.value = 10
  s.value = 20
  r.events
}
t("notify_observers: independent observable instances") {
  s1 = Subject.new
  s2 = Subject.new
  r1 = Recorder.new(:r1)
  r2 = Recorder.new(:r2)
  s1.add_observer(r1)
  s2.add_observer(r2)
  s1.changed; s1.notify_observers(:only_1)
  [r1.events, r2.events]
}
t("notify_observers: custom method name") {
  s = Subject.new
  r = Recorder.new(:c)
  s.add_observer(r, :custom_cb)
  s.changed
  s.notify_observers(7, 8)
  r.events
}
t("notify_observers: keyword arguments forwarded") {
  s = Subject.new
  r = Recorder.new(:k)
  s.add_observer(r, :kw_cb)
  s.changed
  s.notify_observers(a: 5, b: 9)
  r.events
}
t("notify_observers: observer deletes self during update") {
  s = Subject.new
  log = []
  obs = Object.new
  obs.define_singleton_method(:update) do |v|
    log << v
    s.delete_observer(obs)
  end
  s.add_observer(obs)
  s.changed; s.notify_observers(1)
  s.changed; s.notify_observers(2)
  [log, s.count_observers]
}
t("notify_observers: observer deletes other observer during update") {
  s = Subject.new
  r2 = Recorder.new(:r2)
  obs1 = Object.new
  obs1.define_singleton_method(:update) do |_v|
    s.delete_observer(r2)
  end
  s.add_observer(obs1)
  s.add_observer(r2)
  s.changed; s.notify_observers(1)
  s.count_observers
}
t("notify_observers: observer raising propagates and leaves changed? false") {
  s = Subject.new
  bad = Object.new
  bad.define_singleton_method(:update) { |_v| raise "obs_boom" }
  s.add_observer(bad)
  s.changed
  err = nil
  begin
    s.notify_observers(1)
  rescue RuntimeError => e
    err = e.message
  end
  [err, s.changed?]
}
t("notify_observers: mixed custom and default callbacks") {
  s = Subject.new
  r1 = Recorder.new(:d)
  r2 = Recorder.new(:c)
  s.add_observer(r1)
  s.add_observer(r2, :custom_cb)
  s.changed
  s.notify_observers(99)
  [r1.events, r2.events]
}
t("notify_observers: re-entrant changed inside update") {
  s = Subject.new
  log = []
  obs = Object.new
  obs.define_singleton_method(:update) do |v|
    log << v
    if v == 1
      s.changed
      s.notify_observers(2)
    end
  end
  s.add_observer(obs)
  s.changed; s.notify_observers(1)
  log
}
t("notify_observers: returns nil when changed") {
  s = Subject.new
  s.add_observer(Recorder.new)
  s.changed
  s.notify_observers(1)
}
t("notify_observers: returns nil when not changed") {
  Subject.new.notify_observers(1)
}
t("delete_observers: works when already empty") {
  s = Subject.new
  s.delete_observers
  s.count_observers
}
t("delete_observer: returns observer even if not present") {
  s = Subject.new
  r = Recorder.new
  s.delete_observer(r).equal?(r)
}
t("add_observer: works on subclass of Observable class") {
  sub = Class.new(Subject)
  s = sub.new
  r = Recorder.new(:sub)
  s.add_observer(r)
  s.value = 5
  r.events
}
t("notify_observers: hash argument preserved") {
  s = Subject.new
  seen = []
  obs = Object.new
  obs.define_singleton_method(:update) { |h| seen << h }
  s.add_observer(obs)
  s.changed
  s.notify_observers({ a: 1, b: 2 })
  seen
}
t("notify_observers: array argument preserved") {
  s = Subject.new
  seen = []
  obs = Object.new
  obs.define_singleton_method(:update) { |arr| seen << arr }
  s.add_observer(obs)
  s.changed
  s.notify_observers([1, 2, 3])
  seen
}
t("notify_observers: changed(true) then changed(false) skips notify") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.changed(true)
  s.changed(false)
  s.notify_observers(1)
  r.events
}
t("notify_observers: after deleting all observers count is 0") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.delete_observers
  s.changed
  s.notify_observers(1)
  [s.count_observers, r.events]
}
t("add_observer: adding same observer twice notifies once") {
  s = Subject.new
  r = Recorder.new(:once)
  s.add_observer(r)
  s.add_observer(r)
  s.changed
  s.notify_observers(:x)
  r.events
}
t("add_observer: re-adding after delete works") {
  s = Subject.new
  r = Recorder.new(:re)
  s.add_observer(r)
  s.delete_observer(r)
  s.add_observer(r)
  s.changed
  s.notify_observers(:y)
  r.events
}
t("add_observer: observer with kwargs and positional") {
  s = Subject.new
  r = Recorder.new(:pk)
  s.add_observer(r)
  s.changed
  s.notify_observers(1, foo: :bar)
  r.events
}
t("notify_observers: preserves observer with string args") {
  s = Subject.new
  r = Recorder.new(:s)
  s.add_observer(r)
  s.changed
  s.notify_observers("héllo", "🌍")
  r.events
}
t("Observable: module included in class") {
  Subject.include?(Observable)
}
t("add_observer: works on object extended with Observable") {
  o = Object.new
  o.extend(Observable)
  r = Recorder.new(:ext)
  o.add_observer(r)
  o.changed
  o.notify_observers(:hi)
  r.events
}
t("changed: false without prior change stays false") {
  s = Subject.new
  s.changed(false)
  s.changed?
}
t("delete_observer: after delete_observers returns nil or obs") {
  s = Subject.new
  r = Recorder.new
  s.add_observer(r)
  s.delete_observers
  s.delete_observer(r).equal?(r)
}
t("notify_observers: multiple sequential state changes") {
  s = Subject.new
  r = Recorder.new(:seq)
  s.add_observer(r)
  3.times { |i| s.value = i }
  r.events
}
t("count_observers: tracks add and delete accurately") {
  s = Subject.new
  r1 = Recorder.new(1)
  r2 = Recorder.new(2)
  c0 = s.count_observers
  s.add_observer(r1)
  c1 = s.count_observers
  s.add_observer(r2)
  c2 = s.count_observers
  s.delete_observer(r1)
  c3 = s.count_observers
  [c0, c1, c2, c3]
}
