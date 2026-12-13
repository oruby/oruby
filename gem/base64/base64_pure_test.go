//go:build oruby_pure

package base64

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	oruby "github.com/oruby/oruby/rt"
)

func evalPureBase64(t *testing.T, mrb *oruby.MrbState, ruby string) (oruby.Value, error) {
	t.Helper()
	mrbc, err := filepath.Abs("../../mruby/build/host/bin/mrbc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mrbc); err != nil {
		t.Skip("mrbc not built (run make)")
	}
	dir := t.TempDir()
	rb := filepath.Join(dir, "t.rb")
	out := filepath.Join(dir, "t.mrb")
	if err := os.WriteFile(rb, []byte(ruby), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command(mrbc, "-o", out, rb).CombinedOutput(); err != nil {
		t.Fatalf("mrbc: %v\n%s", err, b)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return mrb.LoadIrepBytes(bin)
}

func testBase64Pure(t *testing.T, ruby, result string) {
	t.Helper()
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	v, err := evalPureBase64(t, mrb, ruby)
	if err != nil {
		t.Fatal(err)
	}
	if mrb.String(v) != result {
		t.Errorf("Decoded string not OK, expected:\n%q\ngot:\n%q", result, mrb.String(v))
	}
}

func TestBase64PureCompatibility(t *testing.T) {
	cases := []struct {
		name string
		ruby string
		want string
	}{
		{"decode64", `Base64.decode64 'VGhpcyBpcyBsaW5lIG9uZQpUaGlzIGlzIGxpbmUgdHdvClRoaXMgaXMgbGluZSB0aHJlZQpBbmQgc28gb24uLi4K'`,
			"This is line one\nThis is line two\nThis is line three\nAnd so on...\n"},
		{"encode64", `Base64.encode64 "Now is the time for all good coders\nto learn Ruby"`,
			"Tm93IGlzIHRoZSB0aW1lIGZvciBhbGwgZ29vZCBjb2RlcnMKdG8gbGVhcm4g\nUnVieQ==\n"},
		{"strict_decode64", `Base64.strict_decode64 "U2VuZCByZWluZm9yY2VtZW50cw=="`, "Send reinforcements"},
		{"encode64 line terminator", `Base64.encode64('Send reinforcements')`, "U2VuZCByZWluZm9yY2VtZW50cw==\n"},
		{"encode64 of empty is empty (MRI)", `Base64.encode64('')`, ""},
		{"decode64 invalid characters", `Base64.decode64('%3D')`, "\xDC"},
		{"decode64 missing padding", `Base64.decode64('MQ')`, "1"},
		{"decode64 malformed padding", `Base64.decode64('M=Q==')`, "1"},
		{"decode64 stops after padding", `Base64.decode64('MQ==garbage')`, "1"},
		{"decode64 wrong padding", `Base64.decode64('XU2VuZCByZWluZm9yY2VtZW50cw===')`, "]M\x95\xB9\x90\x81\xC9\x95\xA5\xB9\x99\xBD\xC9\x8D\x95\xB5\x95\xB9\xD1\xCC"},
		{"strict encode no wrapping", `Base64.strict_encode64("Now is the time for all good coders\nto learn Ruby")`, "Tm93IGlzIHRoZSB0aW1lIGZvciBhbGwgZ29vZCBjb2RlcnMKdG8gbGVhcm4gUnVieQ=="},
		{"url encode default padding", `Base64.urlsafe_encode64('1')`, "MQ=="},
		{"url encode without padding", `Base64.urlsafe_encode64('1', padding: false)`, "MQ"},
		{"url encode nil padding", `Base64.urlsafe_encode64('1', padding: nil)`, "MQ"},
		{"url encode with padding", `Base64.urlsafe_encode64('1', padding: true)`, "MQ=="},
		{"url encode slash replacement", `Base64.urlsafe_encode64('Where am I? Who am I? Am I? I?')`, "V2hlcmUgYW0gST8gV2hvIGFtIEk_IEFtIEk_IEk_"},
		{"url encode plus replacement", `Base64.urlsafe_encode64('"Being disintegrated makes me ve-ry an-gry!" <huff, huff>')`, "IkJlaW5nIGRpc2ludGVncmF0ZWQgbWFrZXMgbWUgdmUtcnkgYW4tZ3J5ISIgPGh1ZmYsIGh1ZmY-"},
		{"url decode unpadded", `Base64.urlsafe_decode64('MQ')`, "1"},
		{"url decode padded", `Base64.urlsafe_decode64('MQ==')`, "1"},
		{"url decode slash replacement", `Base64.urlsafe_decode64('V2hlcmUgYW0gST8gV2hvIGFtIEk_IEFtIEk_IEk_')`, "Where am I? Who am I? Am I? I?"},
		{"url decode plus replacement", `Base64.urlsafe_decode64('IkJlaW5nIGRpc2ludGVncmF0ZWQgbWFrZXMgbWUgdmUtcnkgYW4tZ3J5ISIgPGh1ZmYsIGh1ZmY-')`, `"Being disintegrated makes me ve-ry an-gry!" <huff, huff>`},
		{"require base64", `require("base64"); Base64.strict_encode64("ok")`, "b2s="},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testBase64Pure(t, tc.ruby, tc.want)
		})
	}
}

func TestBase64PureRejectsInvalidStrictInput(t *testing.T) {
	for _, ruby := range []string{
		`Base64.strict_decode64("U2VuZCByZWluZm9yY2VtZW50cw==\n")`,
		`Base64.strict_decode64("%3D")`,
		`Base64.urlsafe_decode64("MQ=")`,
		`Base64.urlsafe_encode64('1', false)`,
		`Base64.urlsafe_encode64('1', paddingg: false)`,
	} {
		t.Run(ruby, func(t *testing.T) {
			mrb := oruby.MrbOpen()
			defer mrb.Close()
			if _, err := evalPureBase64(t, mrb, ruby); err == nil {
				t.Fatalf("expected ArgumentError for %s", ruby)
			}
		})
	}
}
