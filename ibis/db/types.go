package db

import (
	"database/sql"
	"time"
)

type (
	NullString  = sql.NullString
	NullInt64   = sql.NullInt64
	NullFloat64 = sql.NullFloat64
	NullBool    = sql.NullBool
	NullTime    = sql.NullTime
)

// StringOr returns s.String if valid, otherwise fallback.
func StringOr(s sql.NullString, fallback string) string {
	if s.Valid {
		return s.String
	}
	return fallback
}

// Int64Or returns n.Int64 if valid, otherwise fallback.
func Int64Or(n sql.NullInt64, fallback int64) int64 {
	if n.Valid {
		return n.Int64
	}
	return fallback
}

// TimeOr returns t.Time if valid, otherwise zero time.
func TimeOr(t sql.NullTime) time.Time {
	if t.Valid {
		return t.Time
	}
	return time.Time{}
}
