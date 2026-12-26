package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The label of the backup before a change (Task 5.A8b, owner 2026-12-22: "yes to backup labels"): the change it came
// before, in plain words and HOPS's on-screen names, as Settings › Backups shows it after "Before " — saving "My Lab",
// deleting the icon "router", importing "my-lab.json". It is worked out from the request before the change runs, so
// each name is the one the backup holds (a rename's save names the dashboard by its name before the save).
//
// Every change tablesChange lists has its own words here (backup_change_test.go walks them all). A few name only the
// kind of thing, each for a reason:
//   - an upload of icons or backgrounds (uploading icons): the files' names are inside an upload of up to the
//     upload limit, which only the upload itself reads;
//   - Undo of a move or copy (undoing a move or copy): its body holds both dashboards whole (up to 32 MiB), too much
//     to read twice on a Pi Zero;
//   - a site's own icon kept by the tile dialog (adding a site's own icon to your icons): its body is the picture;
//   - a name HOPS couldn't read (the thing is gone, or the read failed): the change itself then says what is wrong.

// backupChangeNameChars is the most characters of a name a label quotes (a longer one ends in "…"), so a label of
// up to 3 names stays well inside store.BackupChangeMaxChars.
const backupChangeNameChars = 60

// backupChangeBodyPeek is the most of a body read for its names (the small changes' bodies; a longer one keeps the
// kind-only words).
const backupChangeBodyPeek = 64 << 10

// backupChange is the change req makes, in the label's words.
func (r *Router) backupChange(req *http.Request) string {
	words := r.backupChangeWords(req)
	if len([]rune(words)) > store.BackupChangeMaxChars { // can't happen with names cut to backupChangeNameChars
		words = trunc(words, store.BackupChangeMaxChars-1)
	}
	return words
}

func (r *Router) backupChangeWords(req *http.Request) string {
	ctx := req.Context()
	m, p := req.Method, req.URL.Path
	dashboard := func(id, what string) string {
		if n, ok := store.DashboardNameOf(ctx, r.storeDB, id); ok {
			return quoteChangeName(n)
		}
		return what
	}
	switch {
	case p == "/api/config/import":
		if n := cleanChangeName(req.URL.Query().Get("fileName")); n != "" {
			return "importing " + quoteChangeName(n)
		}
		return "importing a file"
	case p == "/api/dashboards" && m == http.MethodPost:
		var body struct {
			Name string `json:"name"`
		}
		if peekJSON(req, &body) && cleanChangeName(body.Name) != "" {
			return "adding the dashboard " + quoteChangeName(cleanChangeName(body.Name))
		}
		return "adding a dashboard"
	case p == "/api/dashboards/order":
		return "changing the order of the dashboards"
	case p == "/api/dashboards/delete":
		var body deleteDashboardsRequest
		if !peekJSON(req, &body) || len(body.Dashboards) == 0 {
			return "deleting dashboards"
		}
		names := make([]string, 0, len(body.Dashboards))
		for _, d := range body.Dashboards {
			names = append(names, dashboard(d.ID, ""))
		}
		if len(names) == 1 && names[0] != "" {
			return "deleting the dashboard " + names[0]
		}
		return "deleting " + counted.Words(len(names), "dashboard", "dashboards") + namedList(names)
	case p == "/api/dashboards/transfer":
		var body transferRequest
		if !peekJSON(req, &body) {
			return "moving or copying to another dashboard"
		}
		verb := "moving"
		if body.Mode == "copy" {
			verb = "copying"
		}
		from, to := dashboard(body.SourceID, "a dashboard"), dashboard(body.TargetID, "another dashboard")
		return verb + " from " + from + " to " + to
	case p == "/api/dashboards/transfer/undo":
		return "undoing a move or copy"
	case strings.HasPrefix(p, "/api/dashboards/"):
		id, sub, _ := strings.Cut(strings.TrimPrefix(p, "/api/dashboards/"), "/")
		switch {
		case sub == "duplicate":
			return "duplicating " + dashboard(id, "a dashboard")
		case m == http.MethodDelete:
			if n := dashboard(id, ""); n != "" {
				return "deleting the dashboard " + n
			}
			return "deleting a dashboard"
		default:
			return "saving " + dashboard(id, "a dashboard")
		}
	case p == "/api/discovery/scan/add":
		return r.scanAddChange(req, dashboard)
	case p == "/api/discovery/detectors" || strings.HasPrefix(p, detectorsPrefix):
		return r.detectorChange(req)
	case p == "/api/discovery/categories" || strings.HasPrefix(p, discoveryCategoriesPrefix):
		return r.categoryChange(req, store.DiscoveryCategories, "Discovery category", "/api/discovery/categories")
	case p == "/api/icon-categories" || strings.HasPrefix(p, "/api/icon-categories/"):
		return r.categoryChange(req, store.IconCategories, "icon category", "/api/icon-categories")
	case p == "/api/backgrounds/categories" || strings.HasPrefix(p, "/api/backgrounds/categories/"):
		return r.categoryChange(req, store.BackgroundCategories, "background category", "/api/backgrounds/categories")
	case strings.HasPrefix(p, "/api/icons"):
		return r.pictureChange(req, "icons", "icon", "/api/icons")
	case strings.HasPrefix(p, "/api/backgrounds"):
		return r.pictureChange(req, "backgrounds", "background", "/api/backgrounds")
	}
	return "a change" // never: every path tablesChange lists has its words above (TestEveryChangeHasItsBackupLabel)
}

