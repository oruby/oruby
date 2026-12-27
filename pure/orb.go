// Pure-Go reader for .orb bundle images.
// Port of: none (oruby's orb.go)

package pure

import (
	"encoding/binary"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	OrbVirtualRoot  = "orb://"
	OrbNoEntrypoint = ^uint32(0)
	orbHeaderSize   = 32
	orbEntrySize    = 32

	// go-orb.h ORB_KIND_*, ORB_FLAG_*
	orbKindMrb        = 1
	orbKindRuby       = 2
	orbKindDir        = 4
	orbFlagEntrypoint = 0x01
	orbFlagLoadPath   = 0x02
)

type OrbEntry struct {
	Path       string
	Kind       uint8
	Flags      uint8
	DataOffset uint64
	DataSize   uint64
}

type OrbFile struct {
	Name          string
	EntrypointIdx uint32
	Entries       []OrbEntry
	byPath        map[string]int
	raw           []byte
	aot           map[string]func(*MrbState) (Value, error)
	// MountRoot is the bundle's virtual root once mounted ("/@orb/<n>")
	MountRoot string
	// dirs are the directories the entry paths imply ("gems/x/lib" of
	// "gems/x/lib/x.rb"), for OrbStat and OrbReadDir
	dirs map[string]struct{}
}

func IsOrbBinary(data []byte) bool {
	return len(data) >= 4 && data[0] == 'O' && data[1] == 'R' && data[2] == 'B' && data[3] == 0
}

func IsRiteBinary(data []byte) bool {
	return len(data) >= 8 && data[0] == 'R' && data[1] == 'I' && data[2] == 'T' && data[3] == 'E'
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
			return orb.readData(e), true
		}
	}
	return nil, false
}

// OrbSourcePrefix is where a bundle keeps the source of a .rb file it stores
// compiled (orb.go): File.read of the file gives the source, while require
// runs the bytecode.
const OrbSourcePrefix = ".orb-source/"

// readData is what reading entry e as a file gives: the source of a compiled
// .rb file when the bundle has it, else the entry's payload.
func (o *OrbFile) readData(e *OrbEntry) []byte {
	if e.Kind == orbKindMrb {
		if idx, ok := o.byPath[OrbSourcePrefix+e.Path]; ok {
			return o.EntryData(&o.Entries[idx])
		}
	}
	return o.EntryData(e)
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
	entrypointIdx := binary.LittleEndian.Uint32(data[12:16])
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
		entries[i] = OrbEntry{Path: vpath, Kind: eb[6], Flags: eb[7], DataOffset: dOff, DataSize: dSize}
		byPath[vpath] = int(i)
	}
	dirs := make(map[string]struct{})
	for _, e := range entries {
		if strings.HasPrefix(e.Path, OrbSourcePrefix) {
			continue // a compiled file's source: not a directory of the bundle
		}
		if e.Kind == orbKindDir {
			dirs[NormalizeOrbPath(e.Path)] = struct{}{}
		}
		for d := path.Dir(e.Path); d != "." && d != "/" && d != ""; d = path.Dir(d) {
			if _, seen := dirs[d]; seen {
				break
			}
			dirs[d] = struct{}{}
		}
	}
	return &OrbFile{Name: name, EntrypointIdx: entrypointIdx, Entries: entries, byPath: byPath, raw: data, dirs: dirs}, nil
}

// VirtualPath returns the absolute virtual path of entry e under MountRoot.
func (o *OrbFile) VirtualPath(e *OrbEntry) string {
	if o == nil || e == nil {
		return ""
	}
	root := o.MountRoot
	if root == "" {
		root = "/@orb/0"
	}
	return root + "/" + NormalizeOrbPath(e.Path)
}

// Entrypoint returns the designated entrypoint entry of the bundle, if any.
func (o *OrbFile) Entrypoint() (*OrbEntry, bool) {
	if o == nil {
		return nil, false
	}
	if o.EntrypointIdx != OrbNoEntrypoint && o.EntrypointIdx < uint32(len(o.Entries)) {
		return &o.Entries[o.EntrypointIdx], true
	}
	for i := range o.Entries {
		if o.Entries[i].Flags&orbFlagEntrypoint != 0 {
			return &o.Entries[i], true
		}
	}
	return nil, false
}

