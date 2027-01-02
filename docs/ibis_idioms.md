# The Ibis idiom catalog

Rails programs spend much of their time in a few dozen small framework
methods: appending to the ERB output buffer, `String#blank?`, header reads,
`I18n.config`, tag attribute building. pure runs these in Go when it can
prove the call means what Rails means by it, and runs the Ruby method
otherwise. The catalog is the one place that lists them:
`pure/idioms.go`, `callSiteIdioms`.

This is the Phase 1 mechanism of [ibis_next_targets.md](ibis_next_targets.md).
Rails keeps running every request; an entry replaces one call, never a route.

## An entry

```go
{name: "actionview: OutputBuffer#safe_append=, #safe_concat", parity: "TestErbFastOutputBuffer",
    methods: []string{"safe_append=", "safe_concat"},
    is:      func(mrb *MrbState, ef *erbFastState, s *idiomSite) bool { return s.cls == ef.outBufCls },
    idiomCalls: idiomCalls{fn1: (*MrbState).erbSafeAppend}},
```

Each entry has four parts.

1. **Recognizer and guard (`methods` and `is`).** It runs once per call site,
   when the site's method cache is filled with a method of one of those names.
   It sees the receiver class, the method's owner, and the method itself,
   including its bytecode.
   The site is refilled whenever the method or class changes: redefinition,
   include, a new singleton class. An app or gem that overrides the method
   therefore loses the fast path, never its own behaviour. Some entries
   read the bytecode they replace. For example, `irepReturnsConstBool`
   checks that `NilClass#present?` really is `false`, and
   `irepReturnsIvarNil` checks that `SafeBuffer#html_safe?` is
   `@html_unsafe.nil?`.
2. **Go body (`idiomCalls`).** One function per argument count: `fn0`, `fn1`,
   `fn2`, `fnN` for more, `fnKw` for one literal keyword. It returns the
   result and true. Bytecode and compiled code call the same functions; calls
   with other counts run the Ruby method.
3. **Ruby fallback.** If the body is handed an argument it does not handle
   (another type, a subclass, a frozen buffer, a Hash with mixed key types),
   it returns false, with nothing changed. The Ruby method then runs as an
   ordinary call, so a guard that is too strict costs speed, never correctness.
4. **Parity test.** The test the entry names must:
   - check that the Go and Ruby results agree;
   - make the entry run in Go at least once.

   `TestIdiomCatalogEntriesHaveParityTests` enforces both for every entry. A
   test that passes because the fast path never fired proves nothing.

   `runIdiomParity` runs a program with the catalog off and on and returns
   both results. It is the simplest way to write a new parity test.

