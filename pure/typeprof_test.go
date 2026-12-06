package pure

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectMethodTypeFeedback(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	_, err := mrb.LoadIrepBytes(compile(t, `
module TypeProfFix
  class Worker
    def run(h, s)
      h.key?(:a) if !s.empty?
    end
    def poly(x)
      x.to_s
    end
  end
end
w = TypeProfFix::Worker.new
3.times do
  w.run({ a: 42 }, "ok")
  w.poly(1)
  w.poly("hi")
end
`, true))
	if err != nil {
		t.Fatal(err)
	}

	tf := mrb.CollectAllTypeFeedback()
	runFB, ok := tf.Methods["TypeProfFix::Worker#run"]
	if !ok || len(runFB.Sites) < 2 {
		t.Fatalf("missing feedback for Worker#run: %+v", runFB)
	}
	seenHash, seenStr := false, false
	for _, s := range runFB.Sites {
		if s.Mid == "key?" && len(s.RecvClasses) == 1 && s.RecvClasses[0] == "Hash" {
			seenHash = true
		}
		if s.Mid == "empty?" && len(s.RecvClasses) == 1 && s.RecvClasses[0] == "String" {
			seenStr = true
		}
	}
	if !seenHash || !seenStr {
		t.Fatalf("expected Hash#[] and String#empty? in %+v", runFB.Sites)
	}

	polyFB, ok := tf.Methods["TypeProfFix::Worker#poly"]
	if !ok || len(polyFB.Sites) == 0 || len(polyFB.Sites[0].RecvClasses) != 2 {
		t.Fatalf("expected 2 receiver classes for Worker#poly: %+v", polyFB)
	}

	out := filepath.Join(t.TempDir(), "tf.json")
	if err := mrb.DumpTypeFeedback(out); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Fatalf("DumpTypeFeedback failed: %v", err)
	}
}
