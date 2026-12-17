#!/usr/bin/env python3
"""Instrument repeated link_to record arguments in a staged ERB and Rails 8.1.4.1."""
import argparse
import re
from pathlib import Path
import shutil

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("view", type=Path)
parser.add_argument("actionpack", type=Path)
args = parser.parse_args()
if args.actionpack.name != "actionpack-8.1.4.1":
    parser.error("requires actionpack-8.1.4.1")
view = args.view.read_text()
tags = list(re.finditer(r"<%(.*?)%>", view, re.S))
control = [tag for tag in tags if not tag[1].startswith("=")]
if len(control) != 2 or control[1][1].strip() != "end":
    parser.error("expected one simple each loop")
loop = re.fullmatch(r"\s*(@[a-z_]\w*)\.each do \|([a-z_]\w*)\|\s*", control[0][1])
if not loop:
    parser.error("unsupported loop")
owner = loop[2]
link = re.compile(rf'=\s*link_to\s+(?:"[^"#\\]*"|{owner}\.[a-z_]\w*),\s*{owner}(?:\s*,|\s*$)')
sites = [tag for tag in tags if control[0].end() <= tag.start() < control[1].start() and link.match(tag[1])]
if len(sites) != 2 or "__ibis_row_paths" in view:
    parser.error("expected two link_to calls targeting the loop record")
# Wrap both calls with one exception-safe, invocation-local scope. Leave the
# Ruby helper expressions intact, so blocks, arguments and overrides are live.
start, end = sites[0].start(), sites[1].end()
view = (
    view[:start] + "<% __ibis_row_paths = Thread.current[:__ibis_row_paths]; "
    "begin; Thread.current[:__ibis_row_paths] = [] %>" + view[start:end]
    + "<% ensure; Thread.current[:__ibis_row_paths] = __ibis_row_paths; end %>" + view[end:]
)

def edit(path, before, after):
    source = path.read_text()
    if source.count(before) != 1:
        parser.error(f"unexpected Action Pack source in {path}")
    return path, source.replace(before, after)

base = args.actionpack / "lib/action_dispatch"
# Insert the fast path inside the bundled implementation, so overridden
# route helpers, formatters and URL-option methods still dispatch normally.
journey = edit(base / "journey/visitors.rb", "        parts = @parts.dup\n",
    """        if (slot = Thread.current[:__ibis_row_paths]) && @parameters.size == 1 && @children.size == 1
          cached = ::IbisRowPaths.format(slot, self, @parts, @parameters.first, @children.first, hash)
          return cached if cached
        end
        parts = @parts.dup
""")
helper = Path(__file__).with_name("row-paths.rb")
initializer = Path("config/initializers/ibis_row_paths.rb")
if initializer.exists():
    parser.error(f"{initializer} already exists")
for path, source in [journey, (args.view, view)]:
    path.write_text(source)
initializer.parent.mkdir(parents=True, exist_ok=True)
shutil.copyfile(helper, initializer)
print(f"Prepared two links to {owner} in {args.view}")