// ResolveEntrypoint determines which entry in orb should be executed.
func (o *OrbFile) ResolveEntrypoint(featureHint string) (*OrbEntry, bool) {
	if ep, ok := o.Entrypoint(); ok {
		return ep, true
	}
	if featureHint == "" {
		return nil, false
	}
	base := path.Base(filepath.ToSlash(featureHint))
	base = strings.TrimSuffix(base, path.Ext(base))
	if base == "" {
		return nil, false
	}
	for _, cand := range []string{
		"lib/" + base + ".rb",
		base + ".rb",
		"lib/" + base + ".mrb",
		base + ".mrb",
	} {
		if e, ok := o.Lookup(cand); ok && (e.Kind == orbKindMrb || e.Kind == orbKindRuby) {
			return e, true
		}
	}
	return nil, false
}

// ExecuteOrbEntry executes a single OrbEntry within mrb.
func (mrb *MrbState) ExecuteOrbEntry(orb *OrbFile, entry *OrbEntry) (Value, error) {
	if orb == nil || entry == nil {
		return nilValue, fmt.Errorf("orb: nil entry")
	}
	vpath := orb.VirtualPath(entry)
	data := orb.EntryData(entry)
	switch entry.Kind {
	case orbKindMrb:
		return mrb.loadOrbIrep(data)
	case orbKindRuby:
		return mrb.EvalString(string(data), vpath, 1, mrb.TopSelf(), mrb.ObjectClass())
	default:
		return nilValue, fmt.Errorf("orb: entry %s is not executable (kind %d)", entry.Path, entry.Kind)
	}
}

// VirtualLoadPaths are the directories mounting adds to $LOAD_PATH: the
// root, the directories flagged as load paths (or holding a flagged file)
// and lib, as orb.go's VirtualLoadPaths.
func (o *OrbFile) VirtualLoadPaths() []string {
	if o == nil {
		return nil
	}
	root := o.MountRoot
	if root == "" {
		root = "/@orb/0"
	}
	seen := map[string]bool{root: true}
	out := []string{root}
	addDir := func(rel string) {
		if rel = NormalizeOrbPath(rel); rel == "" {
			return
		}
		if vp := root + "/" + rel; !seen[vp] {
			seen[vp] = true
			out = append(out, vp)
		}
	}
	hasLib := false
	for i := range o.Entries {
		e := &o.Entries[i]
		if e.Flags&orbFlagLoadPath != 0 {
			if e.Kind == orbKindDir {
				addDir(e.Path)
			} else {
				addDir(path.Dir(e.Path))
			}
		}
		if e.Path == "lib" || strings.HasPrefix(e.Path, "lib/") {
			hasLib = true
		}
	}
	if hasLib {
		addDir("lib")
	}
	return out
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
	if o == nil || fn == nil || !aotFileWanted(vpath) {
		return
	}
	if o.aot == nil {
		o.aot = make(map[string]func(*MrbState) (Value, error))
	}
	o.aot[NormalizeOrbPath(vpath)] = fn
}

// orbAt splits a virtual path into its mounted bundle and the path inside
// it ("" for the root); ok is false for a path outside the mounts.
func (mrb *MrbState) orbAt(p string) (orb *OrbFile, rel string, ok bool) {
	slash := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	slash = strings.Replace(slash, OrbVirtualRoot+"/", "/@orb/", 1)
	for _, o := range mrb.orbs {
		root := o.MountRoot
		if root == "" {
			root = "/@orb/0"
		}
		if slash == root {
			return o, "", true
		}
		if strings.HasPrefix(slash, root+"/") {
			return o, NormalizeOrbPath(slash[len(root)+1:]), true
		}
	}
	return nil, "", false
}

// orbFileInfo is the os.FileInfo of a bundle entry or directory.
type orbFileInfo struct {
	name string
	size int64
	dir  bool
}

func (fi *orbFileInfo) Name() string { return fi.name }
func (fi *orbFileInfo) Size() int64  { return fi.size }
func (fi *orbFileInfo) Mode() os.FileMode {
	if fi.dir {
		return os.ModeDir | 0o755
	}
	return 0o644
}
func (fi *orbFileInfo) ModTime() time.Time { return time.Unix(1700000000, 0) }
func (fi *orbFileInfo) IsDir() bool        { return fi.dir }
func (fi *orbFileInfo) Sys() any           { return nil }

