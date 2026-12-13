package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/linkkey"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Add from the latest scan (POST /api/discovery/scan/add, phase 3.7b step b9): the ticked results become link
// tiles on the chosen dashboard in ONE save, as Add always has (addInto): into the chosen folder, or one folder per
// category at the tab's level, named and iconned from the Discovery categories in the tables. Each tile is the row
// as resultTile makes it (HOPS's name, address and description with Edit…'s changes over them, its icon pointer,
// how it opens, its away address, its status check, its colours and size), checked as every tile save checks it.
// A tile whose icon is its page's own picture gets the picture HOPS held from the scan, or fetches it again from
// the page's icon address (after a restart, or past what HOPS holds); one it can't get is added without its icon,
// and the answer says which and why. Add changes what you made, so HOPS backs up first (tablesChange; owner,
// 2026-12-11, D1 "a").

// heldPageIcon is the picture of the latest scan's result id's page icon, while HOPS still holds it (nil: the
// engine's own, Orchestrator.FoundIcon; read through Router.heldPicture by Add, the rows' pageIconHeld and the page
// icon's route). A test seam: only the api tests set it.
var heldPageIcon func(id int64) (discovery.FoundIcon, bool)

// addResultsBody is what POST /api/discovery/scan/add takes: where the tiles go, and the ticked results (by
// their ids in the latest scan), in the order their tiles are made.
type addResultsBody struct {
	Target promoteTarget `json:"target"`
	IDs    []int64       `json:"ids"`
}

// The words of Add from the latest scan (plain words, R4; what to do and where, R5).
const (
	// addReadFailedLead: the latest scan couldn't be read, so nothing was added.
	addReadFailedLead = "Couldn't read the latest scan, so nothing was added"
	// addCategoriesFailedLead: the Discovery categories couldn't be read, so nothing was added.
	addCategoriesFailedLead = "Couldn't read the Discovery categories, so nothing was added"
	// addCheckFailedLead: HOPS couldn't check the tiles before adding them.
	addCheckFailedLead = "Couldn't check the tiles before adding them, so nothing was added"
	// addNoScanText: the scan was cleared since the page was read.
	addNoScanText = "There is no scan to add results from any more (it was cleared), so nothing was added. Reload " +
		"the page to see Discovery as it is now."
	// pageIconPreviewWhy: the preview fetches no picture from a site (lookOnlyFetchRefusal).
	pageIconPreviewWhy = "this look-only preview fetches no pictures from sites"
	// pageIconNoneWhy: the row's page has no icon address (a row the tables hold without one).
	pageIconNoneWhy = "HOPS has no address for its page's icon"
)

// addRunningWords: Add refused while the latest scan (or check, job) still runs.
func addRunningWords(job string) string {
	return "Wait for the " + job + " to finish (or cancel it), then add its results. Nothing was added."
}

// addGoneWords: gone of the ticked results (all of them when gone == ticked) are no longer in the latest scan.
func addGoneWords(gone, ticked int) string {
	what := counted.Words(gone, "of the results you ticked is", "of the results you ticked are")
	if gone == ticked {
		what = "The results you ticked are"
		if gone == 1 {
			what = "The result you ticked is"
		}
	}
	return what + " no longer in the latest scan (a new scan or Clear replaced it), so nothing was added. Reload " +
		"the page, tick what you want again, and click Add."
}

// addSameAddressWords: two ticked results would be two tiles at one address. Add refuses that (a dashboard may
// hold two tiles at one address; Add makes one for each), with the names in plain double quotes as written.
func addSameAddressWords(a, b, address string) string {
	return `"` + a + `" and "` + b + `" are both at ` + address + ", so nothing was added: Add makes one tile for " +
		"each address. Untick one of them, or give it another address in its Edit…, then click Add again."
}

// pageIconNote says that the tile name was added without its icon, and why (why: a clause, "couldn't reach the
// site: …").
func pageIconNote(name, why string) string {
	return fmt.Sprintf("Added %q without its icon: HOPS couldn't get the picture from its page again (%s). To give "+
		"it one, edit the tile on its dashboard and choose an icon in its Edit….", name, why)
}

