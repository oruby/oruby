// Package snapshot defines the boot-time Rails semantic snapshot JSON IR
// and provides the Ruby extractor script to capture it from a booted Rails app.
package snapshot

import (
	"encoding/json"
	"os"
	"strings"
)

// Snapshot is the root JSON IR captured from a booted Rails application.
type Snapshot struct {
	Version  int            `json:"version"`
	App      AppConfig      `json:"app"`
	Security SecurityConfig `json:"security"`
	Models   []Model        `json:"models"`
	Routes   []Route        `json:"routes"`
	I18n     I18nMap        `json:"i18n"`
	Views    []View         `json:"views"`
	Assets   AssetTags      `json:"assets"`
}

// AppConfig holds application-level defaults and branding metadata.
type AppConfig struct {
	Name              string `json:"name"`
	ModuleName        string `json:"module_name"`
	DefaultLocale     string `json:"default_locale"`
	TimeZone          string `json:"time_zone"`
	BrandName         string `json:"brand_name"`
	BrandLogoSVG      string `json:"brand_logo_svg"`
	BrandThemeDay     string `json:"brand_theme_day"`
	BrandThemeNight   string `json:"brand_theme_night"`
	BrandSupportEmail string `json:"brand_support_email"`
	BrandRoadmapURL   string `json:"brand_roadmap_url"`
	PaddleEnabled     bool   `json:"paddle_enabled"`
}

// SecurityConfig holds HTTP host allowlist and cookie/CSRF settings.
// Raw secret_key_base is intentionally omitted; it is read from the environment at runtime.
type SecurityConfig struct {
	AllowedHosts          []string `json:"allowed_hosts"`
	SessionCookieName     string   `json:"session_cookie_name"`
	SignedCookieSalt      string   `json:"signed_cookie_salt"`
	EncryptedCookieSalt   string   `json:"encrypted_cookie_salt"`
	KeyIterations         int      `json:"key_iterations"`
	CSRFMetaName          string   `json:"csrf_meta_name"`
	DefaultSecurityHeader bool     `json:"default_security_headers"`
}

// Model describes an ActiveRecord::Base subclass and its database schema.
type Model struct {
	Name         string        `json:"name"`
	TableName    string        `json:"table_name"`
	PrimaryKey   string        `json:"primary_key"`
	Columns      []Column      `json:"columns"`
	Associations []Association `json:"associations,omitempty"`
}

// Column describes a single database column on a Model.
type Column struct {
	Name     string `json:"name"`
	SQLType  string `json:"sql_type"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Default  string `json:"default,omitempty"`
}

// Association describes a Rails ActiveRecord association.
type Association struct {
	Macro       string `json:"macro"`
	Name        string `json:"name"`
	ClassName   string `json:"class_name"`
	ForeignKey  string `json:"foreign_key,omitempty"`
	Polymorphic bool   `json:"polymorphic,omitempty"`
}

// Route describes an ActionDispatch::Journey route entry.
type Route struct {
	Name          string            `json:"name,omitempty"`
	Verb          string            `json:"verb"`
	Pattern       string            `json:"pattern"`
	Controller    string            `json:"controller"`
	Action        string            `json:"action"`
	RequiredParts []string          `json:"required_parts,omitempty"`
	Defaults      map[string]string `json:"defaults,omitempty"`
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
	ViteClientTag      string `json:"vite_client_tag"`
	ViteStylesheetTag  string `json:"vite_stylesheet_tag"`
	ViteJavascriptTag  string `json:"vite_javascript_tag"`
	MissingAvatarAsset string `json:"missing_avatar_asset"`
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
