package view

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestJSONStringRailsSeparators(t *testing.T) {
	input := "&<tag>\u2028\u2029" + `\u2028\"\\`
	for _, escape := range []bool{false, true} {
		var b bytes.Buffer
		WriteJSONString(&b, input, escape)
		var decoded string
		if err := json.Unmarshal(b.Bytes(), &decoded); err != nil || decoded != input {
			t.Fatalf("JSON string changed: %q, %v", b.String(), err)
		}
		if strings.ContainsRune(b.String(), '\u2028') == escape {
			t.Fatalf("unexpected separator encoding: %q", b.String())
		}
		if !strings.Contains(b.String(), `\u003c`) {
			t.Fatalf("expected Rails HTML escaping: %q", b.String())
		}
	}
	var b bytes.Buffer
	WriteJSONTime(&b, time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC))
	if b.String() != `"2026-01-02T03:04:05.123Z"` {
		t.Fatal(b.String())
	}
}