// pageIconUnusableNote says that the tile name was added without its icon because the picture from its page
// (held from the scan or fetched again) is none HOPS can use as an icon.
func pageIconUnusableNote(name string) string {
	return fmt.Sprintf("Added %q without its icon: %s. To give it one, edit the tile on its dashboard and choose an "+
		"icon in its Edit….", name, unreadable("its page's icon"))
}

// pageIconMoreNote ends the notes when more tiles than droppedListed were added without their icons (R2: a capped
// list says so).
func pageIconMoreNote(more int) string {
	return counted.Words(more, "more tile was added without its icon", "more tiles were added without their icons") +
		" for the same kinds of reasons: edit each one on its dashboard and choose an icon in its Edit…."
}

// lowerFirst is s with a small first letter (a reason worded as a sentence, used inside one).
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// handleScanAdd: POST /api/discovery/scan/add, addResultsBody, answers today's Add answer {promoted,
// dashboardPath, dashboardId, layout, warning?}. All or nothing for the tiles: refused, nothing added, said: a
// result no longer in the latest scan (409, counted), the scan still running (400; 500 with the settle's words when it
// was left running and HOPS couldn't mark it as stopped), two results at one address,
// a tile a save would refuse (400, naming the row by its name and address), a site already a tile (409), the
// dashboard, tab or folder gone, the dashboard being edited in another browser, a page's picture the door
// refuses. A page's own picture HOPS can't get is the one thing an Add goes ahead without: the tile is added with
// no icon, and the warning names it and says why.
func (r *Router) handleScanAdd(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.storeDB == nil || r.discoveryOrch == nil {
		slog.Error("discovery: Add was asked of a router without its tables or scan engine", "component", "discovery")
		writeAPIError(w, newAPIError(http.StatusInternalServerError, addTilesNoTablesText))
		return
	}
	if !r.migrationGuard(w, req) {
		return
	}
	var body addResultsBody
	if ae := decodeBody(w, req, maxSmallBodyBytes, &body); ae != nil {
		writeAPIError(w, ae)
		return
	}
	if err := validatePromoteTarget(&body.Target); err != nil {
		writeJSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(body.IDs) == 0 {
		writeDevRefusal(w, "At least one id is required", http.StatusBadRequest)
		return
	}
	if len(body.IDs) > configdoc.MaxDashboardNodes {
		writeJSONError(w, fmt.Sprintf("That's more than %s tiles. Untick some and add them in 2 goes.", counted.Text(configdoc.MaxDashboardNodes)), http.StatusBadRequest)
		return
	}
	// The scan as it is now: a scan left running with nothing working on it is settled first (as every read of
	// it), so it never blocks Add for ever. A settle that failed (logged by settleTables) is said below if the
	// scan still reads running: it would never finish, so "wait for it" would be untrue.
	settleProblem := r.settleTables()
	scan, err := store.ReadScan(req.Context(), r.storeDB)
	if err != nil {
		slog.Error("discovery: Add couldn't read the latest scan", "component", "discovery", "detail", storeDetail(err))
		writeJSONError(w, plainFailureNext(addReadFailedLead, err, plainerr.ReloadAgain), http.StatusInternalServerError)
		return
	}
	if scan == nil {
		writeJSONError(w, addNoScanText, http.StatusConflict)
		return
	}
	if scan.State == discovery.StateRunning && settleProblem != "" {
		writeJSONError(w, settleProblem+" Nothing was added.", http.StatusInternalServerError)
		return
	}
	if scan.State == discovery.StateRunning {
		writeJSONError(w, addRunningWords(jobOf(scan)), http.StatusBadRequest)
		return
	}
	byID := make(map[int64]store.ShownResult, len(scan.Results))
	for _, res := range scan.Results {
		byID[res.ID] = res
	}
	var rows []store.ShownResult
	seen := map[int64]bool{}
	gone := 0
	for _, id := range body.IDs {
		if seen[id] {
			continue // the page never sends one twice; once is what it means
		}
		seen[id] = true
		res, ok := byID[id]
		if !ok {
			gone++
			continue
		}
		rows = append(rows, res)
	}
	if gone > 0 {
		writeJSONError(w, addGoneWords(gone, len(seen)), http.StatusConflict)
		return
	}
	place, ok := r.addPlaceOf(w, req, &body.Target)
	if !ok {
		return
	}
	tiles := make([]*store.Item, len(rows))
	var pageIcons []int // indexes of the tiles whose icon is their page's own picture
	atAddress := map[string]string{}
	for i, res := range rows {
		it, pageIcon, ae := resultTile(res, place.d.NewItemSize)
		if ae != nil {
			writeAPIError(w, ae)
			return
		}
		problem, err := rowTileProblems(it)
		if err != nil {
			slog.Error("discovery: Add couldn't check a tile", "component", "discovery", "error", err)
			writeJSONError(w, plainFailureNext(addCheckFailedLead, err, plainerr.TryAgain), http.StatusInternalServerError)
			return
		}
		if problem != "" {
			writeAPIError(w, rowTileRefusal(it.Name, it.Link.URL, problem))
			return
		}
		// The same address by the one rule (linkkey.Key), as Added and Already a tile compare.
		same := linkkey.Key(it.Link.URL)
		if same == "" {
			same = it.Link.URL
		}
		if other, twice := atAddress[same]; twice {
			writeJSONError(w, addSameAddressWords(other, it.Name, it.Link.URL), http.StatusBadRequest)
			return
		}
		atAddress[same] = it.Name
		if pageIcon {
			pageIcons = append(pageIcons, i)
		}
		tiles[i] = it
	}
	folders := make([]addFolder, len(rows))
	if place.folder == nil {
		cats, err := store.DiscoveryCategoryFolders(req.Context(), r.storeDB)
		if err != nil {
			slog.Error("discovery: Add couldn't read the Discovery categories", "component", "discovery", "detail", storeDetail(err))
			writeJSONError(w, plainFailureNext(addCategoriesFailedLead, err, plainerr.ReloadAgain), http.StatusInternalServerError)
			return
		}
		for i, res := range rows {
			key := res.Category
			f, ok := cats[key]
			if !ok { // Other, or a category no longer there (the row says so before Add)
				key = discovery.CategoryOther
				f = cats[key]
			}
			folders[i] = addFolder{Key: key, Name: f.Name, Icon: f.Icon}
		}
	}
	icons, notes := r.pageIconsFor(req, rows, tiles, pageIcons)
	r.addInto(w, req, place, tiles, folders, icons, notes)
}

// pageIconsFor is the pictures of the tiles at idx whose icon is their page's own: the one HOPS held from the
// scan, else fetched again from the row's page icon address (the icon From address way: the shared outbound
// policy, the icon size limit, at most a few at once, within the request's reply time), each made ready as every
// found icon is (usablePageIcon: an ICO becomes a PNG of it). notes names each tile added without its icon, and
// why (first droppedListed, then how many more): one HOPS couldn't get, or one it got but can't use as an icon,
// which is left out rather than refusing the whole Add.
func (r *Router) pageIconsFor(req *http.Request, rows []store.ShownResult, tiles []*store.Item, idx []int) ([]store.FoundIcon, []string) {
	var icons []store.FoundIcon
	var fetch []int
	note := map[int]string{}
	use := func(i int, data []byte) {
		if b, ok := r.usablePageIcon(data); ok {
			icons = append(icons, store.FoundIcon{ItemID: tiles[i].ID, Name: tiles[i].Name, Bytes: b})
			return
		}
		note[i] = pageIconUnusableNote(tiles[i].Name)
	}
	for _, i := range idx {
		if f, ok := r.heldPicture(rows[i].ID); ok {
			use(i, f.Body)
			continue
		}
		fetch = append(fetch, i)
	}
	switch {
	case len(fetch) == 0:
	case r.lookOnlyFetchRefusal() != nil:
		for _, i := range fetch {
			note[i] = pageIconNote(tiles[i].Name, pageIconPreviewWhy)
		}
	default:
		got := r.fetchPageIcons(req.Context(), rows, fetch)
		for _, i := range fetch {
			o := got[rows[i].PageIconURL]
			switch {
			case rows[i].PageIconURL == "":
				note[i] = pageIconNote(tiles[i].Name, pageIconNoneWhy)
			case o.data != nil:
				use(i, o.data)
			default:
				note[i] = pageIconNote(tiles[i].Name, lowerFirst(strings.TrimSuffix(o.Reason, ".")))
			}
		}
	}
	var notes []string
	listed := 0
	for _, i := range idx { // in the tiles' order
		n, missed := note[i]
		if !missed {
			continue
		}
		if listed == droppedListed {
			notes = append(notes, pageIconMoreNote(len(note)-droppedListed))
			break
		}
		notes = append(notes, n)
		listed++
	}
	return icons, notes
}

// usablePageIcon is a page's own picture as HOPS keeps an icon (preparedIcon, by what its bytes are), when the
// door takes it (store.TakesIcon); false for one no icon can be (a BMP, a damaged SVG, a video...): its tile is
// added without it, said (pageIconUnusableNote), the why logged.
func (r *Router) usablePageIcon(data []byte) ([]byte, bool) {
	err := errors.New("its bytes are no icon picture")
	if iconBytesKind(data) != "" {
		var b []byte
		if b, err = r.preparedIcon(data, pageIconSubject); err == nil {
			if err = store.TakesIcon(b); err == nil {
				return b, true
			}
		}
	}
	slog.Info("discovery: Add left out a page's icon it can't use; its tile is added without it", "component", "discovery",
		"reason", plainWordsOf(err))
	return nil, false
}

// fetchedIcon is how fetching one page icon address went: its picture, or why not (Reason).
type fetchedIcon struct {
	copyOutcome
	data []byte
}

// fetchPageIcons fetches the page icon address of each row at idx (each address once), bgCopyWorkers at a time,
// within copyReplyBudget: one the time runs out on is said as out of time, never left out. An internet site's
// (a file check's row of one) is fetched only from the internet, as the check fetched it
// (discovery.FetchInternetImage; an address an internet row shares with a home row too).
func (r *Router) fetchPageIcons(ctx context.Context, rows []store.ShownResult, idx []int) map[string]fetchedIcon {
	ctx, cancel := context.WithTimeout(ctx, r.copyReplyBudget())
	defer cancel()
	limit := int64(r.settings.Int(uploadIcon.key))
	var mu sync.Mutex
	pictures := map[string][]byte{}
	var addrs []string
	internetOnly := map[string]bool{}
	for _, i := range idx {
		if a := rows[i].PageIconURL; a != "" {
			addrs = append(addrs, a)
			if rows[i].Internet {
				internetOnly[a] = true
			}
		}
	}
	batch := copyEach(ctx, addrs, func(ctx context.Context, raw string) copyOutcome {
		u, err := discovery.ParseLookupURL(raw)
		if err != nil {
			return copyOutcome{Kind: whyNotPicture, Reason: whyNotAddress}
		}
		var img *discovery.FetchedImage
		if internetOnly[raw] {
			img, err = discovery.FetchInternetImage(ctx, u, limit)
		} else {
			img, err = discovery.FetchImage(ctx, u, limit, pictureCopyLookup)
		}
		if err != nil {
			return fetchFailure(err, uploadIcon.largest, limit)
		}
		mu.Lock()
		pictures[raw] = img.Data
		mu.Unlock()
		return copyOutcome{URL: raw}
	})
	out := map[string]fetchedIcon{}
	for a := range batch.Copied {
		out[a] = fetchedIcon{data: pictures[a]}
	}
	for a, o := range batch.Failed {
		slog.Info("discovery: Add couldn't get a page's icon again; its tile is added without it", "component", "discovery",
			"kind", o.Kind, "reason", o.Reason)
		out[a] = fetchedIcon{copyOutcome: o}
	}
	return out
}
