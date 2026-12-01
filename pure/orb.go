// Pure-Go reader for .orb bundle images.
// Port of: none (oruby's orb.go)

package pure

import (
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"strings"
	"syscall"
)

const (
	OrbVirtualRoot = "orb://"
	orbHeaderSize  = 32
	orbEntrySize   = 32
)

type OrbEntry struct {
	Path       string
	DataOffset uint64
	DataSize   uint64
}

type OrbFile struct {
	Name    string
	Entries []OrbEntry
	byPath  map[string]int
	raw     []byte
	aot     map[string]func(*MrbState) (Value, error)
}

func IsOrbBinary(data []byte) bool {
	return len(data) >= 4 && data[0] == 'O' && data[1] == 'R' && data[2] == 'B' && data[3] == 0
}

func IsOrbVirtualPath(p string) bool {
	return strings.HasPrefix(p, "/@orb/") || strings.HasPrefix(p, OrbVirtualRoot+"/")
}

func (mrb *MrbState) OrbReadAsset(p string) ([]byte, bool) {
	if len(mrb.orbs) == 0 {
		return nil, false
	}
	s := strings.ReplaceAll(p, "\\", "/")
	for _, prefix := range []string{"/@orb/0/", "/@orb/", OrbVirtualRoot + "/0/", OrbVirtualRoot + "/"} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = NormalizeOrbPath(s)
	for _, orb := range mrb.orbs {
		if e, ok := orb.Lookup(s); ok {
			return orb.EntryData(e), true
		}
	}
	return nil, false
}

func NormalizeOrbPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = path.Clean(p)
	p = strings.TrimPrefix(p, "/")
	if p == "." {
		return ""
	}
	return p
}

// ParseOrb parses an in-memory .orb binary image.
func ParseOrb(name string, data []byte) (*OrbFile, error) {
	if !IsOrbBinary(data) || len(data) < orbHeaderSize {
		return nil, fmt.Errorf("orb: invalid ORB header in %s", name)
	}
	entryCount := binary.LittleEndian.Uint32(data[8:12])
	indexOff := binary.LittleEndian.Uint64(data[16:24])
	stringsOff := binary.LittleEndian.Uint64(data[24:32])
	fileLen := uint64(len(data))
	indexSize := uint64(entryCount) * uint64(orbEntrySize)
	if indexOff < orbHeaderSize || indexOff > stringsOff ||
		stringsOff > fileLen || indexSize > stringsOff-indexOff {
		return nil, fmt.Errorf("orb: corrupted section offsets in %s", name)
	}
	stringsData := data[stringsOff:]
	entries := make([]OrbEntry, entryCount)
	byPath := make(map[string]int, entryCount)
	for i := uint32(0); i < entryCount; i++ {
		off := indexOff + uint64(i)*uint64(orbEntrySize)
		eb := data[off : off+orbEntrySize]
		pOff := binary.LittleEndian.Uint32(eb[0:4])
		pLen := binary.LittleEndian.Uint16(eb[4:6])
		if uint64(pOff)+uint64(pLen) > uint64(len(stringsData)) {
			return nil, fmt.Errorf("orb: entry %d string out of bounds in %s", i, name)
		}
		vpath := string(stringsData[pOff : uint64(pOff)+uint64(pLen)])
		dOff := binary.LittleEndian.Uint64(eb[16:24])
		dSize := binary.LittleEndian.Uint64(eb[24:32])
		if dSize > 0 && (dOff < orbHeaderSize || dOff > indexOff || dSize > indexOff-dOff) {
			return nil, fmt.Errorf("orb: entry %d (%s) payload out of bounds in %s", i, vpath, name)
		}
		entries[i] = OrbEntry{Path: vpath, DataOffset: dOff, DataSize: dSize}
		byPath[vpath] = int(i)
	}
	return &OrbFile{Name: name, Entries: entries, byPath: byPath, raw: data}, nil
}

func (o *OrbFile) Lookup(p string) (*OrbEntry, bool) {
	if o == nil {
		return nil, false
	}
	idx, ok := o.byPath[NormalizeOrbPath(p)]
	if !ok {
		return nil, false
	}
	return &o.Entries[idx], true
}

func (o *OrbFile) EntryData(e *OrbEntry) []byte {
	if o == nil || e == nil || e.DataSize == 0 {
		return nil
	}
	return o.raw[e.DataOffset : e.DataOffset+e.DataSize]
}

func (o *OrbFile) RegisterAotFunc(vpath string, fn func(*MrbState) (Value, error)) {
	if o == nil || fn == nil {
		return
	}
	if o.aot == nil {
		o.aot = make(map[string]func(*MrbState) (Value, error))
	}
	o.aot[NormalizeOrbPath(vpath)] = fn
}

func (mrb *MrbState) OrbStat(p string) (os.FileInfo, error) {
	return nil, &os.PathError{Op: "stat", Path: p, Err: syscall.ENOENT}
}

func (mrb *MrbState) OrbReadDir(p string) ([]os.DirEntry, error) {
	return nil, &os.PathError{Op: "open", Path: p, Err: syscall.ENOENT}
}

func (mrb *MrbState) OrbRelativePath(p string) (string, bool) {
	return "", false
}
