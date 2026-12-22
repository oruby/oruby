#!/usr/bin/env python3
"""Attribute Rails request time to idioms (Ibis Phase 0, docs/ibis_next_targets.md).

Input: folded stacks ("root;...;leaf weight"), frames "file:Class#method".
pure writes them with -tags pure_rbprof (ORUBY_RBPROF=out -> out.folded);
MRI with stackprof in wall mode converted to the same format. Each sample
goes to the innermost frame that matches an idiom rule, so a relation built
inside a template counts as query building and a helper's own code counts
as that helper. Frames no rule knows (Go builtins, C functions, core
methods) pass the sample to their caller.

usage: ibis_idiom_profile.py NAME=FILE[:REQUESTS] ... [--top N] [--detail BUCKET]
  REQUESTS turns totals into ms per request.
"""
import collections
import re
import sys

FRAME = re.compile(r'^(<[^>]*>|.*?\.(?:rb|erb|haml|slim|builder|jbuilder|ru)|go|c)?:(.*)$')


def split_frame(f):
    m = FRAME.match(f)
    if not m:
        return '', f
    file = m.group(1) or ''
    i = file.rfind('/gems/')
    if i >= 0:
        file = file[i + 6:]
    return staging_root_path(git_checkout_path(file)), m.group(2)


STAGING_ROOT = re.compile(r'^app/(?=(app|config|lib|db|vendor)/)')


def staging_root_path(file):
    """An app staged in a directory named app is 'app/app/models/x.rb' in
    the MRI profiles (shortened at the first '/app/'): 'app/models/x.rb'."""
    return STAGING_ROOT.sub('', file, count=1)


GIT_CHECKOUT = re.compile(r'^([\w.-]+?)-[0-9a-f]{12}/(.*)$')


def git_checkout_path(file):
    """A bundler git checkout as an installed gem's path, so that the rules
    match it: 'rails-439aad5ac9b0/actionpack/lib/x.rb' (a monorepo's gem) ->
    'actionpack-0git/lib/x.rb', 'surfguard-e591aedeb388/lib/x.rb' ->
    'surfguard-0git/lib/x.rb'."""
    m = GIT_CHECKOUT.match(file)
    if not m:
        return file
    name, rest = m.group(1), m.group(2)
    if not rest.startswith('lib/') and '/lib/' in rest:
        name, rest = rest.split('/', 1)
    return name + '-0git/' + rest


def gem_of(file):
    """'activerecord-8.1.4.1/lib/...' -> 'activerecord' (None for non-gems)."""
    head = file.split('/', 1)[0]
    m = re.match(r'^(.+?)-\d[\w.]*$', head)
    return m.group(1) if m else None


# MRI's stackprof frames (sweeping), (marking), (garbage collection);
# pure_rbprof's "(garbage collection)" leaf
GC_LABEL = re.compile(r'\((garbage collection|sweeping|marking)\)$')

DB_LABEL = re.compile(
    r'(PG::Connection|\?)[#.](async_)?(exec|exec_params|exec_prepared|prepare|query|get_result|'
    r'describe_prepared|sync_exec\w*|send_query\w*)$'
    r'|SQLite3::(Statement|Database|ResultSet)[#.](step|prepare|execute\w*|bind_params|columns|types|next\w*|each)$'
    r'|Mysql2::(Client|Statement)[#.](query|execute|_query|prepare)$')

AR_ROWS = re.compile(r'active_record/(persistence|core|result|inheritance|attribute_methods|attributes|'
                     r'attribute_set|type|encryption|readonly_attributes|integration|timestamp|'
                     r'associations/(preloader|collection_proxy|association\.rb|has_many|belongs_to|singular)|'
                     r'model_schema|enum|store|aggregations|normalization|secure_token|serialization|marshalling)')
