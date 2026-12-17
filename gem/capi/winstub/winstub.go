// Package winstub writes the DLL Windows C extensions link against.
//
// A Windows DLL names, for each function or variable it imports, the DLL
// that has it: an extension built for MRI imports the C API from
// x64-ucrt-ruby*.dll. ORuby's C API is in oruby.exe, under any name the
// program has (oruby.exe, orbi.exe, an app built by `oruby build`), so an
// extension links against a stand-in of fixed name, oruby-capi-1.dll: a DLL
// with the exports of the running program (gem/capi/capi_exports_windows.c
// has the C API exported) and nothing else. The program loads it before any
// extension, and the loader binds an extension's imports from it by name;
// gem/capi then binds them again to the program's own functions and
// variables (capi.c orb_capi_win_bind). A function of the stand-in jumps
// through a slot the program fills when it loads it, so a call that comes
// before that (a C++ static constructor) still reaches the program.
//
// The stand-in is written from the program's export table, here, not
// linked: no C compiler is needed where an extension built elsewhere runs.
// It is kept in the user's cache directory, under a name the program's
// path, size and time give.
package winstub

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Name is the DLL's name, which extensions import from (the C API's ABI,
// ORUBY_CAPI_ABI in ruby.h, is in it)
const Name = "oruby-capi-1.dll"

// LinkArg is how an extension links against it (with -L its directory)
const LinkArg = "-loruby-capi-1"

// Export is a name a program exports: a function or a variable
type Export struct {
	Name string
	Data bool
}

