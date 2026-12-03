package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

// ReadEvalSources reads the JSON lines emitted by an eval recorder.
func ReadEvalSources(path string) ([]EvalSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var evals []EvalSource
	for n, input := range bytes.Split(data, []byte{'\n'}) {
		line := bytes.TrimSpace(input)
		if len(line) == 0 {
			continue
		}
		var ev EvalSource
		if err := json.Unmarshal(line, &ev); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n+1, err)
		}
		evals = append(evals, ev)
	}
	return evals, nil
}
