// Package railsparts names pure's Go shortcuts for Rails methods and the
// differences between releases that they handle. The build decides which fit
// an application's gems (ibis/railscheck); the generated program tells the
// runtime (oruby.SetRailsParts).
package railsparts

// Variant is a known difference between releases, chosen once at boot.
type Variant uint32

const (
	// I18nThreadVariable: I18n.config is a thread variable (i18n 1.14.8).
	I18nThreadVariable Variant = 1 << iota
	// I18nThreadLocal: I18n.config is in Thread.current[] (i18n before 1.14.8).
	I18nThreadLocal
	// I18nFallbacksLocal: I18n.fallbacks is in Thread.current[] (i18n before 1.15).
	I18nFallbacksLocal
	// AssociationRoutes: associations find their records by an
	// AssociationRoute, and types can bring their own comparison (Rails 8.2).
	AssociationRoutes
	// TypesAtOnce: cast_result asks for all unknown types in one query
	// (Rails 8.2).
	TypesAtOnce
	// SlotRows: a record keeps its row by position, not by name (Rails 8.2).
	SlotRows
)

// The parts.
const (
	Arel         = "arel"          // SQL for SELECT queries (pure/arel_fast.go)
	Routes       = "routes"        // paths of named routes (url_fast.go)
	Relations    = "relations"     // merge, where, association loads (relation_fast.go)
	Results      = "results"       // cast_result of PostgreSQL (result_fast.go)
	Repeats      = "repeats"       // pluck answered by the query cache (pluck_fast.go)
	Records      = "records"       // loaded associations and attributes (record_fast.go)
	Assets       = "assets"        // asset tags and paths, remembered (asset_fast.go)
	Propshaft    = "propshaft"     // with Propshaft's paths
	Importmap    = "importmap"     // importmap tags, remembered
	Cookies      = "cookies"       // signed and encrypted cookies (cookie_fast.go)
	CookieHeader = "cookie_header" // Rack::Utils.parse_cookies_header
	I18n         = "i18n"          // I18n.t (i18n_fast.go)
	ViewI18n     = "view_i18n"     // t in views
)