The parity tests run small copies of Rails' methods, so they are always there
but only as good as the copy. `TestRailsShortcutsRealGems` (`cmd/orubyc`)
runs programs over the installed gems of Rails itself, with the catalog off
and on, and compares about 28,000 results: SQL, relations and association
loads (SQLite, and PostgreSQL's visitor), translations, and query results of
the PostgreSQL adapter. It is skipped where the gems are not installed. The
programs are in `cmd/orubyc/testdata/rails_shortcuts`; add to them with every
shortcut.

## Switches

- `ORUBY_IDIOMS=off` turns the catalog off: every call runs its Ruby method.
  Use it to rule the catalog in or out when an app misbehaves.
- `ORUBY_IDIOM_STATS=<file>` counts three things per entry:
  - the call sites that took the entry;
  - the calls it ran;
  - how many of those calls fell back to Ruby.

  The file is rewritten every two seconds and when a state closes. Without
  the variable, no call touches the counters.

Read the stats file before optimizing an entry. A guard that rejects most
real calls looks fine in tests that use the guard's own assumptions. The
first real-app run found exactly that: Rails 8's `SafeBuffer#html_safe?` is
`@html_unsafe.nil?`, not `true`, so every SafeBuffer fell back.

## Arel queries

`activerecord: Arel::Visitors::ToSql#compile` (`pure/arel_fast.go`) is the
largest entry. It walks the Arel tree of a SELECT and builds the SQL and the
bind list in Go. It is not a cache. Every query is built from its own tree.

- It covers ActiveRecord 8.1 with prepared statements on, and visitors that
  leave `ToSql`'s methods alone apart from the overrides it knows (PostgreSQL's
  `$1` binds and `CROSS JOIN`, SQLite's `OFFSET` without `LIMIT`).
- The walk changes no Ruby object, so at anything it does not know it stops
  and the Ruby visitor compiles the query from the start: CTEs, windows,
  optimizer hints, comments, writes, a node class of the app's own, or an Arel
  class with a method redefined or a module prepended.
- The first query of each new shape (node classes and branches taken) is
  compiled by both. Go compiles that shape alone only if the SQL, binds and
  collector flags agreed.

`ORUBY_AREL_CHECK=1` compiles every query with both and prints any that
differ to stderr. The stats file ends with a line that counts the queries
compiled by Go, by both and by Ruby.

## Route helpers

`actionpack: UrlHelper#call` (`pure/url_fast.go`) generates the path or URL of a
named route helper, `*_path` and `*_url`. Rails has a short way of its own, but not when
`default_url_options` is set (a locale in the path) or an option is given;
it then merges about ten Hashes for each link. No path is kept: each is built
from its own arguments.

- It covers ActionPack 8.1 and 8.2, Rails' short way too.
- The text before the path of a URL (`https://host:port`) is Ruby's own: it is
  cut from the first URL with the same `host`, `protocol`, `port`, `subdomain`,
  `domain` and `tld_length`, and the settings these fall back to, whether they
  come from the request or the call. Rails' rules for hosts are not ported. At
  most 256 are kept, since clients choose the `Host` header. A host with a
  slash, a user with a password, and an app's own `domain_extractor` stay in Ruby.
- Per call, Rails 8.2, for `post_url(record)`: 3.24 us in Ruby on pure, 0.66 us
  in Go (MRI 2.03, YJIT 0.96); with an option 5.37 and 0.76 (MRI 3.34, YJIT 1.90).
  Campfire's pages gain 0-2%: links are a small part of them.
- `url_options`, `_routes`, `to_param` and `optimize_routes_generation?` are
  called as Ruby methods, so an app's own versions count.
- It leaves to Ruby: a missing or invalid part (Ruby raises the error),
  `anchor`, `trailing_slash`, `params`, `user`, an Array, Hash or record in
  the query, a route with `:controller` or `:action` in its path, a class of
  Rails' routing with a method redefined or a module prepended.
- The first path of each new shape (helper, option names and kinds) is
  generated by both, as for Arel.

`ORUBY_URL_CHECK=1` generates every path with both and prints any that
differ to stderr. The stats file counts the paths by Go, by both and by Ruby.

## Translations

`i18n: TranslationHelper#t, I18n.t (plain)` (`pure/i18n_fast.go`) translates a
view's `t(key)` and `I18n.t(key)`, with or without a String `default:`. Rails
goes through four `translate` methods and copies the options at each. No text
is kept: the current locale and the backend's translations are read at the
call.

- It covers i18n 1.14 and 1.15 with `I18n::Backend::Simple`, with or without
  `Fallbacks`, and ActionView's helper: lazy keys (`t(".title")`) and `_html`
  keys too.
- A view's text that no locale has goes straight to Rails' own last step
  (`missing_translation`), which tells the application's exception handler
  and builds the `<span>`: about 7 instead of 17 us.
- It leaves to Ruby: any other option (`count:`, a value to interpolate,
  `locale:`, `scope:`), a text with `%{...}`, a Hash, Array, number or Symbol
  link, `I18n.t` of a missing text without a default, `raise_on_missing_translations`, a
  backend or module with its own lookup, a class of I18n or the helper with a
  method redefined or a module prepended.
- The first translation of each key in a locale is made by both.

`ORUBY_I18N_CHECK=1` translates everything with both and prints any that
differ to stderr. The stats file counts the texts by Go, by both and by Ruby.

## Relations

`activerecord: Merger#merge, build_where_clause, find_target (plain)`
(`pure/relation_fast.go`) skips steps of ActiveRecord that cannot change
the result. The relations, clauses and Arel nodes are the ones Ruby makes.

- `merge` of a relation that sets nothing (every association load merges its
  model's default scope, mostly empty) or only conditions.
- `where(column: value)` with a number, String, Symbol, `true`, `false` or
  `nil`, when the name is a plain column: not an alias, association,
  aggregation or dotted name. A Range, Array, record, Float or relation runs
  in Ruby. The first `where` of each model, column and kind of value is built
  by both.
- An association without a scope of its own, on models without default or
  current scopes, runs its cached statement without first building the
  relation that Rails only asks whether it eager loads.
- The scope of a `belongs_to`, `has_one` or `has_many` with one key, also with
  a type (`as:`) or a scope of its own that only sets conditions, as Active
  Storage and Action Text declare theirs. `through`, composite keys,
  extensions and scopes that order, limit or include run in Ruby.

A gem that redefines a method of these classes, or prepends to them, turns
all of it off; the stats file then names the class. `ORUBY_RELATION_CHECK=1`
builds every `where` with both and prints any that differ to stderr (NaN and
non-deterministic encryption never equal themselves and stay in Ruby).

## Query results

`activerecord: PostgreSQL cast_result` (`pure/result_fast.go`) keeps what
Rails works out again for every query: the type of each column, and the
Hashes of types and positions by name that a Result makes when first asked.

- They depend on the names, type OIDs and modifiers of the columns, and on
  the adapter's type map. The first result with a list of columns asks Rails'
  own `get_oid_type`; later ones share the frozen Arrays and Hashes. Rows are
  never kept.
- When the type map changes (an extension, enum or type registered or loaded
  again) the types are asked for again.
- A result without columns, one in single row mode, and an adapter with its
  own `get_oid_type` run in Ruby, as does everything once a gem redefines or
  prepends to a method of these classes.

## Repeated queries

`activerecord: Relation#pluck from the query cache` (`pure/pluck_fast.go`)
answers `Model.pluck` and `Model.pick` when Rails' query cache already has the
rows. Rails finds them only after it built the relation's Arel tree, SQL, binds
and column types again.

- Those depend on the model, its table and its name, the columns and the limit.
  They are kept; rows never are. The connection's own `lookup_sql_cache` is
  asked for the rows, so writes, `uncached` and notifications work as in Rails.
- Only relations without values other than a limit, with columns that are
  `Arel.sql` literals or Symbols of the model's columns. A new shape runs in
  Ruby first, and Go must then get an `eql?` answer.
- Not taken from compiled Ruby that passes a splat, which is how `pick` calls
  `pluck` when Rails itself is compiled (`aot_scope: all`).
- Measured on Campfire (Rails 8.2.0.alpha), whose views ask for a table's
  version with `pick` for each message: 12-15% less time on three of four pages.
  A page that repeats no such query gains nothing.

## Records

`pure/record_fast.go` answers chains of small ActiveRecord methods that end in
one lookup: `association(name)` of an association asked for before, `reader`
of a `belongs_to` or `has_one` that is loaded and not stale, `_read_attribute`
and its relatives, and `attributes`. Integer, String and Boolean columns are
cast in Go; other types cast in Ruby. Values are kept where Rails keeps them,
and nothing else is remembered. Ruby runs stale, unloaded, polymorphic, through
and deprecated associations, assigned attributes, composite keys and names the
row does not have. Rails 8.2 keeps rows by position (`SlotRows`).

## Asset tags, remembered

`pure/asset_fast.go` keeps Ruby's own answer of `image_tag`,
`stylesheet_link_tag`, `asset_path` and `javascript_importmap_tags`, and gives
it again while everything it depends on is the same: the arguments, the view's
`asset_host` and `relative_url_root`, the image and stylesheet settings,
Propshaft's static resolver, the importmap's cache, and for stylesheets the
`Link` header before the call (the header after it is part of the answer).

- A call is kept when it is seen the second time, at most 2,048 of them.
- Ruby runs: development's dynamic resolver, Sprockets, an `asset_host` that is
  a Proc, has `%d` or no protocol, nonces, integrity, early hints, and helpers
  the application defines itself.
- `ORUBY_ASSETS_CHECK=1` has Ruby answer every call and compares.
- `ORUBY_IDIOM_STATS` lists why calls went to Ruby.

## Signed and encrypted cookies

`cookies.signed[name]`, `cookies.encrypted[name]` and their `[]=` run in Go
(`pure/cookie_fast.go`). Every request with a session uses them. Rails makes
an encryptor per request and derives its keys again; Go reads Rails' first
encryptor of a configuration and keeps its key.

- Done in Go: AES-256-GCM and HMAC (SHA1, SHA256, SHA512), cookies with
  metadata, the `:json` and `:hybrid` serializers, and plain values.
- Everything else is Ruby's from the start: a cookie that does not verify
  (Ruby tries the rotated keys), an expired one, one for another name, other
  serializers, text with `<`, `>` or `&`, a cookie above 4 KB.
- `Rack::Utils.parse_cookies_header` is a shortcut of its own.
- Reading an encrypted cookie takes 1.1 us instead of 13 (MRI's interpreter: 5). On
  Campfire a signed-in page from its page cache takes 11-12% less time.

## Rails versions

The shortcuts for SQL, routes, relations, results, repeated queries, cookies and translations
stand in for Rails
methods, so they are right only while those methods say what they said when
the shortcut was written. Rails changes them in patch releases too, so the
build looks at the code and not at the version number:

- `ibis/railscheck/parts.go` lists the methods each shortcut relies on,
  `known.go` the fingerprint of every reviewed text of them (Rails 8.1.0 to
  8.1.4.1, 8.2.0.alpha at commit 439aad5ac9b0, i18n 1.14.0 to 1.15.2). Comments and layout do not count.
- `oruby build` fingerprints the gems it packs. A shortcut with a method it
  does not know stays off, by itself, and Ruby runs that part:

  ```
  oruby build: 5 of 6 Rails shortcuts fit activerecord 8.3.0, ...
    named routes: off, Ruby runs it (changed: action_dispatch/journey/formatter.rb#generate)
  ```

- Where releases differ in a way a shortcut handles, the fingerprint carries
  a variant (`ibis/railsparts`), chosen once at boot:
  where i18n 1.14 keeps its config and fallbacks, and for Rails 8.2 that
  associations find their records by an `AssociationRoute` and that
  `cast_result` loads all unknown types in one query.
- 8.2 was reviewed before its release. A commit after the one above that
  changes one of the methods turns that shortcut off until it is reviewed.
- Rails before 8.1 is not supported: Ruby runs the parts whose methods differ.
- A program without this check (not an Ibis build, the tests) runs them for
  Rails 8.1 and i18n 1.15 only.

For a new release, unpack its gems into a directory as `NAME-VERSION` and run
`go run ./cmd/ibis-railscheck DIR`, then `-diff OLD NEW` for the texts that
changed. Review them against the shortcut, compare results with the real gems
with the catalog on and off, and add the lines `-table DIR` prints to
`known.go`, with a variant if one is needed. "On" only says that the texts
are known: look at the counts of `ORUBY_IDIOM_STATS` too. Rails 8.2 deprecates
methods of the PostgreSQL adapter, which defines them again; the class then
counted as patched and every result went to Ruby. A class of which only some
methods matter is watched with `classGuard.addMethods`. The view and tag helpers of
`pure/erb_fast.go` are not part of this check: they look at the methods they
find at run time.

## Adding an entry

1. Find the method in a profile (`scripts/ibis_idiom_profile.py --detail`)
   and confirm that its call count is high (`ORUBY_IDIOM_STATS` of a similar
   entry, or the profile's inclusive time).
2. Write the Go body against the Ruby source of the gem version the app
   bundles. Return false for anything unusual.
3. Add the entry with the narrowest recognizer that still matches the real
   app: class identity, and the bytecode if the method is one an app might
   redefine. A shortcut for a whole part of Rails watches the classes it
   stands in for with a `classGuard` (`pure/rails_parts.go`).
4. Add a parity test, preferably with `runIdiomParity`, and the gem's own
   method body copied as the Ruby side.
5. Gate it on two apps: `ORUBY_IDIOMS=off` against on, plus the share of
   calls the stats file shows running in Go.

## Measured (2026-12-22, c=1, one worker)

| app | catalog off | catalog on |
|---|---|---|
| Ducien | 72 rps | 75 rps (+4%) |
| Campfire (uncached) | 22.5 rps | 25 rps (+11%) |

Share of calls that run in Go after the SafeBuffer fix:

| entry | Ducien | Campfire |
|---|---|---|
| `OutputBuffer#<<` | 98.7% (was 47%) | 99.9% (was 27%) |
| `String#html_safe` | 100% (was 0%) | 100% (was 0%) |

Open: `Concurrent::Map#[]` runs only 38% of Ducien's calls in Go (about 450
Ruby fallbacks per request). The backend Hash mixes key types or has a
default proc. Each fallback is a tiny Ruby method, so the total is under 1%
of request time.

## Not in the catalog (yet)

Other fast-path mechanisms still sit outside it:

- `pure/snapshot_spec.go`: specialized bodies the compiler generates per
  method;
- `pure/ibis_hooks.go`: boot hooks and TTL caches an app installs;
- `ibis/codegen/callback_idioms.go`: build-time recognizers for controller
  callbacks.

They have their own guards. Moving them into the catalog is worth doing
when one of them needs the stats.
