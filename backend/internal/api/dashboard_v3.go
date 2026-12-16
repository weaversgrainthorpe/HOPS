package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Request-body caps for the native v3 dashboard endpoints. A dashboard of
// MaxDashboardNodes items is a few MiB of JSON at most.
const (
	maxDashboardBodyBytes = 16 << 20 // PUT /api/dashboards/{id}, POST /api/dashboards, POST transfer
	maxSmallBodyBytes     = 1 << 20  // PUT order and other small bodies
	MaxDashboardNameRunes = store.MaxDashboardNameRunes
	// maxDescriptionRunes caps a tile's or folder's description (a note
	// tile's body text), on save and import.
	maxDescriptionRunes = store.MaxDescriptionRunes
)

// decodeBody reads one JSON value from the request, bounded to limit bytes.
// Trailing garbage and oversized bodies are visible errors, never silently cut.
func decodeBody(w http.ResponseWriter, req *http.Request, limit int64, v any, count ...*countingReader) *apiError {
	req.Body = http.MaxBytesReader(w, req.Body, limit)
	var in io.Reader = req.Body
	if len(count) > 0 {
		count[0].r = req.Body
		in = count[0]
	}
	dec := json.NewDecoder(in)
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return newAPIError(http.StatusRequestEntityTooLarge, bodyTooLargeText(limit))
		}
		// The decoder's own text is for the log, never the answer (Task 30's rule).
		slog.Warn("request body isn't valid JSON", "component", "api", "path", req.URL.Path, "error", err)
		return newAPIError(http.StatusBadRequest, invalidJSONText)
	}
	return nil
}

// countingReader counts the bytes read through it (decodeBody's count: how big a body was).
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// invalidJSONText answers a body that isn't one JSON value of the expected shape.
const invalidJSONText = "HOPS couldn't read that request (it isn't valid JSON)."

// newNodeID is `${kind}-<uuid>`, the format of the frontend's newNodeId: store.NewNodeID, the one id maker (tenet 12).
func newNodeID(kind string) (string, *apiError) {
	id, err := store.NewNodeID(kind)
	if err != nil {
		return "", plainAPIError(http.StatusInternalServerError, "HOPS couldn't add that just now. Try again", err)
	}
	return id, nil
}

// pathClash is the 409 path_taken when another stored dashboard already
// serves path p. selfID is skipped (empty for a new dashboard).
func pathClash(stored configdoc.Obj, selfID, p string) *apiError {
	for id, d := range storedDashboards(stored) {
		if id == selfID {
			continue
		}
		if sp, _ := d["path"].(string); sp != "" && normPath(sp) == normPath(p) {
			e := newAPIError(http.StatusConflict, "path_taken")
			e.body["dashboardId"] = id
			e.body["path"] = p
			if n, _ := d["name"].(string); strings.TrimSpace(n) != "" {
				e.body["detail"] = fmt.Sprintf("%s is already the address of %q; choose another.", p, n)
			} else {
				e.body["detail"] = fmt.Sprintf("%s is already the address of another dashboard; choose another.", p)
			}
			return e
		}
	}
	return nil
}

// transientDashboardKeys are top-level keys of a GET /api/config or write
// response (or the document) that a client may echo back inside a dashboard;
// they are never dashboard content and are dropped rather than stored. The
// last two were keys of the retired legacy view: a cached old client may still
// echo them. `display`, `signedOutButtons`, `dateStyle`, `timeZone`, `partyCycle` and `allAdminOnly` are computed per GET; `notices`
// is this process's one-time notices (notices.go); `migrationNotices` was the retired banner about HOPS 2's mixed-up ids
// (review 3.6c list r4, R4-1), which a cached old page may still echo. They are spelled in pieces so the retired-names scan
// (TestNoLegacyReferencesInBackend) keeps guarding real uses.
var transientDashboardKeys = map[string]bool{
	"schemaVersion": true, "layout": true, "migrationNotices": true, "notices": true, "display": true,
	"signedOutButtons":        true,
	"dateStyle":               true,
	"timeZone":                true,
	"partyCycle":              true,
	"allAdminOnly":            true,
	"restartPortWaiting":      true, // admin-only config read (Task 166, csp.go)
	"dashboard" + "Revisions": true, "v3" + "OnlyDashboards": true,
}

// signedOutViewWriteText refuses a write of a dashboard taken from the
// signed-out view.
const signedOutViewWriteText = "Not saved: this is the signed-out view of the dashboard, which leaves out some tile settings; reload the page while signed in, then make your change again."

// nameBoundsError bounds the dashboard's name and its tabs' names to
// MaxDashboardNameRunes, the same limit create and promote enforce. A visible
// 400, nothing stored. (Names that are not strings are left to VerifyDashboard.)
func nameBoundsError(d configdoc.Obj) *apiError {
	dash, _ := d["name"].(string)
	if utf8.RuneCountInString(dash) > MaxDashboardNameRunes {
		return newAPIError(http.StatusBadRequest, store.DashboardNameTooLong(dash, store.NameInEditMode))
	}
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(configdoc.Obj)
		if n, ok := tm["name"].(string); ok && utf8.RuneCountInString(n) > MaxDashboardNameRunes {
			return newAPIError(http.StatusBadRequest, store.TabNameTooLong(dash, n, store.NameInEditMode))
		}
	}
	return nil
}

