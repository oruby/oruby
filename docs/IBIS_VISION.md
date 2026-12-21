# Ibis: what it is (read this before any Ibis work)

This is the owner's definition of Ibis. It overrides any plan, brief or review
that drifts from it. Detailed design: [ibis_idiomatic_go.md](ibis_idiomatic_go.md).

## The job

Ibis is a **Rails app compiler**, not a Ruby compiler.

1. Compile the Rails application (app + gems) to ORuby bytecode.
2. Boot it and **capture the initialized state**: after initialization a Rails app
   is mostly static (routes, controllers, models, callbacks, views, config).
3. Using the bytecode and the captured state, **recognize common Rails idioms
   and Ruby slow paths and replace them with common Go idioms and faster native
   paths**.
4. **Fall back to Rails (bytecode Ruby) for everything else**: unrecognized code
   or code that cannot be optimized. The fallback is always correct, never
   removed.

## What gets optimized (examples)

- Go's concurrency model: no GVL across multiple workers.
- ERB templates, helpers and partials precompiled to native Go functions.
- Complex ActiveRecord queries and relations precompiled to native Go SQL that
  returns a value or values.
- Known Rails idioms pre-optimized: `Current` attributes, callbacks, auth idioms
  and their callbacks, and so on.

## Tools Ibis works with

- **Bytecode**, which the existing `pure` compiler can turn into native Go.
- **Captured state**, which gives possible run paths and possible types (to help
  code generation) and exposes slow paths.
- **A catalog of known Rails idioms** that can be pre-optimized, which other
  users can extend by sharing their findings.

## Scope rules

- **General, not app-specific.** Every optimization must work for any Rails app
  that uses the idiom. Ducien and the bench fixtures are test subjects, not
  targets. No rule may exist only to make one app's routes pass.
- **Optimize execution, not responses.** Ibis makes the app's code paths faster.
  Caching whole rendered responses the app did not declare cacheable is not an
  Ibis optimization. Implementing caching the app itself declares (e.g.
  `Cache-Control: public, max-age=N`, `expires_in`, fragment `cache` blocks)
  is a Rails idiom and fine. Cached responses are never counted or reported as
  "native".
- **Honest measurement.** Report compiled, cached and Ruby-fallback requests
  separately. Judge progress on realistic workloads (many users, writes, varied
  parameters, RSS), not on single-URL read loops or fixtures written alongside
  the compiler.

## How it is used

End users run Ibis as a Dockerfile build step. It optimizes their app and
produces a native binary that runs in a smaller image.
