package pure

import "testing"

// The allocation-free forms are chosen at decode time: `[x, y].hash`
// (opArrayHash) and argument forwarding (opFwdSend, also for `...`).
func TestFusedAllocationFreeOps(t *testing.T) {
	bin := compile(t, `
class F
  def h(a, b) = [a, b].hash
  def fwd(...) = t.m(...)
  def expl(*a, **k, &b) = t.m(*a, **k, &b)
  def blk_only(*a, &b) = t.m(*a, &b)
  def own(...) = mine(...)
end
`, true)
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}
	cls := mrb.ClassGet("F")
	for name, want := range map[string]Opcode{"h": opArrayHash, "fwd": opFwdSend, "expl": opFwdSend, "blk_only": opFwdSend, "own": opFwdSend} {
		m, _ := mrb.FindMethod(cls, mrb.Intern(name))
		if m.Proc == nil || m.Proc.irep == nil {
			t.Fatalf("%s: no bytecode method", name)
		}
		found := false
		for _, in := range m.Proc.irep.decode(mrb).insns {
			found = found || in.op() == want
		}
		if !found {
			t.Errorf("F#%s: no opcode %d in the decoded code", name, want)
		}
	}
}
