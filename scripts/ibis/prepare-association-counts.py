#!/usr/bin/env python3
"""Prepare named read-only ERB views in a disposable Rails build tree."""
import argparse
import re
import shutil
from pathlib import Path

# Accept a single straight-line ERB each block. Match complete output tags,
# never arbitrary Ruby strings, comments, or nested Ruby control flow.
def transform(source):
    tags = list(re.finditer(r"<%(.*?)%>", source, re.S))
    if any("<%" in tag[1] for tag in tags):
        return source
    controls = [tag for tag in tags if not tag[1].startswith("=")]
    if len(controls) != 2 or controls[1][1].strip() != "end":
        return source
    loop = re.fullmatch(r"\s*(@[a-z_]\w*)\.each do \|([a-z_]\w*)\|\s*", controls[0][1])
    if not loop:
        return source
    relation, owner = loop.groups()
    count = rf"({owner}\.([a-z_]\w*)\.size)"
    simple = re.compile(rf"=\s*{count}\s*")
    plural = re.compile(rf"""=\s*pluralize\({count},\s*"[^"#\\]*"\)\s*""")
    for tag in tags:
        if controls[0].end() <= tag.start() < controls[1].start():
            match = simple.fullmatch(tag[1]) or plural.fullmatch(tag[1])
            if match:
                start, end = match.span(1)
                read = f"::IbisAssociationCounts.read({relation}, {owner}, :{match[2]}) {{ {match[1]} }}"
                return source[:tag.start(1) + start] + read + source[tag.start(1) + end:]
    return source


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("views", type=Path, nargs="+")
    args = parser.parse_args()
    initializer = Path("config/initializers/ibis_association_counts.rb")
    helper = Path(__file__).with_name("association-counts.rb")
    if initializer.exists() and initializer.read_bytes() != helper.read_bytes():
        parser.error(f"{initializer} already exists")
    for view in args.views:
        source = view.read_bytes().decode()
        generated = transform(source)
        if source == generated:
            parser.error(f"no eligible count site in {view}")
        initializer.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(helper, initializer)
        view.write_bytes(generated.encode())
        print(f"Prepared association count in {view}")
