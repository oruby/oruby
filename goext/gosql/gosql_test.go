package gosql

import (
	"errors"
	"testing"

	"github.com/oruby/oruby/goext/internal/gemtest"
)

type testDialect struct{}

func (testDialect) Name() string      { return "testdrv" }
func (testDialect) SQLDriver() string { return "testdrv" }
func (testDialect) BuildDSN(cfg map[string]any) (string, error) {
	if s, ok := cfg["dsn"].(string); ok {
		return s, nil
	}
	return "test://default", nil
}
func (testDialect) EscapeString(s string) string       { return s + "!" }
func (testDialect) QuoteColumnName(name string) string { return "[" + name + "]" }
func (testDialect) ErrorCode(err error) (int, string, bool) {
	if err.Error() == "boom" {
		return 42, "XX000", true
	}
	return 0, "", false
}

func TestDialectRegistryAndDefault(t *testing.T) {
	RegisterDialect(testDialect{}, "testalias")

	d, ok := LookupDialect("TESTDRV")
	if !ok || d.Name() != "testdrv" {
		t.Fatalf("expected testdrv dialect, got %v, %v", d, ok)
	}
	d2, ok := LookupDialect("testalias")
	if !ok || d2.Name() != "testdrv" {
		t.Fatalf("expected alias lookup to resolve testdrv, got %v, %v", d2, ok)
	}
	if n, s, ok := d.ErrorCode(errors.New("boom")); !ok || n != 42 || s != "XX000" {
		t.Fatalf("unexpected ErrorCode: %d, %q, %v", n, s, ok)
	}

	def := resolveDialect("unknown_driver")
	if got := def.EscapeString("O'Reilly"); got != "O''Reilly" {
		t.Fatalf("default EscapeString = %q, want %q", got, "O''Reilly")
	}
	if got := def.QuoteColumnName(`a"b`); got != `"a""b"` {
		t.Fatalf("default QuoteColumnName = %q, want %q", got, `"a""b"`)
	}
	if _, err := def.BuildDSN(map[string]any{}); err == nil {
		t.Fatalf("expected error from default BuildDSN with empty cfg")
	}
	if got, err := def.BuildDSN(map[string]any{"dsn": "mem://"}); err != nil || got != "mem://" {
		t.Fatalf("default BuildDSN = %q, %v", got, err)
	}
}

func TestGoSQLRuby(t *testing.T) {
	gemtest.Run(t, `
		require "gosql"
		raise "bad version: #{GoSQL::VERSION}" unless GoSQL::VERSION == "0.1.0"
		raise "drivers must be an Array" unless GoSQL.drivers.is_a?(Array)
		raise "escape failed" unless GoSQL.escape("unknown", "it's") == "it''s"
		raise "quote failed" unless GoSQL.quote_column_name("unknown", 'a"b') == '"a""b"'
	`)
}
