#!/usr/bin/env python3
"""Join an Ibis static census with a request profile.

usage: ibis_census_join.py CENSUS.json PROFILE.folded REQUESTS [--top N]

The census (ibis-census.json, written by the Ibis build) says, per app
method and template, how many call sites of each idiom are static, per-class
or dynamic. The profile (folded stacks, as for ibis_idiom_profile.py) says
where request time goes. For every sample in an idiom bucket this finds the
innermost app frame above the idiom's work (the controller action, model
method or template that asked for it) and weights the time by that frame's
census: the share of its sites of the idiom that are static.

Reported per idiom, in ms per request:
  time        Ruby time in the idiom's buckets
  in census   time under an app frame that has sites of the idiom
  static      that time times the frame's static share
  +per-class  more time if per-class sites (a class guard) count too
  no owner    time with no app frame above it (Rails internals)
  no site     time under an app frame without sites of the idiom (an ivar
              or a lazy relation the census cannot follow)

The estimate is an upper bound for "Ibis prepares this at build time": a
static site's idiom work is not all skippable (binds, rows, output remain).
"""
import collections
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from ibis_idiom_profile import classify, gem_of, split_frame  # noqa: E402

# profile bucket -> census idiom group
GROUPS = {
    'AR: relation and SQL building': 'query',
    'AR: rows to objects, attributes': 'query',
    'AR: adapter, connection, logging': 'query',
    'routing: url generation': 'url',
    'I18n': 'i18n',
    'view: render machinery (lookup, partials, layout)': 'render',
}
CENSUS = {
    'query': ('query: relation chain', 'query: association read'),
    'url': ('url: named route helper', 'url: polymorphic, url_for, redirect_to'),
    'i18n': ('i18n: translate, localize, human names',),
    'render': ('render: template, partial',),
    'tag': ('tag and form helpers',),
}
TEMPLATE = ('.erb', '.haml', '.slim', '.builder', '.jbuilder')


def group_of(bucket):
    if bucket in GROUPS:
        return GROUPS[bucket]
    if bucket.startswith('helper: '):
        return 'tag'
    if bucket == 'instrumentation, logging':
        return 'instrumentation'
    return None


def is_app(file):
    return file.startswith(('app/', 'lib/'))


def method_name(label):
    return re.split(r'[#.]', label)[-1]


def load_census(path):
    rep = json.load(open(path))
    by_method = {}
    by_file = collections.defaultdict(lambda: collections.defaultdict(collections.Counter))
    for m in rep['methods']:
        counts = {}
        for group, ids in CENSUS.items():
            c = collections.Counter()
            for i in ids:
                for k, v in m['idioms'].get(i, {}).items():
                    c[k] += v
            if sum(c.values()):
                counts[group] = c
                by_file[m['file']][group].update(c)
        key = m['file'] if m['file'].endswith(TEMPLATE) else (m['file'], m['name'])
        prev = by_method.setdefault(key, {})
        for g, c in counts.items():
            prev.setdefault(g, collections.Counter()).update(c)
    return rep, by_method, by_file


def main(argv):
    if len(argv) < 3:
        print(__doc__)
        return 1
    census_path, prof_path, req = argv[0], argv[1], int(argv[2])
    rep, by_method, by_file = load_census(census_path)
    rows = collections.defaultdict(collections.Counter)
    fcache = {}
    total = 0
    with open(prof_path, errors='replace') as f:
        for line in f:
            if line.startswith('#') or not line.strip():
                continue
            stack, _, w = line.rstrip('\n').rpartition(' ')
            try:
                w = int(w)
            except ValueError:
                continue
            total += w
            frames = stack.split(';')
            parsed = []
            for fr in frames:
                p = fcache.get(fr)
                if p is None:
                    file, label = split_frame(fr)
                    p = (file, label, classify(file, label, gem_of(file)) or '')
                    fcache[fr] = p
                parsed.append(p)
            ci = next((i for i in range(len(parsed) - 1, -1, -1) if parsed[i][2]), None)
            if ci is None:
                continue
            group = group_of(parsed[ci][2])
            if group is None:
                continue
            r = rows[group]
            sub = rows[group + ': ' + parsed[ci][2]] if group == 'query' else collections.Counter()
            r['time'] += w
            sub['time'] += w
            if group == 'instrumentation':
                continue
            owner = next((parsed[i] for i in range(ci - 1, -1, -1) if is_app(parsed[i][0])), None)
            if owner is None:
                r['no owner'] += w
                sub['no owner'] += w
                continue
            file, label, _ = owner
            key = file if file.endswith(TEMPLATE) else (file, method_name(label))
            c = by_method.get(key, {}).get(group)
            if c is None:
                c = by_file.get(file, {}).get(group)  # a block frame: the file's sites
            if not c:
                r['no site'] += w
                sub['no site'] += w
                continue
            n = sum(c.values())
            for x in (r, sub):
                x['in census'] += w
                x['static'] += w * c['static'] / n
                x['per-class'] += w * c['per_class'] / n
    ms = lambda v: v / req
    print(f"census: {rep['inputs']['methods']} methods, {rep['inputs']['templates']} templates, "
          f"{rep['inputs']['call_sites']} sites; profile {total} ticks, {ms(total):.2f} ms/req\n")
    print(f"{'idiom':16s} {'time':>7s} {'in census':>10s} {'static':>7s} {'+per-class':>11s} "
          f"{'no owner':>9s} {'no site':>8s}   (ms/req)")
    sums = collections.Counter()
    subs = sorted(k for k in rows if k.startswith('query: '))
    for g in ['query'] + subs + ['url', 'i18n', 'render', 'tag', 'instrumentation']:
        r = rows.get(g, collections.Counter())
        name = '  ' + g.split(': ', 1)[1][4:] if g.startswith('query: ') else g
        print(f"{name[:16]:16s} {ms(r['time']):7.2f} {ms(r['in census']):10.2f} {ms(r['static']):7.2f} "
              f"{ms(r['per-class']):11.2f} {ms(r['no owner']):9.2f} {ms(r['no site']):8.2f}")
        if not g.startswith('query: '):
            sums.update(r)
    print(f"{'all':16s} {ms(sums['time']):7.2f} {ms(sums['in census']):10.2f} {ms(sums['static']):7.2f} "
          f"{ms(sums['per-class']):11.2f} {ms(sums['no owner']):9.2f} {ms(sums['no site']):8.2f}")
    events = rep.get('events') or []
    quiet = [e['name'] for e in events if not e['listening']]
    print(f"\ninstrumentation: {len(quiet)} of {len(events)} per-request events have no listener at boot")
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