AR_QUERY = re.compile(r'active_record/(relation|scoping|associations/(association_scope|join_dependency|alias_tracker)|'
                      r'querying|statement_cache|table_metadata|sanitization|reflection|delegation|'
                      r'associations/collection_association|counter_cache)|/arel/|lib/arel')
AR_ADAPTER = re.compile(r'active_record/(connection_adapters|connection_handling|query_cache|log_subscriber|'
                        r'transactions|runtime_registry|query_logs|future_result|database_configurations|'
                        r'asynchronous_queries_tracker)')
AV_HELPER = re.compile(r'action_view/helpers/(\w+?)(_helper)?\.rb')
AV_MACHINERY = re.compile(r'action_view/(template|renderer|path_set|lookup_context|rendering|layouts|view_paths|'
                          r'digestor|dependency_tracker|path_registry|unbound_template|base\.rb|context|'
                          r'cache_expiry|record_identifier|helpers\.rb)')
AV_BUFFER = re.compile(r'action_view/(buffers|output_buffer|template/handlers)|core_ext/string/output_safety|erubi')
ROUTE_GEN = re.compile(r'action_dispatch/(journey/(formatter|visitors|format)|routing/(url_for|polymorphic_routes))'
                       r'|routing/route_set\.rb:.*(url_for|generate|path_for|full_url_for|handle_positional_args|'
                       r'UrlHelper|optimize|call)')
ROUTE_RECOG = re.compile(r'action_dispatch/(journey/(router|routes|nfa|gtg|path|scanner|parser|nodes)|'
                         r'routing/(route_set|mapper|endpoint|redirection))')
CONTROLLER = re.compile(r'(action_controller|abstract_controller)/')
MIDDLEWARE = re.compile(r'action_dispatch/(middleware|http|request|response|journey)|^rack-|^rack/|'
                        r'^rack-session|^railties|^puma|^propshaft|^vite_')


def classify(file, label, gem):
    """The idiom a frame belongs to, or None to pass the sample up."""
    if GC_LABEL.search(label):
        return 'GC'
    if DB_LABEL.search(label):
        return 'DB wait (driver)'
    path = file + ':' + label
    if file.endswith(('.erb', '.haml', '.slim', '.builder', '.jbuilder')):
        return 'view: template code'
    if file.startswith('app/'):
        part = file.split('/')[1] if '/' in file else 'other'
        return 'app: ' + part
    if gem is None:
        return None
    if gem == 'activerecord':
        if AR_ADAPTER.search(path):
            return 'AR: adapter, connection, logging'
        if AR_QUERY.search(path):
            return 'AR: relation and SQL building'
        if AR_ROWS.search(path):
            return 'AR: rows to objects, attributes'
        return 'AR: other'
    if gem == 'activemodel':
        return 'AR: rows to objects, attributes'
    if gem == 'actionview':
        m = AV_HELPER.search(path)
        if m:
            name = m.group(1)
            if name == 'translation':
                return 'I18n'
            return 'helper: ' + name
        if AV_BUFFER.search(path):
            return 'view: output buffer, escaping'
        if AV_MACHINERY.search(path):
            return 'view: render machinery (lookup, partials, layout)'
        return 'view: other'
    if gem == 'actionpack':
        if ROUTE_GEN.search(path):
            return 'routing: url generation'
        if CONTROLLER.search(path):
            return 'controller: framework (callbacks, params, render)'
        if ROUTE_RECOG.search(path):
            return 'routing: recognition, dispatch'
        return 'middleware, request, response'
    if gem == 'activesupport':
        if 'active_support/callbacks' in path:
            return 'callbacks (ActiveSupport)'
        if re.search(r'notifications|log_subscriber|logger|broadcast_logger|tagged_logging|subscriber', path):
            return 'instrumentation, logging'
        if 'inflector' in path or 'core_ext/string/inflections' in path:
            return 'inflector'
        if 'active_support/cache' in path:
            return 'cache store'
        if re.search(r'current_attributes|execution_wrapper|executor|reloader|isolated_execution_state', path):
            return 'executor, Current'
        if 'safe_buffer' in path or 'output_safety' in path:
            return 'view: output buffer, escaping'
        return 'ActiveSupport: other'
    if gem == 'i18n':
        return 'I18n'
    if re.match(r'rack|rack-session|railties|puma|propshaft|vite_ruby|vite_rails|thruster', gem):
        return 'middleware, request, response'
    if gem in ('concurrent-ruby', 'zeitwerk', 'tzinfo', 'logger'):
        return None
    return 'gem: ' + gem


