// Package models is the shape the importers (internal/converters) write a converted dashboard in: only what an import can
// set. HOPS's saved data has its own types (the store's).
package models

// Dashboard represents a converted dashboard
type Dashboard struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Tabs  []Tab  `json:"tabs"`
	Order int    `json:"order"`
}

// Tab represents a tab within a dashboard
type Tab struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Groups []Group `json:"groups"`
	Order  int     `json:"order"`
}

// Group represents a folder of tiles
type Group struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Icon      string  `json:"icon,omitempty"`
	IconURL   string  `json:"iconUrl,omitempty"`
	Collapsed bool    `json:"collapsed"`
	Color     string  `json:"color,omitempty"`
	Entries   []Entry `json:"entries"`
	Order     int     `json:"order"`
}

// Entry represents a tile. An importer makes two kinds: a link (Type absent) and
// a "note" (its name and description, no URL).
type Entry struct {
	ID          string       `json:"id"`
	Type        string       `json:"type,omitempty"` // absent for a link, or "note"
	Name        string       `json:"name"`
	URL         string       `json:"url"`
	Icon        string       `json:"icon"`
	IconURL     string       `json:"iconUrl,omitempty"`
	Description string       `json:"description,omitempty"`
	OpenMode    string       `json:"openMode"` // iframe, newtab, sametab, modal
	StatusCheck *StatusCheck `json:"statusCheck,omitempty"`
	Size        string       `json:"size"` // one of configdoc.ItemSizes
	Color       string       `json:"color,omitempty"`
	Order       int          `json:"order"`
}

// StatusCheck configuration. Enabled true is On; false is Off.
type StatusCheck struct {
	Enabled *bool `json:"enabled"`
}
