package pure

import (
	"encoding/base64"
	"errors"
	"sync"
	"sync/atomic"
	"unsafe"
)

type irepCacheKey struct {
	scope string
	ptr   *byte
	n     int
}

type orbCacheKey struct {
	name string
	ptr  *byte
	n    int
}

// SharedRuntime holds immutable, thread-safe runtime structures (SymbolTable,
// parsed OrbFile indexes, and decoded Irep trees) shared across multiple
// MrbState workers in a PoolServer.
type SharedRuntime struct {
	syms       *SymbolTable
	knownSyms  knownSyms
	rootShape  *shape
	nextIrepID atomic.Uint32

	irepMu    sync.RWMutex
	irepCache map[irepCacheKey]*Irep

	orbMu    sync.RWMutex
	orbCache map[orbCacheKey]*OrbFile

	pkgSymsMu sync.RWMutex
	pkgSyms   map[int][]MrbSym

	ractorPool       chan *MrbState
	ractorPoolRefill atomic.Int32
}

// NewSharedRuntime creates a SharedRuntime for sharing SymbolTable, OrbFile
// indexes, object shapes, and immutable Irep trees across multiple MrbState workers.
func NewSharedRuntime() *SharedRuntime {
	syms := newSharedSymbolTable()
	var ks knownSyms
	ks.intern(syms)
	return &SharedRuntime{
		syms:       syms,
		knownSyms:  ks,
		rootShape:  newSharedRootShape(),
		irepCache:  make(map[irepCacheKey]*Irep, 4096),
		orbCache:   make(map[orbCacheKey]*OrbFile, 8),
		pkgSyms:    make(map[int][]MrbSym, 32),
		ractorPool: make(chan *MrbState, 4),
	}
}

// acquireRactorState returns a pre-warmed shared MrbState from the standby pool
// when available, or opens one synchronously, and asynchronously refills the pool.
func (s *SharedRuntime) acquireRactorState() *MrbState {
	var st *MrbState
	select {
	case st = <-s.ractorPool:
	default:
		st = OpenShared(s)
	}
	if len(s.ractorPool) < cap(s.ractorPool) && s.ractorPoolRefill.Load() < 2 {
		if s.ractorPoolRefill.Add(1) <= 2 {
			go func() {
				defer s.ractorPoolRefill.Add(-1)
				warm := OpenShared(s)
				select {
				case s.ractorPool <- warm:
				default:
					warm.Close()
				}
			}()
		} else {
			s.ractorPoolRefill.Add(-1)
		}
	}
	return st
}

// OpenShared creates an MrbState that shares SymbolTable and immutable Irep
// trees with other states created from the same SharedRuntime. If shared is
// nil, it behaves like Open().
func OpenShared(shared *SharedRuntime) *MrbState {
	if shared == nil {
		return Open()
	}
	return openWithShared(shared)
}

func (s *SharedRuntime) assignIrepIDs(ir *Irep) {
	if ir == nil {
		return
	}
	if ir.id == 0 {
		ir.id = s.nextIrepID.Add(1)
	}
	for _, r := range ir.Reps {
		s.assignIrepIDs(r)
	}
}

func releaseIrepDecodedCode(ir *Irep) {
	if ir == nil {
		return
	}
	ir.sharedCode.Store(nil)
	for _, r := range ir.Reps {
		releaseIrepDecodedCode(r)
	}
}

// ReleaseDecodedCode drops shared decoded instruction streams cached during boot
// so only ireps executed at request time re-decode on demand.
func (s *SharedRuntime) ReleaseDecodedCode() {
	if s == nil {
		return
	}
	s.irepMu.RLock()
	for _, ir := range s.irepCache {
		releaseIrepDecodedCode(ir)
	}
	s.irepMu.RUnlock()
}

func (s *SharedRuntime) getOrLoadIrep(scope string, bin []byte, relocate func(ir *Irep)) (*Irep, error) {
	key := irepCacheKey{scope: scope, ptr: unsafe.SliceData(bin), n: len(bin)}
	s.irepMu.RLock()
	ir := s.irepCache[key]
	s.irepMu.RUnlock()
	if ir != nil {
		return ir, nil
	}
	lb, err := ReadIrep(s.syms, bin)
	if err != nil {
		return nil, err
	}
	if relocate != nil {
		relocate(lb.Irep)
	}
	s.assignIrepIDs(lb.Irep)

	s.irepMu.Lock()
	if existing := s.irepCache[key]; existing != nil {
		s.irepMu.Unlock()
		return existing, nil
	}
	s.irepCache[key] = lb.Irep
	s.irepMu.Unlock()
	return lb.Irep, nil
}

func (s *SharedRuntime) getOrLoadVMMethod(codeBase64 string) (*Irep, error) {
	key := irepCacheKey{scope: "vm", ptr: unsafe.StringData(codeBase64), n: len(codeBase64)}
	s.irepMu.RLock()
	ir := s.irepCache[key]
	s.irepMu.RUnlock()
	if ir != nil {
		return ir, nil
	}
	code, err := base64.StdEncoding.DecodeString(codeBase64)
	if err != nil || len(code) == 0 {
		return nil, errors.New("invalid VM method bytecode")
	}
	lb, err := ReadIrep(s.syms, code)
	if err != nil {
		return nil, err
	}
	s.assignIrepIDs(lb.Irep)

	s.irepMu.Lock()
	if existing := s.irepCache[key]; existing != nil {
		s.irepMu.Unlock()
		return existing, nil
	}
	s.irepCache[key] = lb.Irep
	s.irepMu.Unlock()
	return lb.Irep, nil
}

func (mrb *MrbState) loadSharedOrPrivateIrep(scope string, bin []byte) (*Irep, error) {
	if mrb.shared != nil {
		return mrb.shared.getOrLoadIrep(scope, bin, nil)
	}
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		return nil, err
	}
	return lb.Irep, nil
}

func (s *SharedRuntime) getOrInternPkgSyms(pkgID int, syms []string) []MrbSym {
	s.pkgSymsMu.RLock()
	cached := s.pkgSyms[pkgID]
	s.pkgSymsMu.RUnlock()
	if cached != nil && len(cached) == len(syms) {
		return cached
	}
	interned := make([]MrbSym, len(syms))
	for i, name := range syms {
		interned[i] = s.syms.Intern(name)
	}
	s.pkgSymsMu.Lock()
	if existing := s.pkgSyms[pkgID]; existing != nil && len(existing) == len(syms) {
		s.pkgSymsMu.Unlock()
		return existing
	}
	s.pkgSyms[pkgID] = interned
	s.pkgSymsMu.Unlock()
	return interned
}

func (s *SharedRuntime) getOrParseOrb(name string, data []byte) (*OrbFile, error) {
	key := orbCacheKey{name: name, ptr: unsafe.SliceData(data), n: len(data)}
	s.orbMu.RLock()
	cached := s.orbCache[key]
	s.orbMu.RUnlock()
	if cached == nil {
		parsed, err := ParseOrb(name, data)
		if err != nil {
			return nil, err
		}
		s.orbMu.Lock()
		if existing := s.orbCache[key]; existing != nil {
			cached = existing
		} else {
			s.orbCache[key] = parsed
			cached = parsed
		}
		s.orbMu.Unlock()
	}
	clone := *cached
	clone.aot = nil
	clone.MountRoot = ""
	return &clone, nil
}
