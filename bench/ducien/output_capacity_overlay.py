#!/usr/bin/env python3
"""Generate an opt-in Go overlay for Ducien's Action View output buffers.

Build the app-only Ibis project with the printed Go build overlay and the
oruby_pure tag. Set IBIS_OUTPUT_BUFFER_GROWTH=1 when starting that binary.
The overlay uses the Action View 8.1.4.1 OutputBuffer initializer in the
staged Ducien fixture.
"""

import json
from pathlib import Path
import sys


if len(sys.argv) != 2:
    raise SystemExit("usage: output_capacity_overlay.py OUTPUT_DIRECTORY")

root = Path(__file__).resolve().parents[2]
output = Path(sys.argv[1]).resolve()
output.mkdir(parents=True, exist_ok=True)
replacements = {}


def write_overlay(relative_path, original, replacement):
    source = root / relative_path
    contents = source.read_text()
    if contents.count(original) != 1:
        raise SystemExit(f"{relative_path} changed. Update the output capacity overlay.")
    target = output / source.name
    target.write_text(contents.replace(original, replacement))
    replacements[str(source)] = str(target)


string_doc = "// RString is a String: mutable bytes plus flags (struct RString)."
write_overlay("pure/string.go", string_doc, '''// This flag marks Action View buffers in the Ducien benchmark build.
const strFlagRenderReserve = 1 << 31

func (mrb *MrbState) HintRenderStringGrowth(s Value) {
	s.basic().flags |= strFlagRenderReserve
}

func appendRenderStringBytes(dst *RString, src []byte) {
	if dst.flags&strFlagRenderReserve != 0 {
		need := len(dst.b) + len(src)
		if need > cap(dst.b) && need >= 4096 {
			dst.flags &^= strFlagRenderReserve
			if need < 16384 {
				b := make([]byte, len(dst.b), 16384)
				copy(b, dst.b)
				dst.b = b
			}
		}
	}
	dst.b = append(dst.b, src...)
}

''' + string_doc)

write_overlay("pure/string_methods.go",
              "self.str().b = append(self.str().b, o.str().b...)",
              "appendRenderStringBytes(self.str(), o.str().b)")

signature = "func srvInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {"
write_overlay("gem/rack/rack.go", signature, signature + '''
	if os.Getenv("IBIS_OUTPUT_BUFFER_GROWTH") == "1" {
		mrb.DefineMethodV(mrb.StringClass(), "__ibis_hint_render_growth__", func(mrb *rt.MrbState, self rt.Value) rt.Value {
			mrb.HintRenderStringGrowth(self)
			return self
		}, mrb.ArgsNone())
		_, err := mrb.EvalString(`
class ActionView::OutputBuffer
  def initialize(buffer = "")
    @raw_buffer = String.new(buffer)
    @raw_buffer.encode!
    @raw_buffer.__ibis_hint_render_growth__
  end
end
`, "(ibis output buffer growth)", 1, mrb.TopSelf(), mrb.ObjectClass())
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
''')

overlay = output / "output-capacity.json"
overlay.write_text(json.dumps({"Replace": replacements}) + "\n")
print(overlay)