type orbDirEntry struct{ info *orbFileInfo }

func (de *orbDirEntry) Name() string               { return de.info.name }
func (de *orbDirEntry) IsDir() bool                { return de.info.dir }
func (de *orbDirEntry) Type() os.FileMode          { return de.info.Mode().Type() }
func (de *orbDirEntry) Info() (os.FileInfo, error) { return de.info, nil }

// OrbStat stats a virtual path ("/@orb/<n>/...") in the mounted bundles:
// an entry, a directory the entries imply, or a bundle's root (orb.go).
func (mrb *MrbState) OrbStat(p string) (os.FileInfo, error) {
	orb, rel, ok := mrb.orbAt(p)
	if !ok {
		return nil, &os.PathError{Op: "stat", Path: p, Err: syscall.ENOENT}
	}
	if rel == "" {
		return &orbFileInfo{name: path.Base(orb.MountRoot), dir: true}, nil
	}
	if idx, found := orb.byPath[rel]; found {
		e := &orb.Entries[idx]
		return &orbFileInfo{name: path.Base(rel), size: int64(len(orb.readData(e))), dir: e.Kind == orbKindDir}, nil
	}
	if _, found := orb.dirs[rel]; found {
		return &orbFileInfo{name: path.Base(rel), dir: true}, nil
	}
	return nil, &os.PathError{Op: "stat", Path: p, Err: syscall.ENOENT}
}

// OrbReadDir lists a virtual directory's children, sorted by name.
func (mrb *MrbState) OrbReadDir(p string) ([]os.DirEntry, error) {
	orb, rel, ok := mrb.orbAt(p)
	if !ok {
		return nil, &os.PathError{Op: "open", Path: p, Err: syscall.ENOENT}
	}
	if rel != "" {
		if idx, found := orb.byPath[rel]; found && orb.Entries[idx].Kind != orbKindDir {
			return nil, &os.PathError{Op: "readdirent", Path: p, Err: syscall.ENOTDIR}
		}
		if _, found := orb.dirs[rel]; !found {
			return nil, &os.PathError{Op: "open", Path: p, Err: syscall.ENOENT}
		}
	}
	prefix := ""
	if rel != "" {
		prefix = rel + "/"
	}
	children := map[string]*orbFileInfo{}
	for i := range orb.Entries {
		e := &orb.Entries[i]
		if !strings.HasPrefix(e.Path, prefix) || len(e.Path) == len(prefix) || strings.HasPrefix(e.Path, OrbSourcePrefix) {
			continue
		}
		rest := e.Path[len(prefix):]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			children[rest[:j]] = &orbFileInfo{name: rest[:j], dir: true}
		} else if _, seen := children[rest]; !seen {
			children[rest] = &orbFileInfo{name: rest, size: int64(e.DataSize), dir: e.Kind == orbKindDir}
		}
	}
	names := make([]string, 0, len(children))
	for n := range children {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]os.DirEntry, len(names))
	for i, n := range names {
		out[i] = &orbDirEntry{children[n]}
	}
	return out, nil
}

// OrbRelativePath is the virtual path of a mounted bundle's entry named by
// a relative path p that is no file on disk: the file name a bundle's code
// was compiled under, which __FILE__ gives (orb.go).
func (mrb *MrbState) OrbRelativePath(p string) (string, bool) {
	if p == "" || filepath.IsAbs(p) || IsOrbVirtualPath(p) || len(mrb.orbs) == 0 {
		return "", false
	}
	if _, err := os.Stat(p); err == nil {
		return "", false
	}
	for _, o := range mrb.orbs {
		if e, ok := o.Lookup(p); ok && e.Kind != orbKindDir {
			return o.MountRoot + "/" + e.Path, true
		}
	}
	return "", false
}

// SetOrbAppRoot sets the real-filesystem app root used by OrbExternalPath
// for externalized subdirectories (tmp, log, public, storage) under /@orb/<n>/.
func (mrb *MrbState) SetOrbAppRoot(dir string) {
	mrb.orbAppRoot = dir
}

