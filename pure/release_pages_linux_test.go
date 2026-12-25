package pure

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestProgramMappings(t *testing.T) {
	const smaps = `00010000-08d00000 r-xp 00000000 00:2f 11                         /srv/my app
Rss:              120000 kB
Anonymous:             0 kB
08d00000-0f200000 r--p 08cf0000 00:2f 11                         /srv/my app
Anonymous:             0 kB
0f200000-0f300000 r--p 0f1f0000 00:2f 11                         /srv/my app
Anonymous:             4 kB
0f300000-14600000 rw-p 0f1f0000 00:2f 11                         /srv/my app
Anonymous:             0 kB
4000000000-4004000000 r--p 00000000 00:00 0
Anonymous:             0 kB
ffff80000000-ffff80010000 r-xp 00000000 00:2f 12                 /lib/ld.so
Anonymous:             0 kB
VmFlags: rd ex mr
`
	got := programMappings(bufio.NewScanner(strings.NewReader(smaps)), "/srv/my app")
	want := [][2]uintptr{{0x10000, 0x8d00000}, {0x8d00000, 0xf200000}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %x, want %x", got, want)
	}
}

func TestReleaseBootPages(t *testing.T) {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Skip(err)
	}
	f, err := os.Open("/proc/self/smaps")
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = f.Close() }()
	if len(programMappings(bufio.NewScanner(f), exe)) == 0 {
		t.Fatal("found none of the program's mappings")
	}
	mrb := Open()
	defer mrb.Close()
	mrb.ReleaseBootPages()
	mrb.FullGC()
	if s, err := mrb.Funcall(mrb.StrNew("abc"), "upcase"); err != nil || s.String() != "ABC" {
		t.Fatalf("%v %v", s, err)
	}
}
