#!/usr/bin/env python3
"""Generate a temporary Rack overlay for profiling one marked request.

Build the Ibis project with -tags 'oruby_pure pure_callprof' and the printed
go build -overlay argument. Warm the server, then send X-Ibis-Profile: 1 on
one request. The report goes to stderr. Use only with a single Rack worker.
"""

import json
import pathlib
import sys

if len(sys.argv) != 2:
    raise SystemExit("usage: request_profile_overlay.py OUTPUT_DIRECTORY")

root = pathlib.Path(__file__).resolve().parents[2]
output = pathlib.Path(sys.argv[1]).resolve()
output.mkdir(parents=True, exist_ok=True)
rack = root / "gem/rack/rack.go"
source = rack.read_text()
old_import = '"github.com/oruby/oruby/rt"'
new_import = old_import + '\n pureprofile "github.com/oruby/oruby/pure"'
signature = 'func dispatchRack(mrb *rt.MrbState, app rt.Value, keys *rackEnvKeys, w http.ResponseWriter, r *http.Request, body []byte, timing *DispatchTimings) rackResponse {'
replacement = '''var ibisProfiledOnce bool
''' + signature + '''
 if !ibisProfiledOnce && r.Header.Get("X-Ibis-Profile") == "1" {
  ibisProfiledOnce = true
  pureprofile.CallProfileReset()
  defer pureprofile.CallProfileDump(os.Stderr, 200, 1)
 }
'''
if source.count(old_import) != 1 or source.count(signature) != 1:
    raise SystemExit("Rack source changed; update the profiling overlay")
source = source.replace(old_import, new_import).replace(signature, replacement)
generated = output / "rack-callprof.go"
generated.write_text(source)
overlay = output / "rack-callprof-overlay.json"
overlay.write_text(json.dumps({"Replace": {str(rack): str(generated)}}) + "\n")
print(overlay)
