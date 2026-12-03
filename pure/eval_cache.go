package pure

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

type evalCacheRecord struct {
	File   string
	Line   int
	Source [sha256.Size]byte
	Scope  string
	RITE   []byte
}

type evalCacheFile struct {
	Version int
	Records []evalCacheRecord
}

func makeEvalCacheKey(source, filename string, line int, scope string) evalCacheKey {
	if filename == "" {
		filename = "(eval)"
	}
	if line <= 0 {
		line = 1
	}
	return evalCacheKey{filename, line, sha256.Sum256([]byte(source)), scope}
}

// WriteCache writes the RITE units compiled so far. Take the snapshot after
// training has finished if the cache must cover the entire workload.
func (s *SubprocessEvalCompiler) WriteCache(w io.Writer) error {
	var records []evalCacheRecord
	s.cache.Range(func(k, v any) bool {
		key := k.(evalCacheKey)
		records = append(records, evalCacheRecord{key.filename, key.line, key.sum, key.scope, v.([]byte)})
		return true
	})
	slices.SortFunc(records, func(a, b evalCacheRecord) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line),
			slices.Compare(a.Source[:], b.Source[:]), cmp.Compare(a.Scope, b.Scope))
	})
	return json.NewEncoder(w).Encode(evalCacheFile{Version: 1, Records: records})
}

// CachedEvalCompiler loads precompiled bytecode with no fallback compiler.
// Its keys include the source, original file and line, and lexical locals.
type CachedEvalCompiler struct {
	units map[evalCacheKey][]byte
}

// ReadEvalCache loads a cache written by WriteCache.
func ReadEvalCache(r io.Reader) (*CachedEvalCompiler, error) {
	var file evalCacheFile
	d := json.NewDecoder(r)
	if err := d.Decode(&file); err != nil {
		return nil, fmt.Errorf("decode eval cache: %w", err)
	}
	if file.Version != 1 {
		return nil, fmt.Errorf("unsupported eval cache version %d", file.Version)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after eval cache")
	}
	c := &CachedEvalCompiler{units: make(map[evalCacheKey][]byte, len(file.Records))}
	for _, record := range file.Records {
		key := evalCacheKey{record.File, record.Line, record.Source, record.Scope}
		if _, exists := c.units[key]; exists || len(record.RITE) < 4 || string(record.RITE[:4]) != "RITE" {
			return nil, fmt.Errorf("invalid eval cache record at %s:%d", record.File, record.Line)
		}
		c.units[key] = record.RITE
	}
	return c, nil
}

// RestoreCache primes the compiler with a prior training run. Cache misses
// can still be compiled and included in the next WriteCache snapshot.
func (s *SubprocessEvalCompiler) RestoreCache(r io.Reader) error {
	cache, err := ReadEvalCache(r)
	if err != nil {
		return err
	}
	for key, unit := range cache.units {
		s.cache.LoadOrStore(key, unit)
	}
	return nil
}

func (c *CachedEvalCompiler) Compile(source, filename string, line int) ([]byte, error) {
	return c.lookup(makeEvalCacheKey(source, filename, line, ""))
}

func (c *CachedEvalCompiler) CompileWithLocals(source, filename string, line int, locals [][]string) ([]byte, error) {
	scope, err := json.Marshal(locals)
	if err != nil {
		return nil, err
	}
	return c.lookup(makeEvalCacheKey(source, filename, line, string(scope)))
}

func (c *CachedEvalCompiler) lookup(key evalCacheKey) ([]byte, error) {
	if unit, ok := c.units[key]; ok {
		return unit, nil
	}
	return nil, fmt.Errorf("eval cache miss at %s:%d (source SHA-256 %x)", key.filename, key.line, key.sum)
}
