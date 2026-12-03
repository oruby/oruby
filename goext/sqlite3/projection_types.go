package sqlite3

import (
	"fmt"
	"strconv"
)

// ProjectionInteger scans SQLite INTEGER values without coercion.
type ProjectionInteger struct {
	Nullable bool
	value    int64
	valid    bool
}

func (p *ProjectionInteger) Scan(value any) error {
	p.value, p.valid = value.(int64)
	if !p.valid && (value != nil || !p.Nullable) {
		return fmt.Errorf("expected SQLite INTEGER, got %T", value)
	}
	return nil
}

func (p ProjectionInteger) AppendJSON(dst []byte) []byte {
	if !p.valid {
		return append(dst, "null"...)
	}
	return strconv.AppendInt(dst, p.value, 10)
}

// ProjectionText scans SQLite TEXT values without coercion.
type ProjectionText struct {
	Nullable bool
	value    string
	valid    bool
}

func (p *ProjectionText) Scan(value any) error {
	p.value, p.valid = value.(string)
	if !p.valid && (value != nil || !p.Nullable) {
		return fmt.Errorf("expected SQLite TEXT, got %T", value)
	}
	return nil
}

func (p ProjectionText) AppendJSON(dst []byte) []byte {
	if !p.valid {
		return append(dst, "null"...)
	}
	return AppendProjectionString(dst, p.value)
}