// pictureChange: an icon's or background's change (k: icons or backgrounds; what: icon or background).
func (r *Router) pictureChange(req *http.Request, table, what, root string) string {
	rest := strings.TrimPrefix(req.URL.Path, root)
	switch rest {
	case "/upload", "": // icons upload at /upload, backgrounds at their root
		return "uploading " + what + "s"
	case "/found":
		return "adding a site's own icon to your icons"
	case "/from-address":
		// The name typed, never the address (a password or key can be in one). Its Preview takes no backup
		// (addressPreviewOnly).
		if n := cleanChangeName(peekName(req)); n != "" {
			return "adding the " + what + " " + quoteChangeName(n) + " from an address"
		}
		return "adding " + aOrAn(what) + " from an address"
	}
	ref, sub, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	if ref == "replace-picture" { // Replace picture: /api/icons/replace-picture/{ref}
		ref, sub = sub, "picture"
	}
	name := aOrAn(what)
	if n, ok := store.EntryNameOf(req.Context(), r.storeDB, table, ref); ok {
		name = "the " + what + " " + quoteChangeName(n)
	}
	switch {
	case sub == "picture" && table == "icons":
		return "replacing the picture of " + name
	case sub == "picture": // a background is never a "picture" in its words (owner 2026-11-21)
		return "replacing " + name
	case req.Method == http.MethodDelete:
		return "deleting " + name
	}
	return "changing " + name
}

// categoryChange: a category's change in list (what: its kind's words, "icon category").
func (r *Router) categoryChange(req *http.Request, list, what, root string) string {
	ref := strings.TrimPrefix(strings.TrimPrefix(req.URL.Path, root), "/")
	if ref == "" {
		var body struct {
			Name *string `json:"name"`
		}
		if peekJSON(req, &body) && body.Name != nil && cleanChangeName(*body.Name) != "" {
			return "adding the " + what + " " + quoteChangeName(cleanChangeName(*body.Name))
		}
		return "adding " + aOrAn(what)
	}
	name := aOrAn(what)
	if n, ok := store.CategoryNameOf(req.Context(), r.storeDB, list, ref); ok {
		name = "the " + what + " " + quoteChangeName(n)
	}
	if req.Method == http.MethodDelete {
		return "deleting " + name
	}
	return "changing " + name
}

