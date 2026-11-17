package discovery

// Category catalogue. Each detected service is tagged with one category
// slug; the scan results show it (editable per row) and Add to dashboard
// (promote) makes one folder per category, named and iconned from it.
//
// The slug is the canonical identifier (stable across versions, used in
// the API, the fingerprint CSV and the stored rows). There are two kinds:
//   - the built-in categories below, fixed in code and locked (they can't be
//     renamed, re-iconned or deleted);
//   - your own categories, added on Settings › Discovery › Detectors and
//     stored in the discovery_categories table (discovery_categories.go).
// Store.Categories is the merged list, the one source of truth for the
// server and (through GET /api/discovery/categories) the frontend. A stored
// slug in neither list (an old CSV, a backup from elsewhere) is never
// re-filed silently: it shows as Other with a note (CategoryNote).

const (
	CategoryAI             = "ai"
	CategoryNetwork        = "network"
	CategoryAutomation     = "automation"
	CategoryMedia          = "media"
	CategoryDownloads      = "downloads"
	CategoryStorage        = "storage"
	CategorySurveillance   = "surveillance"
	CategoryMonitoring     = "monitoring"
	CategoryVirtualization = "virtualization"
	CategoryPhotos         = "photos"
	CategoryDocuments      = "documents"
	CategoryCode           = "code"
	CategoryAuth           = "auth"
	CategoryNotifications  = "notifications"
	CategoryIoT            = "iot"
	CategoryOther          = "other"
)

// CategoryInfo describes one category (built-in or yours) for display and
// folder creation: Add to dashboard names the folder DisplayName and gives
// it Icon (an Iconify name such as mdi:lan, or an uploaded/packaged icon's
// address for your own categories).
type CategoryInfo struct {
	Slug        string `json:"slug"`
	DisplayName string `json:"name"`
	Icon        string `json:"icon"`
	Builtin     bool   `json:"builtin"`
	CreatedAt   string `json:"createdAt,omitempty"`
}

// categoryCatalogue is the built-in list, alphabetical by display name.
// The frontend orders every Category drop-down itself (Other first, then
// A–Z with your own categories).
var categoryCatalogue = []CategoryInfo{
	{CategoryAI, "AI", "mdi:robot", true, ""},
	{CategoryAuth, "Authentication", "mdi:lock", true, ""},
	{CategoryCode, "Code", "mdi:source-branch", true, ""},
	{CategoryDocuments, "Documents", "mdi:file-document", true, ""},
	{CategoryDownloads, "Downloads", "mdi:download", true, ""},
	{CategoryIoT, "IoT", "mdi:chip", true, ""},
	{CategoryMedia, "Media", "mdi:play-circle", true, ""},
	{CategoryMonitoring, "Monitoring", "mdi:monitor-dashboard", true, ""},
	{CategoryNetwork, "Network", "mdi:lan", true, ""},
	{CategoryNotifications, "Notifications", "mdi:bell", true, ""},
	{CategoryOther, "Other", "mdi:application", true, ""},
	{CategoryPhotos, "Photos", "mdi:image-multiple", true, ""},
	{CategoryAutomation, "Smart home", "mdi:home-automation", true, ""},
	{CategoryStorage, "Storage", "mdi:nas", true, ""},
	{CategorySurveillance, "Surveillance", "mdi:cctv", true, ""},
	{CategoryVirtualization, "Virtualization", "mdi:server", true, ""},
}

// BuiltinCategories returns a copy of the built-in categories.
func BuiltinCategories() []CategoryInfo {
	out := make([]CategoryInfo, len(categoryCatalogue))
	copy(out, categoryCatalogue)
	return out
}

// BuiltinCategoryInfo returns the built-in entry for a slug, or the "other"
// entry if the slug isn't a built-in one. Your own categories are looked up
// through the Store (Store.Categories, ResolveCategory).
func BuiltinCategoryInfo(slug string) CategoryInfo {
	for _, c := range categoryCatalogue {
		if c.Slug == slug {
			return c
		}
	}
	return CategoryInfo{Slug: CategoryOther, DisplayName: "Other", Icon: "mdi:application", Builtin: true}
}

// IsBuiltinCategory reports whether the slug is a built-in category. Whether
// a slug is valid at all (built-in or yours) is Store.CategoryKnown.
func IsBuiltinCategory(slug string) bool {
	for _, c := range categoryCatalogue {
		if c.Slug == slug {
			return true
		}
	}
	return false
}

// categoryForMDNSService maps mDNS service-type names to a category so
// passive mDNS results carry the same auto-grouping signal as active
// HTTP-fingerprint results.
func categoryForMDNSService(serviceType string) string {
	switch serviceType {
	case "_homeassistant._tcp.local.", "_hap._tcp.local.":
		return CategoryAutomation
	case "_airplay._tcp.local.", "_raop._tcp.local.",
		"_googlecast._tcp.local.", "_plex._tcp.local.":
		return CategoryMedia
	case "_smb._tcp.local.":
		return CategoryStorage
	case "_printer._tcp.local.", "_ipp._tcp.local.":
		return CategoryDocuments
	case "_ssh._tcp.local.", "_workstation._tcp.local.":
		return CategoryOther
	default:
		return CategoryOther
	}
}
