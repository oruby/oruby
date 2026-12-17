//go:build ibis_record_erb

package pure

import (
	"encoding/json"
	"os"
	"sync"
)

// Training builds record distinct Action View evals for orubyc --ibis-evals.
// Use an exclusive file so a failed training run cannot contaminate a retry.
func init() {
	path := os.Getenv("IBIS_RECORD_ERB_EVALS")
	if path == "" {
		return
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		panic(err)
	}
	enc := json.NewEncoder(out)
	var mu sync.Mutex
	seen := make(map[string]bool)
	EvalRecorder = func(src, file string, line int) {
		canonical, _, ok := AotNormalizeERB(src, file)
		if !ok {
			return
		}
		key := AotERBKey(canonical, file, line)
		mu.Lock()
		defer mu.Unlock()
		if seen[key] {
			return
		}
		record := struct {
			Src  string `json:"src"`
			File string `json:"file"`
			Line int    `json:"line"`
			ERB  bool   `json:"erb"`
		}{src, file, line, true}
		if err := enc.Encode(record); err != nil {
			panic(err)
		}
		seen[key] = true
	}
}
