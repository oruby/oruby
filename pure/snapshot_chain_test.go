package pure

import "testing"

func TestSnapshotChainDirectCall(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	load := func(src string) {
		t.Helper()
		if _, err := mrb.LoadIrepBytes(compile(t, src, true)); err != nil {
			t.Fatal(err)
		}
	}

	load(`
module SnapshotRequestHelpers
  KEY = "known".freeze
  def header = get_header(KEY)
end
module SnapshotRequestEnv
  def get_header(key) = @env[key]
end
class SnapshotRequest
  include SnapshotRequestHelpers, SnapshotRequestEnv
  def initialize(env) = @env = env
end
def snapshot_chain_entry(request) = request.header
$request = SnapshotRequest.new({"known" => :expected})
3.times { raise unless snapshot_chain_entry($request) == :expected }
`)
	key := mrb.Intern("KEY")
	mid := mrb.Intern("get_header")
	aref := mrb.Intern("[]")
	iv := mrb.Intern("@env")
	ordinaryCalls, directCalls := 0, 0
	install := func(owner, name string, want AotSnapshotChainSpec, run AotFunc, fast func(*MrbState, Value, Value) (Value, bool)) []byte {
		t.Helper()
		method, _ := mrb.FindMethod(mrb.ClassGet(owner), mrb.Intern(name))
		body := DumpIrep(mrb, method.Proc.Irep(), DumpDebugInfo, "")
		shape, err := mrb.AotReadSnapshotChain(body)
		if err != nil || shape != want {
			t.Fatalf("%s#%s shape = %+v, %v", owner, name, shape, err)
		}
		ok, err := mrb.AotAttachSnapshotChain(owner, name, body, want, run, fast)
		if !ok || err != nil {
			t.Fatalf("%s#%s install = %v, %v", owner, name, ok, err)
		}
		return body
	}

	indexSpec := AotSnapshotChainSpec{IVar: "@env"}
	index := func(mrb *MrbState, self Value, args []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
		ordinaryCalls++
		return mrb.AotCall1(self, mrb.IVGet(self, iv), aref, args[0], false)
	}
	fast := func(mrb *MrbState, self, arg Value) (Value, bool) {
		v, ok := mrb.AotSnapshotStringIndex(mrb.IVGet(self, iv), arg)
		if ok {
			directCalls++
		}
		return v, ok
	}
	captured := install("SnapshotRequestEnv", "get_header", indexSpec, index, fast)
	install("SnapshotRequestHelpers", "header", AotSnapshotChainSpec{Constant: "KEY", Send: "get_header"},
		func(mrb *MrbState, self Value, _ []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
			v, err := mrb.AotSnapshotConst(key)
			if err != nil {
				return nilValue, err
			}
			return mrb.AotSnapshotCall1(self, mid, v)
		}, nil)
	load(`
2.times { raise unless snapshot_chain_entry($request) == :expected }
$old = $request.method(:get_header)
raise unless $old.call("known") == :expected
cached = Hash.new { |h, key| h[key] = :default }
cached["other"] = 1
raise unless snapshot_chain_entry(SnapshotRequest.new(cached)) == :default
mixed = {"known" => :mixed, some: 1}
raise unless snapshot_chain_entry(SnapshotRequest.new(mixed)) == :mixed
class Hash
  alias_method :original_aref, :[]
  def [](key) = key == "known" ? :hash_override : original_aref(key)
end
raise unless snapshot_chain_entry($request) == :hash_override
class Hash
  alias_method :[], :original_aref
  private :[]
end
begin
  snapshot_chain_entry($request)
  raise "direct path ignored private Hash#[]"
rescue NoMethodError
end
class Hash
  public :[]
end
SnapshotRequestHelpers.send(:remove_const, :KEY)
SnapshotRequestHelpers::KEY = "changed"
$changed = SnapshotRequest.new({"known" => :expected, "changed" => :new_key})
raise unless snapshot_chain_entry($changed) == :new_key
module HeaderOverride
  def get_header(key) = :prepended
end
class SnapshotRequest
  prepend HeaderOverride
end
raise unless snapshot_chain_entry($request) == :prepended
module HeaderOverride
  remove_method :get_header
end
module SnapshotRequestEnv
  def get_header(key) = :redefined
end
raise unless snapshot_chain_entry($request) == :redefined
raise unless $old.call("known") == :expected
begin
  $old.call
  raise "missing arity check"
rescue ArgumentError
end
`)
	if directCalls != 3 || ordinaryCalls != 6 {
		t.Fatalf("direct calls = %d, ordinary calls = %d", directCalls, ordinaryCalls)
	}
	if ok, err := mrb.AotAttachSnapshotChain("SnapshotRequestEnv", "get_header", captured, indexSpec, index, fast); ok || err != nil {
		t.Fatalf("stale install = %v, %v", ok, err)
	}
}
