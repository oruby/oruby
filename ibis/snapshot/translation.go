package snapshot

// TranslationSpec identifies a literal translation in a configured locale.
type TranslationSpec struct {
	Locale string `json:"locale"`
	Key    string `json:"key"`
}

type CapturedTranslation struct {
	Value string `json:"value"`
	Error string `json:"error,omitempty"`
}
