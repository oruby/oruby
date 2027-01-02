# Plan: page rendering in Go

Status: steps 1 and 2 and the asset part of step 5 are built (see
[Done](#done)). Measured on Campfire (Rails 8.2.0.alpha, SQLite, signed in, one
worker, page cache off), January 2027. Ducien has not been measured.

## Where a page's time goes

Self-time by the code that owns it, from a Ruby sampling profile
(`-tags pure_rbprof`), scaled to the unprofiled time per request. The Go
methods a Ruby method calls count as that method's.

| ms per request | room | messages | sidebar | profile |
|---|---|---|---|---|
| total | 14.9 | 11.0 | 4.1 | 4.2 |
| ActiveRecord | 8.3 | 6.7 | 2.0 | 1.6 |
| making HTML: templates, view helpers, Action View, URLs | 2.0 | 0.7 | 0.9 | 1.4 |
| cache keys, JSON, other ActiveSupport | 2.6 | 2.0 | 0.7 | 0.6 |
| rich text, Nokogiri, other gems | 1.5 | 1.2 | 0.2 | 0.2 |

Most of it runs while a view renders, because views load records and ask for
their associations. Making the HTML itself is 6-15% of the message pages and
23-33% of the others. Campfire's messages come from the fragment cache: the
time goes into the cache key of each, made from its records.

ActiveRecord's part:

| ms per request | room | messages | sidebar | profile |
|---|---|---|---|---|
| association access (`message.creator`) | 1.7 | 1.5 | 0.2 | 0.3 |
| reading and casting attributes | 1.6 | 1.3 | 0.2 | 0.3 |
| preloading associations | 1.4 | 1.3 | - | - |
| running the SQL | 1.0 | 0.7 | 0.4 | 0.3 |
| building queries | 1.0 | 0.6 | 0.5 | 0.4 |
| rows to objects | 0.6 | 0.5 | 0.3 | 0.2 |
| other | 1.1 | 0.9 | 0.3 | 0.2 |

## Why ActiveRecord is slow here

The figures above are of a build with `--aot-scope=app`, the default of the
`ibis` target: Rails and all gems run as bytecode, and compiled Ruby is 1-2% of
the CPU time. It is not crossings between engines: entering the interpreter is
1.5-1.9% (2.6-3.1% with Rails compiled), and this runtime has no C.

It is the number of calls. The messages page makes 119,000 Ruby and 155,000
builtin calls, 83,000 of the Ruby ones in ActiveRecord and ActiveModel. One
`message.creator` of a loaded association is 21 Ruby methods. About a third of
the CPU time is calling methods, whether compiled or not.

Compiling the Rails gems is not the plan: gems stay bytecode, and whole chains
of calls are replaced by Go.

## What does not work

- **Whole views as Go functions, first.** Template code itself is 0.1-0.6 ms.
  `ibis_templates` compiled the templates and gained nothing, twice: a Go
  template still calls Ruby helpers, which call Ruby records.
- **Keeping rendered HTML.** That is a response cache, which the app decides.

So the order is from the inside out: records, then helpers, then templates,
which can be Go without crossings once what they call is Go.

## Steps

Each is a set of entries of the idiom catalog ([ibis_idioms.md](ibis_idioms.md)):
Ruby does what an entry does not know, the Rails methods are fingerprinted,
and results are compared with the real gems for Rails 8.1 and 8.2.

1. (built) **Loaded associations.** `record.creator`, `association(:creator)`,
   `loaded?`, `_reflect_on_association` for a target that is loaded and not
   stale.
2. (built) **Attributes.** Readers, `attributes`, `slice`, and casts of integers,
   strings, booleans and times. Rails 8.1 and 8.2 keep rows differently, so
   each needs its own variant.
3. **Preloading.** Grouping the owners by key and setting the targets, for
   associations with one key and no scope. Queries stay Rails'.
4. **Cache keys.** `expanded_key`, `combined_fragment_cache_key` and
   `ActiveSupport::JSON.encode` of plain values.
5. (asset tags built) **Helpers.** `asset_path` and the stylesheet, preload and import map tags,
   `image_tag`, `link_to` with a path, `tag.div`, `capture`, `dom_id`, and
   `InheritableOptions.new`, which runs on every page.
6. **Templates.** Only now measure `ibis_templates` again, with calls from a
   template straight to the Go side of steps 1 and 5.

If a step halves its part (an assumption, to be tested):

| saved | room | messages | sidebar | profile |
|---|---|---|---|---|
| steps 1-3 | 16% | 19% | 5% | 7% |
| step 5 | 7% | 3% | 11% | 17% |

## Gate for each step

1. Ceiling first: fake the effect in Ruby or Go (keep the answers, skip the
   work) and measure. Below 3% on both Campfire and Ducien: not built.
2. After building: time per request on both apps, interleaved with the build
   before it, and the share of calls Go answers (`ORUBY_IDIOM_STATS`).
3. `go test -tags gc_verify ./pure`, and a server with that tag over all pages.

## Done

Milliseconds per request, medians of 4 interleaved runs (January 2, 2027):

| | before | now | MRI | MRI YJIT |
|---|---|---|---|---|
| messages | 11.9 | 10.9 | 11.3 | 5.8 |
| room | 16.0 | 13.8 | 14.9 | 9.5 |
| sidebar | 4.4 | 3.6 | 3.7 | 1.9 |
| profile | 4.4 | 3.4 | 4.3 | 2.1 |

Part of it is not a shortcut: `instance_exec` gave its object a singleton class
on every call, so each request's controller, view and many records had a class
no call site had seen. It now does so only for blocks that can define a method
(`RProc.noDefs`), as MRI.
