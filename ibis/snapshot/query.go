package snapshot

import "encoding/json"

// QuerySpec describes a proven native projection before Rails compiles its
// relation. Input positions refer to typed request parameters; -1 is the
// route's primary key. Literal values come from controller bytecode.
type QuerySpec struct {
	Key          string             `json:"key"`
	Model        string             `json:"model"`
	Table        string             `json:"table"`
	PrimaryKey   string             `json:"primary_key"`
	Adapter      string             `json:"adapter"`
	Columns      []string           `json:"columns"`
	Associations []QueryAssociation `json:"associations,omitempty"`
	Filters      []QueryCondition   `json:"filters,omitempty"`
	Orders       []QueryOrder       `json:"orders,omitempty"`
	Limit        *QueryValue        `json:"limit,omitempty"`
	Offset       *QueryValue        `json:"offset,omitempty"`
	Steps        []QueryStep        `json:"steps,omitempty"`
}

// QueryStep preserves the order of a relation chain containing named scopes.
// Every scope and its typed arguments are verified from the captured bytecode.
type QueryStep struct {
	Name    string           `json:"name"`
	Filters []QueryCondition `json:"filters,omitempty"`
	Orders  []QueryOrder     `json:"orders,omitempty"`
	Value   *QueryValue      `json:"value,omitempty"`
	Scope   string           `json:"scope,omitempty"`
	Args    []QueryValue     `json:"args,omitempty"`
}

type QueryValue struct {
	Input   *int   `json:"input,omitempty"`
	Type    string `json:"type,omitempty"`
	Literal any    `json:"literal,omitempty"`
}

type QueryCondition struct {
	Column string     `json:"column"`
	Value  QueryValue `json:"value"`
}

type QueryOrder struct {
	Column     string `json:"column"`
	Descending bool   `json:"descending"`
}

type QueryAssociation struct {
	Macro      string   `json:"macro"`
	Table      string   `json:"table"`
	ForeignKey string   `json:"foreign_key"`
	PrimaryKey string   `json:"primary_key"`
	Columns    []string `json:"columns,omitempty"`
	CountOnly  bool     `json:"count_only,omitempty"`
}

// CapturedQuery contains the SQL produced by Rails' Arel visitor and the
// positional binding recipe. Build-time sentinel values are never retained.
type CapturedQuery struct {
	SQL   string         `json:"sql,omitempty"`
	Binds []CapturedBind `json:"binds,omitempty"`
	Error string         `json:"error,omitempty"`
}

type CapturedBind struct {
	Input *int            `json:"input,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}
