//go:build oruby_pure

package strscan_test

import (
	"encoding/base64"
	"testing"

	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	_ "github.com/oruby/oruby/gem/strscan"
	"github.com/oruby/oruby/pure"
)

func TestStrscanMultipartBinary(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("stringio"); err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Require("strscan"); err != nil {
		t.Fatal(err)
	}

	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	boundary := "----ORubySmokeBoundary123"
	raw := append([]byte{}, []byte("--"+boundary+"\r\nContent-Disposition: form-data; name=\"project[logo]\"; filename=\"logo.png\"\r\nContent-Type: image/png\r\n\r\n")...)
	raw = append(raw, png...)
	raw = append(raw, []byte("\r\n--"+boundary+"--\r\n")...)

	bodyVal, err := mrb.Funcall(mrb.BytesValue(raw), "b")
	if err != nil {
		t.Fatal(err)
	}
	sioCls := mrb.ClassGet("StringIO").Value()
	sio, err := mrb.Funcall(sioCls, "new", bodyVal)
	if err != nil {
		t.Fatal(err)
	}

	// Rack's parser reads into String.new, a BINARY String: read(len, buf)
	// keeps buf's encoding
	outbuf, err := mrb.Funcall(mrb.StrNew(""), "b")
	if err != nil {
		t.Fatal(err)
	}
	chunk, err := mrb.Funcall(sio, "read", pure.IntValue(16384), outbuf)
	if err != nil {
		t.Fatalf("StringIO#read(16384, outbuf) err: %v", err)
	}
	if chunk.IsNil() || len(chunk.String()) != len(raw) {
		t.Fatalf("StringIO#read got %v len=%d, want %d", chunk.IsNil(), len(chunk.String()), len(raw))
	}

	scCls := mrb.ClassGet("StringScanner").Value()
	sc, err := mrb.Funcall(scCls, "new", mrb.StrNew(""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.Funcall(sc, "concat", chunk); err != nil {
		t.Fatalf("StringScanner#concat err: %v", err)
	}

	reCls := mrb.ClassGet("Regexp").Value()
	bodyRe, err := mrb.Funcall(reCls, "new", mrb.StrNew(`(?:\r\n|\A)--`+boundary+`(?:\r\n|--)`), pure.IntValue(4)) // Regexp::MULTILINE = 4
	if err != nil {
		t.Fatalf("Regexp.new bodyRe err: %v", err)
	}
	headRe, err := mrb.Funcall(reCls, "new", mrb.StrNew(`(.*?\r\n)\r\n`), pure.IntValue(4))
	if err != nil {
		t.Fatalf("Regexp.new headRe err: %v", err)
	}

	m1, err := mrb.Funcall(sc, "scan_until", bodyRe)
	if err != nil || m1.IsNil() {
		t.Fatalf("scan_until opening boundary: m1=%v err=%v", m1, err)
	}
	m2, err := mrb.Funcall(sc, "scan_until", headRe)
	if err != nil || m2.IsNil() {
		t.Fatalf("scan_until head: m2=%v err=%v", m2, err)
	}
	m3, err := mrb.Funcall(sc, "scan_until", bodyRe)
	if err != nil || m3.IsNil() {
		t.Fatalf("scan_until closing boundary after binary PNG: m3=%v err=%v", m3, err)
	}
}
