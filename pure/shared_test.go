package pure

import (
	"sync"
	"testing"
)

func TestSharedRuntimeConcurrent(t *testing.T) {
	shared := NewSharedRuntime()
	bin := compile(t, `
class SharedWorkerBox
  def initialize(base)
    @base = base
  end

  def compute(n)
    sum = @base
    i = 0
    while i < n
      sum += i
      i += 1
    end
    [sum, "tag:#{sum}"]
  end

  def raise_and_line
    raise "boom"
  rescue => e
    e.backtrace.first
  end
end
`, true)
	callBin := compile(t, `SharedWorkerBox.new(10).compute(5)`, false)
	raiseBin := compile(t, `SharedWorkerBox.new(0).raise_and_line`, false)

	const workers = 4
	const iters = 20

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			mrb := OpenShared(shared)
			defer mrb.Close()

			ir, err := shared.getOrLoadIrep("test:box", bin, nil)
			if err != nil {
				errs <- err
				return
			}
			if _, err := mrb.RunIrep(ir); err != nil {
				errs <- err
				return
			}
			mrb.clearIrepCode(ir)

			for i := 0; i < iters; i++ {
				callIR, err := shared.getOrLoadIrep("test:call", callBin, nil)
				if err != nil {
					errs <- err
					return
				}
				v, err := mrb.RunIrep(callIR)
				if err != nil {
					errs <- err
					return
				}
				if got := mrb.inspectString(v); got != `[20, "tag:20"]` {
					t.Errorf("worker %d iter %d: got %s, want [20, \"tag:20\"]", w, i, got)
					return
				}
				raiseIR, err := shared.getOrLoadIrep("test:raise", raiseBin, nil)
				if err != nil {
					errs <- err
					return
				}
				loc, err := mrb.RunIrep(raiseIR)
				if err != nil {
					errs <- err
					return
				}
				if loc.String() == "" {
					t.Errorf("worker %d iter %d: empty backtrace line", w, i)
					return
				}
				sym := mrb.Intern("worker_sym_" + string(rune('a'+w)))
				if mrb.Name(sym) == "" {
					t.Errorf("worker %d: empty symbol name", w)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestSharedRuntimeShapesConcurrent(t *testing.T) {
	shared := NewSharedRuntime()
	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			mrb := OpenShared(shared)
			defer mrb.Close()
			obj := mrb.newObject(mrb.objectClass, 0).Value()
			for i := 0; i < 40; i++ {
				name := "@iv_" + string(rune('a'+i%26)) + "_" + string(rune('0'+i/26))
				if err := mrb.SetIV(obj, name, IntValue(int64(i+w))); err != nil {
					errs <- err
					return
				}
			}
			for pass := 0; pass < 6; pass++ {
				for i := 0; i < 40; i++ {
					name := "@iv_" + string(rune('a'+i%26)) + "_" + string(rune('0'+i/26))
					v := mrb.GetIV(obj, name)
					if v.Int() != int64(i+w) {
						t.Errorf("worker %d iv %d: got %d, want %d", w, i, v.Int(), i+w)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
