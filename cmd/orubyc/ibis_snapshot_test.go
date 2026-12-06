package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseCallProfileSelectors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.log")
	content := `
sends: 22162.0 per unit, 3091 distinct
 1655.00  [go]  Hash#[]
  162.00  [vm]  Concurrent::Map#[]
  133.00  [vm]  ActionDispatch::Request#get_header
  123.00  [vm]  String#blank?
  100.00  [vm]  #<Class:ActiveSupport::IsolatedExecutionState>#[]
   93.00  [vm]  #<Class:I18n>#config
   25.00  [vm]  #<Class:0x00007b1e435b1830>#request
   24.00  [vm]  ActionDispatch::Request#get_header
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parseCallProfileSelectors(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Concurrent::Map#[]",
		"ActionDispatch::Request#get_header",
		"String#blank?",
		"ActiveSupport::IsolatedExecutionState.[]",
		"I18n.config",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
