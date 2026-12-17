package evalserver

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/oruby/oruby"
)

func TestCompileEvalRegexpLiteral(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	for _, source := range []string{`/foo/`, `/(?u)\w+/`, `/(?u)\w/u`} {
		if _, err := Compile(mrb, []byte(source), "(eval)", 1, [][]string{{"local"}}); err != nil {
			t.Errorf("compile eval %s: %v", source, err)
		}
	}
}

func TestCompileEvalPreservesAnonymousForwarding(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	source := []byte(`def forward(...); target(...); end; /foo/`)
	binary, err := Compile(mrb, source, "(eval)", 1, [][]string{{"local"}})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(binary, []byte("__oruby_fwd")) {
		t.Fatal("eval sidecar emitted cgo's anonymous-forwarding helper")
	}
}

// A Prism request between compile requests: the pure runtime's Ruby::Prism
// backend (pure/prism.go) over the same stream.
func TestServePrismRequest(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	frame := func(op, arg int, src, opts string) []byte {
		var b []byte
		b = binary.BigEndian.AppendUint32(b, uint32(len(src))|1<<30)
		b = append(b, src...)
		b = binary.BigEndian.AppendUint32(b, uint32(len(opts)))
		b = append(b, opts...)
		b = binary.BigEndian.AppendUint32(b, uint32(op))
		return binary.BigEndian.AppendUint32(b, uint32(int32(arg)))
	}
	var in bytes.Buffer
	in.Write(frame(PrismVersion, 0, "", ""))
	in.Write(frame(PrismSerialize, 0, "x = 1", ""))
	in.Write(frame(PrismQuery, 0, "foo", "UTF-8")) // local?
	in.Write(frame(PrismErrors, 1, "def (", ""))
	in.Write(frame(9, 0, "", "")) // unknown: an error, the stream goes on
	in.Write(binary.BigEndian.AppendUint32(nil, 1))
	in.WriteString("1")
	in.Write(binary.BigEndian.AppendUint32(nil, 0))
	in.Write(binary.BigEndian.AppendUint32(nil, 1))
	var out bytes.Buffer
	if code := Serve(mrb, &in, &out); code != 0 {
		t.Fatalf("Serve: %d", code)
	}
	read := func() (byte, []byte) {
		status, _ := out.ReadByte()
		n := binary.BigEndian.Uint32(out.Next(4))
		return status, out.Next(int(n))
	}
	if st, v := read(); st != 0 || len(v) == 0 {
		t.Fatalf("version: %d %q", st, v)
	}
	if st, v := read(); st != 0 || !bytes.HasPrefix(v, []byte("PRISM")) {
		t.Fatalf("serialize: %d %q", st, v)
	}
	if st, v := read(); st != 0 || len(v) != 1 || v[0] != 1 {
		t.Fatalf("query: %d %v", st, v)
	}
	if st, v := read(); st != 0 || len(v) < 2 || !bytes.Contains(v, []byte("UTF-8")) {
		t.Fatalf("errors: %d %q", st, v)
	}
	if st, _ := read(); st != 1 {
		t.Fatal("unknown op: want an error")
	}
	if st, v := read(); st != 0 || len(v) == 0 {
		t.Fatalf("compile after prism: %d %q", st, v)
	}
}
