package snapshot

import _ "embed"

// ExtractScript contains the Ruby script that extracts a Snapshot JSON IR
// from a booted Rails application (via `rails runner` or `oruby`).
//
//go:embed extract_rails.rb
var ExtractScript string

// CompileQueryScript compiles the native query specifications in the live
// build-time Rails process.
//
//go:embed compile_queries.rb
var CompileQueryScript string

// CompileHelperScript captures the HTML composition of verified helper calls
// in the initialized Rails view context.
//
//go:embed compile_helpers.rb
var CompileHelperScript string

// CompileTranslationScript resolves requested literal translations in the
// initialized I18n backend for each admitted locale.
//
//go:embed compile_translations.rb
var CompileTranslationScript string

// CensusScript collects the bytecode and captured state the static census
// (ibis/census) classifies: app methods, compiled templates, scope bodies,
// route helpers, models and instrumentation listeners.
//
//go:embed census.rb
var CensusScript string

// TemplateLocalsScript defines IbisLocalsExtractor, which finds the local
// names each partial is rendered with (orubyc boot evals compile a partial
// once per set).
//
//go:embed template_locals.rb
var TemplateLocalsScript string
