package pure

import "testing"

func TestEncodingNameList(t *testing.T) {
	got, err := run(t, `p %w[UTF-8 ASCII-8BIT BINARY Windows-1252 CP1252 Shift_JIS].all? { |name| Encoding.name_list.include?(name) }`)
	if err != nil || got != "true\n" {
		t.Fatalf("Encoding.name_list: %q, %v", got, err)
	}
}
