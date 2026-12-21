// Package snapshot defines the boot-time Rails semantic snapshot JSON IR
// and provides the Ruby extractor script to capture it from a booted Rails app.
package snapshot

import (
	"encoding/json"
	"os"
	"strings"
)

// SchemaVersion is the current Snapshot JSON IR version supported by Ibis.
const SchemaVersion = 1

// Snapshot is the root JSON IR captured from a booted Rails application.
type Snapshot struct {
	Version                 int                                       `json:"version"`
	App                     AppConfig                                 `json:"app"`
	Security                SecurityConfig                            `json:"security"`
	Models                  []Model                                   `json:"models"`
	SkippedModels           []SkippedModel                            `json:"skipped_models,omitempty"`
	Routes                  []Route                                   `json:"routes"`
	CurrentContexts         []CurrentContext                          `json:"current_contexts,omitempty"`
	Controllers             []Controller                              `json:"controllers,omitempty"`
	Middleware              []string                                  `json:"middleware,omitempty"`
	MiddlewareProbes        map[string]MiddlewareProbe                `json:"middleware_probes,omitempty"`
	MiddlewareIgnore        []string                                  `json:"middleware_ignore,omitempty"`
	FallbackPrefixes        []string                                  `json:"fallback_prefixes,omitempty"`
	CacheRoutes             []string                                  `json:"cache_routes,omitempty"`
	I18n                    I18nMap                                   `json:"i18n"`
	Views                   []View                                    `json:"views"`
	Assets                  AssetTags                                 `json:"assets"`
	Queries                 map[string]CapturedQuery                  `json:"queries,omitempty"`
	QueryCaptureAttempted   bool                                      `json:"query_capture_attempted,omitempty"`
	QueryCaptureError       string                                    `json:"query_capture_error,omitempty"`
	Helpers                 map[string]CapturedHelper                 `json:"helpers,omitempty"`
	TranslationCaptureError string                                    `json:"translation_capture_error,omitempty"`
	ResolvedTranslations    map[string]map[string]CapturedTranslation `json:"resolved_translations,omitempty"`
	HelperCaptureAttempted  bool                                      `json:"helper_capture_attempted,omitempty"`
	HelperCaptureError      string                                    `json:"helper_capture_error,omitempty"`
}

// MiddlewareProbe records the build-time pass-through probe outcome for a
// non-standard Rack middleware in Rails.application.middleware.
type MiddlewareProbe struct {
	PassThrough    bool   `json:"pass_through,omitempty"`
	ExcludePrefix  string `json:"exclude_prefix,omitempty"`
	MutatesHeaders bool   `json:"mutates_headers,omitempty"`
	Error          string `json:"error,omitempty"`
}

// AppConfig holds application-level defaults and branding metadata.
type AppConfig struct {
	Name                   string   `json:"name"`
	ModuleName             string   `json:"module_name"`
	JSONEscapeJSSeparators bool     `json:"json_escape_js_separators,omitempty"`
	NativeIntegerEquality  bool     `json:"native_integer_equality,omitempty"`
	NativePathParams       bool     `json:"native_path_params,omitempty"`
	NativeStringDowncase   bool     `json:"native_string_downcase,omitempty"`
	NativeStringHelpers    bool     `json:"native_string_helpers,omitempty"`
	NativeQueryPresence    bool     `json:"native_query_presence,omitempty"`
	NativeQueryParams      bool     `json:"native_query_params,omitempty"`
	NativeJSON             bool     `json:"native_json,omitempty"`
	NativeLocale           bool     `json:"native_locale,omitempty"`
	AvailableLocales       []string `json:"available_locales,omitempty"`
	NativeRequestHost      bool     `json:"native_request_host,omitempty"`
	NativeI18n             bool     `json:"native_i18n,omitempty"`
	DefaultLocale          string   `json:"default_locale"`
	TimeZone               string   `json:"time_zone"`
	RailsVersion           string   `json:"rails_version,omitempty"`
	Environment            string   `json:"environment,omitempty"`
	BrandName              string   `json:"brand_name"`
	BrandLogoSVG           string   `json:"brand_logo_svg"`
	BrandThemeDay          string   `json:"brand_theme_day"`
	BrandThemeNight        string   `json:"brand_theme_night"`
	BrandSupportEmail      string   `json:"brand_support_email"`
	BrandRoadmapURL        string   `json:"brand_roadmap_url"`
	PaddleEnabled          bool     `json:"paddle_enabled"`
}