// Exports are the names the PE image at path exports, sorted; Data marks a
// variable (its address in a section that is not code)
func Exports(path string) ([]Export, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var dd pe.DataDirectory
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		if oh.NumberOfRvaAndSizes > 0 {
			dd = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
		}
	case *pe.OptionalHeader32:
		if oh.NumberOfRvaAndSizes > 0 {
			dd = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_EXPORT]
		}
	}
	if dd.VirtualAddress == 0 || dd.Size < 40 {
		return nil, fmt.Errorf("%s exports nothing", path)
	}
	// the image as mapped, enough of it to read RVAs from
	read := func(rva uint32, n uint32) ([]byte, error) {
		for _, s := range f.Sections {
			if rva >= s.VirtualAddress && rva+n <= s.VirtualAddress+max(s.VirtualSize, s.Size) {
				d, err := s.Data()
				if err != nil {
					return nil, err
				}
				off := rva - s.VirtualAddress
				if off+n > uint32(len(d)) {
					return nil, fmt.Errorf("RVA %#x past the data of %s", rva, s.Name)
				}
				return d[off : off+n], nil
			}
		}
		return nil, fmt.Errorf("RVA %#x in no section", rva)
	}
	cstr := func(rva uint32) (string, error) {
		for _, s := range f.Sections {
			if rva >= s.VirtualAddress && rva < s.VirtualAddress+max(s.VirtualSize, s.Size) {
				d, err := s.Data()
				if err != nil {
					return "", err
				}
				name, _, found := bytes.Cut(d[rva-s.VirtualAddress:], []byte{0})
				if !found {
					return "", errors.New("export name without its NUL")
				}
				return string(name), nil
			}
		}
		return "", fmt.Errorf("RVA %#x in no section", rva)
	}
	dir, err := read(dd.VirtualAddress, 40)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	nfuncs, nnames := le.Uint32(dir[20:]), le.Uint32(dir[24:])
	funcs, err := read(le.Uint32(dir[28:]), nfuncs*4)
	if err != nil {
		return nil, err
	}
	names, err := read(le.Uint32(dir[32:]), nnames*4)
	if err != nil {
		return nil, err
	}
	ords, err := read(le.Uint32(dir[36:]), nnames*2)
	if err != nil {
		return nil, err
	}
	var out []Export
	for i := range nnames {
		name, err := cstr(le.Uint32(names[i*4:]))
		if err != nil {
			return nil, err
		}
		ord := uint32(le.Uint16(ords[i*2:]))
		if ord >= nfuncs {
			continue
		}
		rva := le.Uint32(funcs[ord*4:])
		if rva >= dd.VirtualAddress && rva < dd.VirtualAddress+dd.Size {
			continue // a forwarder ("DLL.name"), not the program's
		}
		data := true
		for _, s := range f.Sections {
			if rva >= s.VirtualAddress && rva < s.VirtualAddress+max(s.VirtualSize, s.Size) {
				data = s.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE == 0
				break
			}
		}
		out = append(out, Export{name, data})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

const (
	fileAlign = 0x200
	sectAlign = 0x1000
	slotSize  = 8  // a function's jump slot
	stubSize  = 8  // its code: jmp [rip+slot], int3 int3
	varSize   = 16 // a variable's stand-in
)

func alignUp(n, a uint32) uint32 { return (n + a - 1) &^ (a - 1) }

// Build is a DLL (x64) named name exporting exps: each function a jump
// through a slot of its own (zero until the program fills it), each
// variable a zeroed place of its own. It has no imports and no entry point.
func Build(name string, exps []Export) []byte {
	exps = append([]Export(nil), exps...)
	sort.Slice(exps, func(i, j int) bool { return exps[i].Name < exps[j].Name })
	var nfunc, nvar uint32
	for _, e := range exps {
		if e.Data {
			nvar++
		} else {
			nfunc++
		}
	}

	// sections: .text (the stubs), .data (slots, then variables), .rdata
	// (the export directory), .reloc (one empty block: relocatable)
	textRVA := uint32(sectAlign)
	textSize := max(nfunc*stubSize, 1)
	dataRVA := alignUp(textRVA+textSize, sectAlign)
	dataSize := max(nfunc*slotSize+nvar*varSize, 8)
	rdataRVA := alignUp(dataRVA+dataSize, sectAlign)

	// the export directory
	n := uint32(len(exps))
	funcsOff := uint32(40)
	namesOff := funcsOff + 4*n
	ordsOff := namesOff + 4*n
	strOff := ordsOff + 2*n
	var strs bytes.Buffer
	dllNameRVA := rdataRVA + strOff
	strs.WriteString(name)
	strs.WriteByte(0)
	edata := make([]byte, strOff)
	le := binary.LittleEndian
	le.PutUint32(edata[12:], dllNameRVA)
	le.PutUint32(edata[16:], 1) // ordinal base
	le.PutUint32(edata[20:], n)
	le.PutUint32(edata[24:], n)
	le.PutUint32(edata[28:], rdataRVA+funcsOff)
	le.PutUint32(edata[32:], rdataRVA+namesOff)
	le.PutUint32(edata[36:], rdataRVA+ordsOff)
	text := make([]byte, textSize)
	var fi, vi uint32
	for i, e := range exps {
		var rva uint32
		if e.Data {
			rva = dataRVA + nfunc*slotSize + vi*varSize
			vi++
		} else {
			rva = textRVA + fi*stubSize
			slot := dataRVA + fi*slotSize
			code := text[fi*stubSize:]
			code[0], code[1] = 0xFF, 0x25 // jmp qword ptr [rip+disp32]
			le.PutUint32(code[2:], slot-(rva+6))
			code[6], code[7] = 0xCC, 0xCC
			fi++
		}
		le.PutUint32(edata[funcsOff+4*uint32(i):], rva)
		le.PutUint32(edata[namesOff+4*uint32(i):], rdataRVA+strOff+uint32(strs.Len()))
		le.PutUint16(edata[ordsOff+2*uint32(i):], uint16(i))
		strs.WriteString(e.Name)
		strs.WriteByte(0)
	}
	edata = append(edata, strs.Bytes()...)
	rdataSize := uint32(len(edata))
	relocRVA := alignUp(rdataRVA+rdataSize, sectAlign)
	reloc := make([]byte, 12) // a block for the first page, of two padding entries
	le.PutUint32(reloc[0:], textRVA)
	le.PutUint32(reloc[4:], 12)
	imageSize := alignUp(relocRVA+uint32(len(reloc)), sectAlign)

	type section struct {
		name  string
		rva   uint32
		vsize uint32
		data  []byte
		flags uint32
	}
	secs := []section{
		{".text", textRVA, textSize, text, pe.IMAGE_SCN_CNT_CODE | pe.IMAGE_SCN_MEM_EXECUTE | pe.IMAGE_SCN_MEM_READ},
		{".data", dataRVA, dataSize, make([]byte, dataSize), pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ | pe.IMAGE_SCN_MEM_WRITE},
		{".rdata", rdataRVA, rdataSize, edata, pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ},
		{".reloc", relocRVA, uint32(len(reloc)), reloc, pe.IMAGE_SCN_CNT_INITIALIZED_DATA | pe.IMAGE_SCN_MEM_READ | pe.IMAGE_SCN_MEM_DISCARDABLE},
	}

	const peOff = 0x40
	headerSize := alignUp(peOff+4+20+240+uint32(len(secs))*40, fileAlign)
	var out bytes.Buffer
	dos := make([]byte, peOff)
	dos[0], dos[1] = 'M', 'Z'
	le.PutUint32(dos[0x3C:], peOff)
	out.Write(dos)
	out.WriteString("PE\x00\x00")
	coff := make([]byte, 20)
	le.PutUint16(coff[0:], pe.IMAGE_FILE_MACHINE_AMD64)
	le.PutUint16(coff[2:], uint16(len(secs)))
	le.PutUint16(coff[16:], 240)
	le.PutUint16(coff[18:], pe.IMAGE_FILE_EXECUTABLE_IMAGE|pe.IMAGE_FILE_LARGE_ADDRESS_AWARE|pe.IMAGE_FILE_DLL)
	out.Write(coff)
	opt := make([]byte, 240)
	le.PutUint16(opt[0:], 0x20b) // PE32+
	le.PutUint32(opt[4:], alignUp(textSize, fileAlign))
	le.PutUint32(opt[8:], alignUp(dataSize, fileAlign)+alignUp(rdataSize, fileAlign)+fileAlign)
	le.PutUint32(opt[20:], textRVA)     // BaseOfCode
	le.PutUint64(opt[24:], 0x6c0000000) // ImageBase
	le.PutUint32(opt[32:], sectAlign)
	le.PutUint32(opt[36:], fileAlign)
	le.PutUint16(opt[40:], 6) // MajorOperatingSystemVersion
	le.PutUint16(opt[48:], 6) // MajorSubsystemVersion
	le.PutUint32(opt[56:], imageSize)
	le.PutUint32(opt[60:], headerSize)
	le.PutUint16(opt[68:], pe.IMAGE_SUBSYSTEM_WINDOWS_CUI)
	le.PutUint16(opt[70:], pe.IMAGE_DLLCHARACTERISTICS_HIGH_ENTROPY_VA|pe.IMAGE_DLLCHARACTERISTICS_DYNAMIC_BASE|pe.IMAGE_DLLCHARACTERISTICS_NX_COMPAT)
	le.PutUint64(opt[72:], 0x100000) // stack reserve, commit; heap reserve, commit
	le.PutUint64(opt[80:], 0x1000)
	le.PutUint64(opt[88:], 0x100000)
	le.PutUint64(opt[96:], 0x1000)
	le.PutUint32(opt[108:], 16) // NumberOfRvaAndSizes
	dirs := opt[112:]
	le.PutUint32(dirs[8*pe.IMAGE_DIRECTORY_ENTRY_EXPORT:], rdataRVA)
	le.PutUint32(dirs[8*pe.IMAGE_DIRECTORY_ENTRY_EXPORT+4:], rdataSize)
	le.PutUint32(dirs[8*pe.IMAGE_DIRECTORY_ENTRY_BASERELOC:], relocRVA)
	le.PutUint32(dirs[8*pe.IMAGE_DIRECTORY_ENTRY_BASERELOC+4:], uint32(len(reloc)))
	out.Write(opt)
	raw := headerSize
	for _, s := range secs {
		h := make([]byte, 40)
		copy(h, s.name)
		le.PutUint32(h[8:], s.vsize)
		le.PutUint32(h[12:], s.rva)
		le.PutUint32(h[16:], alignUp(uint32(len(s.data)), fileAlign))
		le.PutUint32(h[20:], raw)
		le.PutUint32(h[36:], s.flags)
		out.Write(h)
		raw += alignUp(uint32(len(s.data)), fileAlign)
	}
	out.Write(make([]byte, int(headerSize)-out.Len()))
	for _, s := range secs {
		out.Write(s.data)
		out.Write(make([]byte, int(alignUp(uint32(len(s.data)), fileAlign))-len(s.data)))
	}
	return out.Bytes()
}

// CacheDir is where the stand-ins are kept; empty: the user's cache
// directory (tests set a temporary one)
var CacheDir string

var ensured struct {
	sync.Once
	path string
	err  error
}

// Ensure is the path of the running program's stand-in DLL, written if it
// is not there yet
func Ensure() (string, error) {
	ensured.Do(func() { ensured.path, ensured.err = ensure() })
	return ensured.path, ensured.err
}

// Dir is the directory Ensure's DLL is in (-L for a linker), "" when it
// cannot be written
func Dir() string {
	p, err := Ensure()
	if err != nil {
		return ""
	}
	return filepath.Dir(p)
}

func ensure() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	st, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", strings.ToLower(exe), st.Size(), st.ModTime().UnixNano()))
	base := CacheDir
	if base == "" {
		if base, err = os.UserCacheDir(); err != nil {
			base = os.TempDir()
		}
	}
	dir := filepath.Join(base, "oruby", "capi-"+hex.EncodeToString(h[:8]))
	path := filepath.Join(dir, Name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	exps, err := Exports(exe)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "stub-*.tmp")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(Build(Name, exps))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return "", werr
	}
	// another process may have written it meanwhile: the same bytes
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		if _, serr := os.Stat(path); serr != nil {
			return "", err
		}
	}
	return path, nil
}