// descriptionBoundsError bounds every tile's and folder's description in d to
// maxDescriptionRunes, naming the item, unless it is one of kept. A visible
// 400, nothing stored. (Descriptions that are not text are left to the verifier.)
func descriptionBoundsError(d configdoc.Obj, kept map[string]bool) *apiError {
	var ae *apiError
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		s, ok := n["description"].(string)
		if !ok || utf8.RuneCountInString(s) <= maxDescriptionRunes || kept[s] {
			return true
		}
		kind := "tile"
		if n["kind"] == "folder" {
			kind = "folder"
		}
		name, _ := n["name"].(string)
		ae = newAPIError(http.StatusBadRequest, fmt.Sprintf("The description of %s %q is longer than %s characters", kind, name, counted.Text(maxDescriptionRunes)))
		return false
	})
	return ae
}

// handleDashboardsRoot serves /api/dashboards (no id): POST creates one.
func (r *Router) handleDashboardsRoot(w http.ResponseWriter, req *http.Request) {
	if !r.migrationGuard(w, req) {
		return
	}
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// {name, path}: a new dashboard with one tab; {format, dashboard}: an edit's whole draft saved as a new dashboard
	// (the conflict banner's Save as a new dashboard).
	var body struct {
		Name      string          `json:"name"`
		Path      string          `json:"path"`
		Format    any             `json:"format"`
		Dashboard json.RawMessage `json:"dashboard"`
	}
	// Read at the whole dashboard's limit; a name and an address keep the small one.
	var size countingReader
	if ae := decodeBody(w, req, maxDashboardBodyBytes, &body, &size); ae != nil {
		if ae.status == http.StatusRequestEntityTooLarge {
			ae = newAPIError(http.StatusRequestEntityTooLarge, "Not saved: "+bodyTooLargeText(maxDashboardBodyBytes))
		}
		writeAPIError(w, ae)
		return
	}
	if len(body.Dashboard) == 0 && body.Format == nil && size.n > maxSmallBodyBytes {
		writeAPIError(w, newAPIError(http.StatusRequestEntityTooLarge, bodyTooLargeText(maxSmallBodyBytes)))
		return
	}
	if len(body.Dashboard) > 0 || body.Format != nil {
		switch {
		case body.Name != "" || body.Path != "":
			writeDevRefusal(w, "a new dashboard is a name and an address, or a whole dashboard: not both", http.StatusBadRequest)
		default:
			r.saveAsNewInTables(w, req, body.Format, body.Dashboard)
		}
		return
	}
	name := strings.TrimSpace(body.Name)
	switch {
	case name == "":
		writeJSONError(w, "A dashboard name is required", http.StatusBadRequest)
		return
	case utf8.RuneCountInString(name) > MaxDashboardNameRunes:
		writeJSONError(w, store.DashboardNameTooLong(name, store.NameInFront), http.StatusBadRequest)
		return
	case strings.TrimLeft(body.Path, "/") == "":
		writeJSONError(w, "Give the dashboard an address, e.g. /home", http.StatusBadRequest)
		return
	}
	if why := dashboardPathProblem(body.Path); why != "" {
		writeJSONError(w, why+".", http.StatusBadRequest)
		return
	}
	r.createDashboardInTables(w, req, name, body.Path)
}

// deleteDashboardsRequest is POST /api/dashboards/delete: the dashboards to
// delete, each with the revision the page holds.
type deleteDashboardsRequest struct {
	Dashboards []struct {
		ID       string `json:"id"`
		Revision any    `json:"revision"`
	} `json:"dashboards"`
}

// freeCellBudget is the total number of box comparisons one request may spend
// searching for free cells, across every node it places. Once spent, cells go
// below everything already placed, so a crafted container plus a large
// transfer cannot stall the server (the update function runs twice per
// request, each run with its own budget).
const freeCellBudget = 2_000_000

type box struct{ x, y, w, h float64 }

// freeSpace is a tab root's occupied cells, grown as nodes are placed.
type freeSpace struct {
	cols   float64
	taken  []box
	bottom float64
	budget int
}

func (fs *freeSpace) add(b box) {
	fs.taken = append(fs.taken, b)
	fs.bottom = math.Max(fs.bottom, b.y+b.h)
}

// placeCells is the first free w×h cells at row minY or below, scanning row-major one cell at a time, recorded
// as taken. Width is capped at the column count and w and h are clamped to at least 1, as the frontend does.
// Twin of the frontend's firstFreeCell (treeOps.ts); shared cases:
// backend/internal/api/testdata/first_free_cell_cases.json. With minY the bottom of the tab before a Move to or
// Copy to, items land below everything, packed left to right in the order they are placed. It stays first-fit
// (the frontend's firstFreeCell), so with mixed heights a later, smaller item can fill a gap beside an earlier,
// taller one: reading order then follows the caller's order only for items of equal height.
func (fs *freeSpace) placeCells(minY, w, h float64) box {
	cw := math.Min(math.Max(1, math.Floor(w)), fs.cols)
	chh := math.Max(1, math.Floor(h))
	minY = math.Max(0, math.Ceil(minY))
	x, y := 0.0, math.Max(minY, math.Ceil(fs.bottom))
search:
	for cy := minY; cy <= fs.bottom; cy++ {
		for cx := 0.0; cx+cw <= fs.cols; cx++ {
			free := true
			for _, t := range fs.taken {
				if fs.budget--; fs.budget < 0 {
					break search // spent: keep the fallback below everything
				}
				if cx < t.x+t.w && t.x < cx+cw && cy < t.y+t.h && t.y < cy+chh {
					free = false
					break
				}
			}
			if free {
				x, y = cx, cy
				break search
			}
		}
	}
	b := box{x, y, cw, chh}
	fs.add(b)
	return b
}

// deepCopyObj copies a dashboard so removal never edits the stored document the
// dry run and the real run share.
func deepCopyObj(o configdoc.Obj) (configdoc.Obj, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	var out configdoc.Obj
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}