// SecurityConfig holds HTTP host allowlist and cookie/CSRF settings.
// Raw secret_key_base is intentionally omitted; it is read from the environment at runtime.
type SecurityConfig struct {
	AllowedHosts          []string `json:"allowed_hosts"`
	AllowedHostPatterns   []string `json:"allowed_host_patterns,omitempty"`
	AllowedHostCIDRs      []string `json:"allowed_host_cidrs,omitempty"`
	SessionCookieName     string   `json:"session_cookie_name"`
	SignedCookieDigest    string   `json:"signed_cookie_digest,omitempty"`
	NativeSignedCookies   bool     `json:"native_signed_cookies,omitempty"`
	SignedCookieSalt      string   `json:"signed_cookie_salt"`
	EncryptedCookieSalt   string   `json:"encrypted_cookie_salt"`
	KeyIterations         int      `json:"key_iterations"`
	CSRFMetaName          string   `json:"csrf_meta_name"`
	DefaultSecurityHeader bool     `json:"default_security_headers"`
	NativeSession         bool     `json:"native_session,omitempty"`
	TurboDefaultSigner    bool     `json:"turbo_default_signer,omitempty"`
	HostPatterns          bool     `json:"host_patterns,omitempty"`
	CSPHeaderName         string   `json:"csp_header_name,omitempty"`
	CSPHeaderValue        string   `json:"csp_header_value,omitempty"`
	CSPNonce              bool     `json:"csp_nonce,omitempty"`
	CSPDynamic            bool     `json:"csp_dynamic,omitempty"`
}

// Model describes an ActiveRecord::Base subclass and its database schema.
type Model struct {
	Name                  string        `json:"name"`
	TableName             string        `json:"table_name"`
	Adapter               string        `json:"adapter,omitempty"`
	PrimaryKey            string        `json:"primary_key"`
	NativeForm            bool          `json:"native_form,omitempty"`
	NativeNew             bool          `json:"native_new,omitempty"`
	NativeRelationMethods []string      `json:"native_relation_methods,omitempty"`
	NativeScopes          []Method      `json:"native_scopes,omitempty"`
	HumanName             string        `json:"human_name,omitempty"`
	NativeTry             bool          `json:"native_try,omitempty"`
	NativePresent         bool          `json:"native_present,omitempty"`
	NativeExists          bool          `json:"native_exists,omitempty"`
	NativeLookup          bool          `json:"native_lookup,omitempty"`
	NativeFindBy          bool          `json:"native_find_by,omitempty"`
	NativeScopedRead      bool          `json:"native_scoped_read,omitempty"`
	DefaultScopes         []Method      `json:"default_scopes,omitempty"`
	NativeRead            bool          `json:"native_read,omitempty"`
	NativeReadIssues      []string      `json:"native_read_issues,omitempty"`
	NativeWrite           bool          `json:"native_write,omitempty"`
	PartialPath           string        `json:"partial_path,omitempty"`
	RouteKey              string        `json:"route_key,omitempty"`
	SingularKey           string        `json:"singular_key,omitempty"`
	Columns               []Column      `json:"columns"`
	Associations          []Association `json:"associations,omitempty"`
	Validations           []Validation  `json:"validations,omitempty"`
}

// Validation describes a standard ActiveModel attribute validator on a Model.
type Validation struct {
	Column string   `json:"column"`
	Kind   string   `json:"kind"` // "presence", "length", "inclusion"
	Min    int      `json:"min,omitempty"`
	Max    int      `json:"max,omitempty"`
	In     []string `json:"in,omitempty"`
}

// SkippedModel records a model whose schema could not be inspected in the
// build environment. Such a model requires fallback until its schema is known.
type SkippedModel struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Column describes a single database column on a Model.
type Column struct {
	Name             string `json:"name"`
	SQLType          string `json:"sql_type"`
	Type             string `json:"type"`
	ValueType        string `json:"value_type,omitempty"`
	NativeNullFilter bool   `json:"native_null_filter,omitempty"`
	Nullable         bool   `json:"nullable"`
	Default          string `json:"default,omitempty"`
	HasDefault       bool   `json:"has_default,omitempty"`
}

// Association describes a Rails ActiveRecord association.
type Association struct {
	NativeCollection bool     `json:"native_collection,omitempty"`
	NativeJoin       bool     `json:"native_join,omitempty"`
	NativeSource     bool     `json:"native_source,omitempty"`
	JoinModels       []string `json:"join_models,omitempty"`
	Macro            string   `json:"macro"`
	Name             string   `json:"name"`
	ClassName        string   `json:"class_name"`
	ForeignKey       string   `json:"foreign_key,omitempty"`
	Polymorphic      bool     `json:"polymorphic,omitempty"`
	Scoped           bool     `json:"scoped,omitempty"`
}

// Route describes an ActionDispatch::Journey route entry.
type Route struct {
	Name              string            `json:"name,omitempty"`
	Verb              string            `json:"verb"`
	Pattern           string            `json:"pattern"`
	Controller        string            `json:"controller"`
	Action            string            `json:"action"`
	RequiredParts     []string          `json:"required_parts,omitempty"`
	Defaults          map[string]string `json:"defaults,omitempty"`
	Requirements      map[string]string `json:"requirements,omitempty"`
	Constraints       map[string]string `json:"constraints,omitempty"`
	DynamicConstraint bool              `json:"dynamic_constraint,omitempty"`
	Endpoint          string            `json:"endpoint,omitempty"`
	RedirectStatus    int               `json:"redirect_status,omitempty"`
	RedirectTarget    string            `json:"redirect_target,omitempty"`
}