func dirHasAppMarker(dir string) bool {
	if dir == "" {
		return false
	}
	for _, name := range []string{"tmp", "log", "public", "storage", "config.ru"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func (mrb *MrbState) orbAppRootDir() string {
	if mrb.orbAppRoot != "" {
		return mrb.orbAppRoot
	}
	if env := os.Getenv("ORUBY_APP_ROOT"); env != "" {
		return env
	}
	cwd, cwdErr := os.Getwd()
	if cwdErr == nil && cwd != "" && cwd == mrb.orbAppRootCwd {
		return mrb.orbAppRootAt
	}
	root, sure := orbProbeAppRoot(cwd, cwdErr)
	if sure && cwdErr == nil && cwd != "" {
		mrb.orbAppRootCwd, mrb.orbAppRootAt = cwd, root
	}
	return root
}

// orbProbeAppRoot finds the app root; sure is false for the fallback
// answers, which a directory created later (Rails makes tmp/) can change,
// so they are not cached.
func orbProbeAppRoot(cwd string, cwdErr error) (root string, sure bool) {
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		tmpDir := filepath.Clean(os.TempDir())
		isTest := strings.HasSuffix(exe, ".test") || (tmpDir != "" && strings.HasPrefix(filepath.Clean(exeDir), tmpDir))
		if isTest {
			if cwdErr == nil && cwd != "" {
				return cwd, true
			}
			return exeDir, false
		}
		if dirHasAppMarker(exeDir) {
			return exeDir, true
		}
		if cwdErr == nil && dirHasAppMarker(cwd) {
			return cwd, true
		}
		return exeDir, false
	}
	if cwdErr == nil && cwd != "" {
		return cwd, false
	}
	return ".", false
}

func stripOrbVirtualRel(p string) (string, bool) {
	if !IsOrbVirtualPath(p) {
		return "", false
	}
	slash := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	slash = strings.Replace(slash, OrbVirtualRoot+"/", "/@orb/", 1)
	if !strings.HasPrefix(slash, "/@orb/") {
		return "", false
	}
	rest := strings.TrimPrefix(slash, "/@orb/")
	if rest == "" {
		return "", false
	}
	// Strip numeric mount index ("0/...") if present.
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		head := rest[:i]
		isDigits := len(head) > 0
		for j := 0; j < len(head); j++ {
			if head[j] < '0' || head[j] > '9' {
				isDigits = false
				break
			}
		}
		if isDigits {
			rest = rest[i+1:]
		}
	} else {
		isDigits := true
		for j := 0; j < len(rest); j++ {
			if rest[j] < '0' || rest[j] > '9' {
				isDigits = false
				break
			}
		}
		if isDigits {
			return "", false
		}
	}
	rel := path.Clean(rest)
	if rel == "" || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return rel, true
}

// OrbExternalPath maps virtual paths under /@orb/<n>/{tmp,log,public,storage}
// to the real filesystem app root so Rails can read and write them outside the
// read-only embedded bundle. For "public", embedded files take precedence if present.
func (mrb *MrbState) OrbExternalPath(p string) (string, bool) {
	rel, ok := stripOrbVirtualRel(p)
	if !ok {
		return "", false
	}
	top := rel
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		top = rel[:i]
	}
	switch top {
	case "tmp", "log", "storage":
	case "public":
		if _, err := mrb.OrbStat(p); err == nil {
			return "", false
		}
	default:
		return "", false
	}
	return filepath.Join(mrb.orbAppRootDir(), filepath.FromSlash(rel)), true
}

// aotSkip and aotOnly are ORUBY_AOT_SKIP and ORUBY_AOT_ONLY, comma-separated
// path substrings, for finding a miscompiled file without rebuilding: a
// compiled file whose path matches a SKIP entry, or no ONLY entry, is not
// registered, so its bundle entry runs as bytecode.
var aotSkip, aotOnly = splitList(os.Getenv("ORUBY_AOT_SKIP")), splitList(os.Getenv("ORUBY_AOT_ONLY"))

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func aotFileWanted(vpath string) bool {
	for _, p := range aotSkip {
		if strings.Contains(vpath, p) {
			return false
		}
	}
	if len(aotOnly) == 0 {
		return true
	}
	for _, p := range aotOnly {
		if strings.Contains(vpath, p) {
			return true
		}
	}
	return false
}
