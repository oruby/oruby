package pure

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ORUBY_CRASH_LOG keeps the report of a panic in a goroutine of its own,
// which no recover of ours can catch.
func TestCrashLog(t *testing.T) {
	if os.Getenv("ORUBY_CRASH_TEST") != "" {
		done := make(chan struct{})
		go func() {
			defer close(done)
			panic("crash-log-test")
		}()
		<-done
		return
	}
	log := filepath.Join(t.TempDir(), "crash.log")
	cmd := exec.Command(os.Args[0], "-test.run", "^TestCrashLog$")
	cmd.Env = append(os.Environ(), "ORUBY_CRASH_TEST=1", "ORUBY_CRASH_LOG="+log, "GOTRACEBACK=")
	if err := cmd.Run(); err == nil {
		t.Fatal("the child did not crash")
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"oruby: pid ", "panic: crash-log-test", "goroutine "} {
		if !strings.Contains(s, want) {
			t.Errorf("crash log has no %q:\n%s", want, s)
		}
	}
}