// Controller records the actual controller and callback chain Rails initialized.
type Controller struct {
	Name                    string          `json:"name"`
	Path                    string          `json:"path,omitempty"`
	Layout                  string          `json:"layout,omitempty"`
	DefaultLayout           string          `json:"default_layout,omitempty"`
	LayoutMethod            string          `json:"layout_method,omitempty"`
	LayoutProc              *Method         `json:"layout_proc,omitempty"`
	NativeView              bool            `json:"native_view,omitempty"`
	CustomDefaultURLOptions bool            `json:"custom_default_url_options,omitempty"`
	NativeBrowserRequest    bool            `json:"native_browser_request,omitempty"`
	NativeCookieAccess      bool            `json:"native_cookie_access,omitempty"`
	Methods                 []Method        `json:"methods,omitempty"`
	NativeSessionAccess     bool            `json:"native_session_access,omitempty"`
	Actions                 []Method        `json:"actions"`
	Callbacks               []Callback      `json:"callbacks,omitempty"`
	NativeHTMLHelpers       map[string]bool `json:"native_html_helpers,omitempty"`
	Helpers                 []Method        `json:"helpers,omitempty"`
}

// CurrentContext records framework-generated accessors and verified delegates.
type CurrentContext struct {
	Name      string   `json:"name"`
	Attribute string   `json:"attribute"`
	Delegates []string `json:"delegates,omitempty"`
}

// Method links a resolved Ruby method to its original source and, when
// captured under Pure, its executable RITE image. A closure may require
// runtime state that cannot be reconstructed from the image alone.
type Method struct {
	Name              string `json:"name"`
	Owner             string `json:"owner,omitempty"`
	Source            string `json:"source,omitempty"`
	Line              int    `json:"line,omitempty"`
	RITE              string `json:"rite_base64,omitempty"`
	Closure           bool   `json:"closure,omitempty"`
	TopLevelConstants bool   `json:"top_level_constants,omitempty"`
}

type CanCanSpec struct {
	Method    string `json:"method"`
	Resource  string `json:"resource"`
	ClassName string `json:"class_name,omitempty"`
}

type Callback struct {
	Kind               string      `json:"kind"`
	Filter             string      `json:"filter,omitempty"`
	Conditional        bool        `json:"conditional,omitempty"`
	DynamicCondition   bool        `json:"dynamic_condition,omitempty"`
	LeadingOnly        []string    `json:"leading_only,omitempty"`
	LeadingExcept      []string    `json:"leading_except,omitempty"`
	ResolvedConditions bool        `json:"resolved_conditions,omitempty"`
	IfMethods          []string    `json:"if_methods,omitempty"`
	UnlessMethods      []string    `json:"unless_methods,omitempty"`
	IfProcs            []Method    `json:"if_procs,omitempty"`
	UnlessProcs        []Method    `json:"unless_procs,omitempty"`
	Only               []string    `json:"only,omitempty"`
	Except             []string    `json:"except,omitempty"`
	Source             string      `json:"source,omitempty"`
	BrowserPolicy      string      `json:"browser_policy,omitempty"`
	CanCan             *CanCanSpec `json:"cancan,omitempty"`
	Method             *Method     `json:"method,omitempty"`
}

// I18nMap maps locale -> dotted translation key -> translation template string.
type I18nMap map[string]map[string]string

// View describes a single ERB template or partial under app/views.
type View struct {
	Path     string   `json:"path"`
	Source   string   `json:"source"`
	Partials []string `json:"partials,omitempty"`
}

// AssetTags holds pre-rendered static asset tags from the booted Rails view context.
type AssetTags struct {
	StaticHelpers      map[string]string `json:"static_helpers,omitempty"`
	ViteClientTag      string            `json:"vite_client_tag"`
	ViteStylesheetTag  string            `json:"vite_stylesheet_tag"`
	ViteJavascriptTag  string            `json:"vite_javascript_tag"`
	MissingAvatarAsset string            `json:"missing_avatar_asset"`
}

// GoType maps a Rails/PostgreSQL column type and nullability to an idiomatic Go type.
func GoType(colType string, nullable bool) string {
	t := strings.ToLower(strings.TrimSpace(colType))
	switch t {
	case "integer", "bigint", "int", "int4", "int8":
		if nullable {
			return "sql.NullInt64"
		}
		return "int64"
	case "float", "decimal", "numeric", "real", "double precision":
		if nullable {
			return "sql.NullFloat64"
		}
		return "float64"
	case "boolean", "bool":
		if nullable {
			return "sql.NullBool"
		}
		return "bool"
	case "datetime", "timestamp", "timestamptz", "date", "time":
		if nullable {
			return "sql.NullTime"
		}
		return "time.Time"
	default:
		if nullable {
			return "sql.NullString"
		}
		return "string"
	}
}

// ReadFile reads and unmarshals a Snapshot JSON file.
func ReadFile(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// WriteFile marshals a Snapshot to indented JSON and writes it to path.
func WriteFile(path string, s *Snapshot) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
