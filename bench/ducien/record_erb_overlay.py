#!/usr/bin/env python3
"""Print a go build overlay for recording Ibis ERB definitions.

Set IBIS_RECORD_ERB_EVALS to a new JSONL file, run the built application and
request the routes to compile. Pass the resulting file to --ibis-evals.
"""

import argparse
import json
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("project", type=Path, help="generated Ibis project")
parser.add_argument("work", type=Path, help="directory for the Go overlay")
args = parser.parse_args()

main = args.project.absolute() / "main/main.go"
source = main.read_text()
if source.count("func main() {") != 1 or '"github.com/oruby/oruby/pure"' not in source:
    parser.error("expected an Ibis standalone main/main.go")
source = source.replace("import (", 'import (\n "encoding/json"\n "sync"', 1)
source = source.replace(
    "func main() {",
    """func main() {
    if name := os.Getenv("IBIS_RECORD_ERB_EVALS"); name != "" {
        out, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
        if err != nil { panic(err) }
        enc := json.NewEncoder(out)
        var mu sync.Mutex
        seen := map[string]bool{}
        oruby.EvalRecorder = func(src, file string, line int) {
            canonical, _, ok := oruby.AotNormalizeERB(src, file)
            if !ok { return }
            key := oruby.AotERBKey(canonical, file, line)
            mu.Lock()
            defer mu.Unlock()
            if seen[key] { return }
            seen[key] = true
            if err := enc.Encode(map[string]any{"src": src, "file": file, "line": line, "erb": true}); err != nil {
                panic(err)
            }
        }
    }
""",
)
work = args.work.resolve()
work.mkdir(parents=True, exist_ok=True)
generated = work / "record_erb.go"
generated.write_text(source)
overlay = work / "record_erb.json"
overlay.write_text(
    json.dumps({"Replace": {str(p): str(generated) for p in (main, main.resolve())}}) + "\n"
)
print(overlay)
