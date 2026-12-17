package pure

import (
	"strings"
	"testing"
)

func TestLazyExceptionBacktrace(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
def inner_raise
  raise "boom"
end

def rescue_without_bt
  inner_raise
rescue => e
  e.message
end

def rescue_with_bt
  inner_raise
rescue => e
  e.backtrace
end

def rescue_set_bt
  inner_raise
rescue => e
  e.set_backtrace(["custom:1:in 'foo'"])
  e.backtrace
end

[rescue_without_bt, rescue_with_bt.first, rescue_set_bt]
`, true)

	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	got := mrb.inspectString(v)
	if !strings.HasPrefix(got, `["boom", "`) || !strings.Contains(got, `t.rb:3:in 'inner_raise'", ["custom:1:in 'foo'"]]`) {
		t.Fatalf("got %s", got)
	}
}