// detectorChange: one of the detectors' changes (discovery_detectors.go).
func (r *Router) detectorChange(req *http.Request) string {
	rest := strings.TrimPrefix(req.URL.Path, detectorsPrefix)
	if req.URL.Path == "/api/discovery/detectors" {
		var body struct {
			Name string `json:"name"`
		}
		if peekJSON(req, &body) && cleanChangeName(body.Name) != "" {
			return "adding the detector " + quoteChangeName(cleanChangeName(body.Name))
		}
		return "adding a detector"
	}
	if rest == "reset-bundled" {
		return "resetting all detectors to built-in"
	}
	ref, keep := strings.CutSuffix(rest, "/keep")
	name := "a detector"
	if n, ok := store.DetectorNameOf(req.Context(), r.storeDB, ref); ok {
		name = "the detector " + quoteChangeName(n)
	}
	_, yours := store.ParseYours(ref)
	switch {
	case keep:
		return "keeping your copy of " + name
	case req.Method == http.MethodDelete && yours:
		return "deleting " + name
	case req.Method == http.MethodDelete:
		return "resetting " + name + " to built-in"
	case req.Method == http.MethodPatch:
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if peekJSON(req, &body) && body.Enabled != nil {
			if *body.Enabled {
				return "switching " + name + " on"
			}
			return "switching " + name + " off"
		}
		return "switching " + name + " on or off"
	}
	return "changing " + name
}

// scanAddChange: Discovery's Add, to an existing dashboard or a new one.
func (r *Router) scanAddChange(req *http.Request, dashboard func(id, what string) string) string {
	var body addResultsBody
	if !peekJSON(req, &body) {
		return "adding tiles from Discovery"
	}
	tiles := "tiles"
	if len(body.IDs) > 0 {
		tiles = counted.Words(len(body.IDs), "tile", "tiles")
	}
	to := dashboard(body.Target.DashboardID, "a dashboard")
	if nd := body.Target.NewDashboard; nd != nil {
		to = "the new dashboard"
		if n := cleanChangeName(nd.Name); n != "" {
			to += " " + quoteChangeName(n)
		}
	}
	return "adding " + tiles + " from Discovery to " + to
}

// namedList is ": "A", "B" and "C"" for up to 3 names (", and 2 more" after 3); "" when none could be read.
func namedList(names []string) string {
	var known []string
	for _, n := range names {
		if n != "" {
			known = append(known, n)
		}
	}
	if len(known) == 0 {
		return ""
	}
	more := len(names) - min(len(known), 3)
	if len(known) > 3 {
		known = known[:3]
	}
	if more > 0 {
		return ": " + strings.Join(known, ", ") + " and " + counted.Text(more) + " more"
	}
	if len(known) == 1 {
		return ": " + known[0]
	}
	return ": " + strings.Join(known[:len(known)-1], ", ") + " and " + known[len(known)-1]
}

// cleanChangeName is a name as a label quotes it: trimmed, with no control characters.
func cleanChangeName(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// quoteChangeName is a name in double quotes, cut to backupChangeNameChars.
func quoteChangeName(s string) string {
	return `"` + trunc(cleanChangeName(s), backupChangeNameChars) + `"`
}

func aOrAn(what string) string {
	if strings.ContainsRune("aeiou", rune(what[0])) {
		return "an " + what
	}
	return "a " + what
}

// peekJSON reads req's JSON body into v for a label's names, and puts the body back as it was for the change itself
// (whatever was read, then the rest, with the same errors: an over-long body still meets the change's own limit).
// false: the body is longer than backupChangeBodyPeek, or not the JSON v expects.
func peekJSON(req *http.Request, v any) bool {
	buf, whole := peekBody(req)
	return whole && json.Unmarshal(buf, v) == nil
}

// peekBody is the first backupChangeBodyPeek of req's body (whole: all of it), put back for the change itself.
func peekBody(req *http.Request) (buf []byte, whole bool) {
	if req.Body == nil {
		return nil, false
	}
	buf, err := io.ReadAll(io.LimitReader(req.Body, backupChangeBodyPeek+1))
	req.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(buf), req.Body), req.Body}
	return buf, err == nil && len(buf) <= backupChangeBodyPeek
}

// peekName is the "name" of req's JSON body, read from its first backupChangeBodyPeek: the page sends it before the
// picture, which is far longer. "" when it isn't there.
func peekName(req *http.Request) string {
	buf, _ := peekBody(req)
	dec := json.NewDecoder(bytes.NewReader(buf))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return ""
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return ""
		}
		if key == "name" {
			var name string
			if dec.Decode(&name) != nil {
				return ""
			}
			return name
		}
		var skipped json.RawMessage
		if dec.Decode(&skipped) != nil {
			return ""
		}
	}
	return ""
}
