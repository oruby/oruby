package snapshot

// HelperSpec describes one verified helper invocation in its actual
// controller view context. Arguments and options retain Ruby ordering.
// Slots are runtime strings; constants and nil are evaluated at build time.
type HelperSpec struct {
	Key        string         `json:"key"`
	Controller string         `json:"controller"`
	Name       string         `json:"name"`
	Body       string         `json:"body,omitempty"`
	Args       []HelperArg    `json:"args"`
	Options    []HelperOption `json:"options,omitempty"`
}

type HelperArg struct {
	Kind  string `json:"kind"` // string, symbol, nil, or slot
	Value string `json:"value,omitempty"`
	Slot  int    `json:"slot,omitempty"`
	Path  bool   `json:"path,omitempty"`
}

type HelperOption struct {
	Name string    `json:"name"`
	Arg  HelperArg `json:"arg"`
}

type CapturedHelper struct {
	Parts []HelperPart `json:"parts,omitempty"`
	Error string       `json:"error,omitempty"`
}

// A part is one literal HTML fragment or one Rails-escaped string slot.
type HelperPart struct {
	Text string `json:"text,omitempty"`
	Slot *int   `json:"slot,omitempty"`
}
