package models

// WordLookupResult describes a dictionary/encyclopedia explanation for a selected word or phrase.
type WordLookupResult struct {
	Query       string `json:"query"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Extract     string `json:"extract"`
	Type        string `json:"type"` // "standard", "disambiguation", "not_found"
	URL         string `json:"url"`
	Source      string `json:"source"`
	CachedAt    string `json:"cachedAt"`
	FromCache   bool   `json:"fromCache"`
}
