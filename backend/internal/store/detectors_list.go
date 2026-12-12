package store

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The Detectors page's list (3.7b step b11): one read of every detector, so the route is a thin handler. HOPS's
// built-ins are read from HOPS (each shown as your copy when you changed it, with the built-in as it is now
// beside it for Compare, or Off when you switched it off without changing it), then the built-ins you changed that
// this HOPS doesn't have, then yours by name. A read that fails is an error, never a shorter list: a list of the
// built-ins alone would read as "no detectors of yours".

// DetectorsAnswer is the Detectors page's list.
type DetectorsAnswer struct {
	Detectors []ListedDetector `json:"detectors"`
	// Icons are the entries of the icons the detectors point at (a picture of yours is drawn from its entry's
	// address, as a dashboard's are): [] when none.
	Icons []PictureEntry `json:"icons"`
}

// ListedDetector is one row of the Detectors page.
type ListedDetector struct {
	// Ref is how the detector is named: a built-in's key ("core/plex"), or "yours:<id>".
	Ref string `json:"ref"`
	// ID is the row of a definition the tables hold (yours, or your copy of a built-in); 0 for a built-in as HOPS
	// has it.
	ID int64 `json:"id"`
	// BuiltIn: one of HOPS's built-ins (as it is, or your copy of it); else one of yours.
	BuiltIn bool `json:"builtIn"`
	// Changed: a built-in you changed: the row is your copy.
	Changed bool `json:"changed"`
	// OutOfDate: your copy of a built-in that has changed since you changed it, or whose origin isn't known (Keep
	// mine or Reset clears it).
	OutOfDate bool `json:"outOfDate"`
	// Unknown: your copy of a built-in this HOPS doesn't have (kept by a later release): shown, never dropped.
	Unknown     bool   `json:"unknown"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Icon and Category are pointers (scanfacts.Detector). A category this HOPS doesn't have shows as Other with
	// CategoryNote's words; the stored one is kept.
	Icon         string              `json:"icon"`
	Category     string              `json:"category"`
	CategoryNote string              `json:"categoryNote,omitempty"`
	URLPath      string              `json:"urlPath"`
	Confidence   string              `json:"confidence"`
	Enabled      bool                `json:"enabled"`
	Ports        []int               `json:"ports"`
	Rules        map[string][]string `json:"rules"` // every kind of DetectorRuleKinds, [] for none
	// NothingToMatch: no rule left to match a site by (a 3.x detector whose only rule was its site icons): a
	// scan skips it with a warning.
	NothingToMatch bool `json:"nothingToMatch"`
	// AnyPort: the built-in also recognises its app on any other open web port; your copy keeps it.
	AnyPort bool `json:"anyPort"`
	// BuiltInNow is the built-in as HOPS has it now, beside your copy of it (Compare); absent otherwise.
	BuiltInNow *ListedDetector `json:"builtInNow,omitempty"`
}

// ReadDetectorList reads every detector for the Detectors page, in one read transaction.
func ReadDetectorList(ctx context.Context, db *sql.DB) (*DetectorsAnswer, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, failure(detectorReadFailed, "starting the read", err)
	}
	defer func() { _ = tx.Rollback() }() // a read: nothing to keep, and a rollback can't lose anything
	stored, err := ReadDetectors(ctx, tx)
	if err != nil {
		return nil, err
	}
	copies := map[string]Detector{}
	off := map[string]bool{} // built-ins switched off without being changed: HOPS's own, shown Off
	var yours, unknown []Detector
	for _, d := range stored {
		switch {
		case d.BuiltinKey != "" && !d.Changed:
			off[d.BuiltinKey] = true
		case d.BuiltinKey == "":
			yours = append(yours, d)
		case d.Unknown:
			unknown = append(unknown, d)
		default:
			copies[d.BuiltinKey] = d
		}
	}
	icons, err := readDetectorIconEntries(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := &DetectorsAnswer{Detectors: []ListedDetector{}, Icons: icons}
	for _, b := range discovery.BuiltInDefinitions() {
		row := listedOf(b)
		row.Enabled = !off[b.BuiltinKey]
		if c, ok := copies[b.BuiltinKey]; ok {
			now := row
			row = listedOf(c)
			row.BuiltInNow = &now
		}
		out.Detectors = append(out.Detectors, row)
	}
	for _, d := range unknown {
		out.Detectors = append(out.Detectors, listedOf(d))
	}
	sort.SliceStable(yours, func(i, j int) bool {
		a, b := strings.ToLower(yours[i].Name), strings.ToLower(yours[j].Name)
		if a != b {
			return a < b
		}
		return yours[i].ID < yours[j].ID
	})
	for _, d := range yours {
		out.Detectors = append(out.Detectors, listedOf(d))
	}
	return out, nil
}

// readDetectorIconEntries is the entry of every icon a detector points at, by its pointer (as readIconEntries reads a
// dashboard's), a built-in app icon's with its address (FillBuiltInAddresses, as the dashboards' read gives it).
func readDetectorIconEntries(ctx context.Context, q querier) ([]PictureEntry, error) {
	rows, err := q.QueryContext(ctx, `SELECT ic.id, ic.builtin_key, ic.name, ic.colour, pf.sha256, pf.media_type
FROM icons ic LEFT JOIN picture_files pf ON pf.sha256 = ic.picture_sha256
WHERE ic.id IN (SELECT icon_id FROM detectors WHERE icon_id IS NOT NULL) ORDER BY ic.id`)
	if err != nil {
		return nil, failure(detectorReadFailed, "reading the detectors' icons", err)
	}
	defer rows.Close()
	out := []PictureEntry{}
	for rows.Next() {
		var id int64
		var key, name, colour, sha, media sql.NullString
		if err := rows.Scan(&id, &key, &name, &colour, &sha, &media); err != nil {
			return nil, failure(detectorReadFailed, "reading one of the detectors' icons", err)
		}
		e := PictureEntry{Ref: pictureRef(key, id), Name: name.String, Colour: colour.String}
		if sha.Valid {
			e.Address = picturesAddress(sha.String, media.String)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(detectorReadFailed, "reading the detectors' icons", err)
	}
	if err := FillBuiltInAddresses(out, nil); err != nil {
		return nil, failure(detectorReadFailed, "reading HOPS's built-in icons", err)
	}
	return out, nil
}

// listedOf is d as the page lists it: a built-in from HOPS (BuiltInDefinitions), or a definition the tables hold.
func listedOf(d Detector) ListedDetector {
	l := ListedDetector{ID: d.ID, BuiltIn: d.BuiltinKey != "", Changed: d.Changed, OutOfDate: d.OutOfDate,
		Unknown: d.Unknown, Name: d.Name, Description: d.Description, Icon: d.Icon, Category: d.Category,
		CategoryNote: detectorCategoryNote(d.Category), URLPath: d.URLPath, Confidence: d.Confidence,
		Enabled: d.Enabled, Ports: append([]int{}, d.Ports...), Rules: map[string][]string{}, NothingToMatch: true,
		AnyPort: d.BuiltinKey != "" && discovery.BundledAnyPort(d.BuiltinKey)}
	l.Ref = d.Ref()
	for _, kind := range DetectorRuleKinds {
		l.Rules[kind] = append([]string{}, d.Rules[kind]...)
		if kind != scanfacts.RulePath && len(d.Rules[kind]) > 0 {
			l.NothingToMatch = false // a path alone matches nothing: it only says where to look
		}
	}
	return l
}

// detectorCategoryNote is the note on a detector whose category this HOPS doesn't have: a built-in category's key
// it doesn't know (yours are kept by the tables, so they are always there). "" is Other.
func detectorCategoryNote(ref string) string {
	if ref == "" || strings.HasPrefix(ref, yoursPrefix) {
		return ""
	}
	if _, ok := BuiltInCategory(DiscoveryCategories, ref); ok {
		return ""
	}
	return discovery.CategoryNote(ref)
}
