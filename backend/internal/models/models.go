package models

// Dashboard represents a complete dashboard configuration
type Dashboard struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Path       string          `json:"path"`
	Background *Background     `json:"background,omitempty"`
	Header     *HeaderConfig   `json:"header,omitempty"`
	Theme      *DashboardTheme `json:"theme,omitempty"`
	Tabs       []Tab           `json:"tabs"`
	Order      int             `json:"order"`
	// AdminOnly: the dashboard is for a signed-in admin only. Viewers are never sent it,
	// its tiles, name, id or path (api/admin_only.go). Absent (every older dashboard) is off.
	AdminOnly bool `json:"adminOnly,omitempty"`
}

// HeaderConfig controls the dashboard header display
type HeaderConfig struct {
	LeftText    string `json:"leftText,omitempty"`
	CenterTitle string `json:"centerTitle,omitempty"`
	ShowLeft    bool   `json:"showLeft,omitempty"`
	ShowCenter  bool   `json:"showCenter,omitempty"`
}

// DashboardTheme holds dashboard-level colour/opacity overrides
type DashboardTheme struct {
	Color   string  `json:"color,omitempty"`
	Opacity float64 `json:"opacity,omitempty"`
}

// Tab represents a tab within a dashboard
type Tab struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Icon       string      `json:"icon,omitempty"`
	IconURL    string      `json:"iconUrl,omitempty"`
	Background *Background `json:"background,omitempty"`
	Color      string      `json:"color,omitempty"`
	Opacity    float64     `json:"opacity,omitempty"`
	TextColor  string      `json:"textColor,omitempty"`
	Groups     []Group     `json:"groups"`
	Order      int         `json:"order"`
}

// Group represents a collapsible group of entries
type Group struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Icon         string  `json:"icon,omitempty"`
	IconURL      string  `json:"iconUrl,omitempty"`
	Collapsed    bool    `json:"collapsed"`
	Color        string  `json:"color,omitempty"`
	Opacity      float64 `json:"opacity,omitempty"`
	TextColor    string  `json:"textColor,omitempty"`
	DisplayStyle string  `json:"displayStyle,omitempty"`
	Width        string  `json:"width,omitempty"` // "full" (default), "half", "third"
	Entries      []Entry `json:"entries"`
	Order        int     `json:"order"`
}

// Entry represents a tile on a dashboard. Three kinds:
//   - "link" (the default; URL-opening tile — the historical behaviour)
//   - "note" (text-only tile — name + description, no URL, no status check)
//   - "sshScript" (runs a named script through the HOPS helper on the tile's computer; the stored
//     fields computer, action, showOutput, whenClicked, stopAfterMinutes and signedInOnly live in
//     the dashboard document and are never status-checked)
//
// Type is omitempty so configs from older HOPS releases continue to parse:
// missing Type is treated as "link" by every consumer.
type Entry struct {
	ID          string       `json:"id"`
	Type        string       `json:"type,omitempty"` // "link" (default), "note" or "sshScript"
	Name        string       `json:"name"`
	URL         string       `json:"url"`
	Icon        string       `json:"icon"`
	IconURL     string       `json:"iconUrl,omitempty"`
	Description string       `json:"description,omitempty"`
	OpenMode    string       `json:"openMode"` // iframe, newtab, sametab, modal
	StatusCheck *StatusCheck `json:"statusCheck,omitempty"`
	Size        string       `json:"size"` // small, medium, large
	Color       string       `json:"color,omitempty"`
	Opacity     float64      `json:"opacity,omitempty"`
	ShowStatus  bool         `json:"showStatus,omitempty"`
	Order       int          `json:"order"`
}

// Background configuration
type Background struct {
	Type               string   `json:"type"` // image, slideshow, color
	Value              string   `json:"value,omitempty"`
	Images             []string `json:"images,omitempty"`
	Interval           int      `json:"interval,omitempty"`           // seconds for slideshow
	Fit                string   `json:"fit,omitempty"`                // cover, contain, fill
	Transition         string   `json:"transition,omitempty"`         // crossfade, slide, zoom, etc.
	TransitionDuration float64  `json:"transitionDuration,omitempty"` // seconds (0.5 to 5)
	OverlayOpacity     *float64 `json:"overlayOpacity,omitempty"`     // 0-1, darkness of content overlay
	OverlayBlur        *float64 `json:"overlayBlur,omitempty"`        // 0-20, blur in px
}

// StatusCheck configuration. Enabled true is On; false or nil is Off. It is
// always written, so a zero StatusCheck is {"enabled": null} (Off).
type StatusCheck struct {
	Type     string `json:"type,omitempty"` // http
	Enabled  *bool  `json:"enabled"`
	Interval int    `json:"interval,omitempty"` // seconds
}