def load(path):
    buckets = collections.Counter()
    detail = collections.defaultdict(collections.Counter)
    total = 0
    cache = {}
    with open(path, errors='replace') as f:
        for line in f:
            if line.startswith('#') or not line.strip():
                continue
            stack, _, w = line.rstrip('\n').rpartition(' ')
            try:
                w = int(w)
            except ValueError:
                continue
            frames = stack.split(';')
            total += w
            got = None
            for fr in reversed(frames):
                c = cache.get(fr)
                if c is None:
                    file, label = split_frame(fr)
                    c = classify(file, label, gem_of(file)) or ''
                    cache[fr] = c
                if c:
                    got = (c, fr)
                    break
            if got is None:
                buckets['server, unclassified'] += w
                detail['server, unclassified'][frames[-1][:120]] += w
            else:
                buckets[got[0]] += w
                detail[got[0]][got[1][:140]] += w
    return buckets, detail, total


def main(argv):
    top = 30
    want_detail = None
    runs = []
    i = 0
    while i < len(argv):
        a = argv[i]
        if a == '--top':
            top = int(argv[i + 1]); i += 2; continue
        if a == '--detail':
            want_detail = argv[i + 1]; i += 2; continue
        name, _, rest = a.partition('=')
        path, _, req = rest.partition(':') if rest.count(':') else (rest, '', '')
        runs.append((name, path, int(req) if req else 0))
        i += 1
    if not runs:
        print(__doc__)
        return 1
    data = [(name, req) + load(path) for name, path, req in runs]
    order = collections.Counter()
    for _, _, b, _, t in data[:1]:
        for k, v in b.items():
            order[k] = v
    for _, _, b, _, t in data[1:]:
        for k in b:
            order.setdefault(k, 0)
    head = f"{'idiom':52s}"
    for name, req, _, _, t in data:
        head += f" {name + ' %':>9s}" + (f" {name + ' ms/req':>14s}" if req else '')
    print(head)
    for k, _ in order.most_common(top):
        row = f"{k[:52]:52s}"
        for name, req, b, _, t in data:
            row += f" {100.0 * b.get(k, 0) / max(t, 1):8.1f}%"
            if req:
                row += f" {b.get(k, 0) / req:14.2f}"
        print(row)
    # DB wait and GC are no idioms: the coverage is of the rest (Ruby time)
    not_idioms = ('DB wait (driver)', 'GC', 'server, unclassified')
    for name, req, b, _, t in data:
        ruby = t - sum(b.get(k, 0) for k in not_idioms)
        idioms = [v for k, v in b.most_common() if k not in not_idioms]
        top5, top8 = sum(idioms[:5]), sum(idioms[:8])
        extra = ', '.join(f"{k} {100 * b.get(k, 0) / max(t, 1):.0f}%" for k in not_idioms if b.get(k, 0))
        print(f"\n{name}: total {t} ticks" + (f", {t / req:.2f} ms/req" if req else '') +
              f" ({extra}); of the rest, the top 5 idioms cover {100 * top5 / max(ruby, 1):.0f}%,"
              f" the top 8 {100 * top8 / max(ruby, 1):.0f}%")
    if want_detail:
        for name, req, b, d, t in data:
            print(f"\n== {name}: {want_detail}")
            for fr, v in d[want_detail].most_common(25):
                print(f"  {100.0 * v / t:5.1f}%  {fr}")
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
