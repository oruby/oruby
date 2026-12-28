package pure

import "testing"

func evalPureRactor(t *testing.T, mrb *MrbState, src string) Value {
	t.Helper()
	bin := compile(t, src, false)
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatalf("ReadIrep failed: %v", err)
	}
	v, err := mrb.RunIrep(lb.Irep)
	if err != nil {
		t.Fatalf("RunIrep failed: %v", err)
	}
	return v
}

func TestPureRactorBasicAndParallel(t *testing.T) {
	sr := NewSharedRuntime()
	mrb := OpenShared(sr)
	defer mrb.Close()

	v := evalPureRactor(t, mrb, `
		ractors = (1..4).map do |i|
			Ractor.new(i, name: "w") do |n|
				s = 0
				j = 0
				while j < 5000
					s += j
					j += 1
				end
				[Ractor.current.name, Ractor.main?, n, s]
			end
		end
		ractors.map(&:value)
	`)
	ary := v.ary().slice()
	if len(ary) != 4 {
		t.Fatalf("len = %d, want 4", len(ary))
	}
	for i, item := range ary {
		row := item.ary().slice()
		if mrb.String(row[0]) != "w" || row[1].Bool() || row[2].Int() != int64(i+1) || row[3].Int() != 12497500 {
			t.Fatalf("row %d unexpected", i)
		}
	}
}

func TestPureRactorMessagingPortSelectAndIsolation(t *testing.T) {
	sr := NewSharedRuntime()
	mrb := OpenShared(sr)
	defer mrb.Close()

	v := evalPureRactor(t, mrb, `
		p1 = Ractor::Port.new
		r1 = Ractor.new(p1) do |port|
			x = Ractor.receive
			port.send(x * 2)
			Ractor.yield(x + 1)
			x + 10
		end
		r1.send(20)
		from_port = p1.receive
		y1 = r1.take
		y2 = r1.take

		mutable = +"abc"
		iso_err = false
		begin
			Ractor.new { mutable }
		rescue Ractor::IsolationError
			iso_err = true
		end

		buf = +"move_me"
		r2 = Ractor.new { Ractor.receive }
		r2.send(buf, move: true)
		moved_err = false
		begin
			r2.send(buf)
		rescue Ractor::MovedError
			moved_err = true
		end
		[from_port, y1, y2, iso_err, moved_err, r2.value == "move_me"]
	`)
	a := v.ary().slice()
	if a[0].Int() != 40 || a[1].Int() != 21 || a[2].Int() != 30 || !a[3].Bool() || !a[4].Bool() || !a[5].Bool() {
		t.Fatalf("unexpected results: %v", a)
	}
}

func TestPureRactorReuseIsolation(t *testing.T) {
	sr := NewSharedRuntime()
	mrb := OpenShared(sr)
	defer mrb.Close()

	v := evalPureRactor(t, mrb, `
		r1 = Ractor.new { Ractor[:secret] = :leaked; :ok1 }.value
		r2 = Ractor.new { Ractor[:secret].nil? }.value
		r3 = Ractor.new { $ractor_dirty_gv = 123; :ok3 }.value
		r4 = Ractor.new { $ractor_dirty_gv.nil? }.value
		[r1 == :ok1, r2, r3 == :ok3, r4]
	`)
	a := v.ary().slice()
	for i := 0; i < 4; i++ {
		if !a[i].Bool() {
			t.Fatalf("reuse isolation check %d failed", i)
		}
	}
}

func BenchmarkPureRactorSpawn(b *testing.B) {
	t := &testing.T{}
	bin := compile(t, `Ractor.new(21) { |n| n * 2 }.value`, false)
	if t.Failed() {
		b.Skip("mrbc not available")
	}
	sr := NewSharedRuntime()
	mrb := OpenShared(sr)
	defer mrb.Close()
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		v, err := mrb.RunIrep(lb.Irep)
		if err != nil || v.Int() != 42 {
			b.Fatalf("bench failed: %v %v", v, err)
		}
	}
}

func BenchmarkPureRactorParallel(b *testing.B) {
	t := &testing.T{}
	bin := compile(t, `
		(1..4).map { |k|
			Ractor.new(k) { |n|
				s = 0; j = 0
				while j < 5000; s += j; j += 1; end
				s + n
			}
		}.map(&:value)
	`, false)
	if t.Failed() {
		b.Skip("mrbc not available")
	}
	sr := NewSharedRuntime()
	mrb := OpenShared(sr)
	defer mrb.Close()
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		v, err := mrb.RunIrep(lb.Irep)
		if err != nil || len(v.ary().slice()) != 4 {
			b.Fatalf("bench failed: %v", err)
		}
	}
}
