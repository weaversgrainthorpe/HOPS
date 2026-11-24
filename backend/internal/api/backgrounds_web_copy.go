package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 155: a background is always a picture kept in HOPS. Whenever a background arrives as a web
// address on another site, HOPS fetches it once, keeps its own copy in Your backgrounds (Uploads,
// named after the address) and uses that copy. There is no "Online only" background and no "Copy
// into HOPS" step.
//
// The fetch is the From address route's exactly (backgrounds_from_address.go): discovery.FetchImage
// (the shared SSRF policy, bounded redirects, no credentials, its 5-second timeout per picture), the
// background size limit, checkBackgroundPicture, and saveAddressBackground (the same picture twice
// is one background). Nothing else fetches.
//
//   - Upgrade (owner ruling 2026-11-24: "sorted at upgrade time, not runtime"): upgradeBackgroundCopy
//     runs once, in NewRouter, before HOPS serves a page: every web-address background in the stored
//     dashboards is copied, at most bgCopyWorkers at a time, within bgUpgradeBudget in all (one not
//     fetched by then counts as failed). Failures never stop the start. It is then marked done and
//     never runs again: nothing is copied lazily while HOPS runs.
//   - Import: the imported dashboards' web-address backgrounds are copied as they arrive, before the
//     import is saved; each one that can't be is a line in the import's result, and the import still
//     succeeds.
//   - Try again (only when the admin asks): POST /api/backgrounds/web-addresses, from Settings ›
//     Backgrounds and the background picker's mark.
//
// What was copied, and what couldn't be, is one admin notice after the upgrade (bgCopyNotice), and
// each that couldn't be is listed with why on Settings › Backgrounds (GET
// /api/backgrounds/web-addresses). Every dashboard a copy changes gets a new revision, so an editor
// left open on an older copy is told it changed elsewhere rather than saving the address back; a
// dashboard open in edit mode is left to its editor (its form takes the copy from Try again).

// bgCopyMarker is the once_markers row holding the addresses that couldn't be copied (JSON).
const bgCopyMarker = "background-web-copy"

// bgCopyWorkers is how many addresses are fetched at once (the Pi Zero: few).
const bgCopyWorkers = 4

// bgUpgradeBudget caps the whole upgrade pass, so a start never waits longer than this for other
// sites (a variable only so a test can shorten it).
var bgUpgradeBudget = 30 * time.Second

// bgOutOfTime is why an address wasn't copied when the time allowed ran out first.
const bgOutOfTime = "HOPS stopped waiting for it: the time allowed for copying ran out"

// bgCopyImportBudget bounds the copying an import waits for; what isn't done by then is reported.
const bgCopyImportBudget = 90 * time.Second

// bgCopyPassBudget bounds one Try again.
const bgCopyPassBudget = 10 * time.Minute

// maxBgCopyAddresses bounds the addresses one Try again names.
const maxBgCopyAddresses = 500

// bgCopyFailure is why one address couldn't be copied, and when.
type bgCopyFailure struct {
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// bgCopyState is what the pass remembers, and whether one is running.
type bgCopyState struct {
	mu      sync.Mutex // one pass (or Try again) at a time
	recMu   sync.Mutex // the record's read-change-write (a pass's, an import's)
	stateMu sync.Mutex
	running bool
	problem string // why the last pass couldn't run at all (the dashboards or its record unreadable), or ""
}

func (s *bgCopyState) setProblem(p string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.problem = p
}

func (s *bgCopyState) snapshot() (running bool, problem string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.running, s.problem
}

func (s *bgCopyState) setRunning(v bool) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.running = v
}

// isWebBackground reports whether a background picture is a web address on another site.
func isWebBackground(u string) bool {
	s := strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// nameFromBackgroundAddress names a copied background after its address: the file name without its
// extension, else the site's name (the frontend's nameFromAddress, with "Background" last).
func nameFromBackgroundAddress(raw string) string {
	name := "Background"
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil {
		base := path.Base(strings.TrimRight(u.Path, "/"))
		if dec, err := url.PathUnescape(base); err == nil {
			base = dec
		}
		if base == "." || base == "/" {
			base = ""
		}
		base = strings.TrimSpace(strings.TrimSuffix(base, path.Ext(base)))
		switch {
		case base != "":
			name = base
		case u.Hostname() != "":
			name = u.Hostname()
		}
	}
	if r := []rune(name); len(r) > maxIconNameLen {
		name = string(r[:maxIconNameLen])
	}
	return name
}

// copyBackgroundIn fetches one web address the From address way and keeps it as one of Your
// backgrounds (Uploads). It returns the copy's address, or why it couldn't (a short clause).
func (r *Router) copyBackgroundIn(ctx context.Context, raw string) (string, string) {
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		return "", "it isn't a whole web address starting with http:// or https://"
	}
	limit := int64(r.settings.GetInt(uploadBackground.key))
	img, err := discovery.FetchImage(ctx, u, limit, nil)
	if err != nil {
		if fe, ok := discovery.IsImageFetchError(err); ok {
			if fe.TooLarge {
				return "", fmt.Sprintf("it is larger than the largest %s (%s)", uploadBackground.largest, formatMB(limit))
			}
			if fe.Reason != "" {
				return "", fe.Reason
			}
		}
		return "", "the site didn't answer properly"
	}
	ext, err := checkBackgroundPicture(img.ContentType, img.Data)
	if err != nil {
		return "", err.Error()
	}
	saved, _, status, words, serr := r.saveAddressBackground(img.Data, ext, nameFromBackgroundAddress(raw), uploadedBackgroundCategoryID)
	if status != 0 {
		if serr != nil {
			slog.Error("background copy: could not save the picture", "component", "backgrounds", "host", u.Hostname(), "error", serr)
		}
		return "", "HOPS couldn't save it (" + strings.TrimSuffix(words, ".") + "; see Settings › Logs)"
	}
	return saved.URL, ""
}

// copyBackgrounds copies each address (each once), a few at a time, until ctx ends: copied maps an
// address to its copy, failed to why not. An address not reached before ctx ended is failed too.
func (r *Router) copyBackgrounds(ctx context.Context, addrs []string) (copied, failed map[string]string) {
	copied, failed = map[string]string{}, map[string]string{}
	var mu sync.Mutex
	work := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < bgCopyWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range work {
				var got, why string
				if ctx.Err() == nil {
					got, why = r.copyBackgroundIn(ctx, a)
				}
				if got == "" && ctx.Err() != nil {
					why = bgOutOfTime // the time allowed ran out, whatever the fetch itself said
				}
				mu.Lock()
				if got != "" {
					copied[a] = got
				} else {
					failed[a] = why
				}
				mu.Unlock()
			}
		}()
	}
	seen := map[string]bool{}
	for _, a := range addrs {
		if !seen[a] {
			seen[a] = true
			work <- a
		}
	}
	close(work)
	wg.Wait()
	return copied, failed
}

// webBackgroundUses is every web-address background in doc, with the places that use it.
func webBackgroundUses(doc configdoc.Obj) map[string][]bgUse {
	out := map[string][]bgUse{}
	for u, uses := range backgroundUsageByURL(doc) {
		if isWebBackground(u) {
			out[u] = uses
		}
	}
	return out
}

// sortedAddrs returns m's keys in order.
func sortedAddrs[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// swapBackgroundURLs puts each copy in place of its address in one background object (its picture,
// or its slideshow's pictures). It reports whether anything changed.
func swapBackgroundURLs(raw any, copied map[string]string) bool {
	bg, ok := raw.(configdoc.Obj)
	if !ok {
		return false
	}
	changed := false
	if s, ok := bg["value"].(string); ok {
		if c, ok := copied[s]; ok {
			bg["value"], changed = c, true
		}
	}
	if imgs, ok := bg["images"].([]any); ok {
		for i, im := range imgs {
			if s, ok := im.(string); ok {
				if c, ok := copied[s]; ok {
					imgs[i], changed = c, true
				}
			}
		}
	}
	return changed
}

// swapDashboardBackgrounds puts the copies in place in one dashboard (its own, its tabs' and its
// folders' backgrounds). It reports whether anything changed.
func swapDashboardBackgrounds(d configdoc.Obj, copied map[string]string) bool {
	changed := swapBackgroundURLs(d["background"], copied)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tab, ok := t.(configdoc.Obj); ok && swapBackgroundURLs(tab["background"], copied) {
			changed = true
		}
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" && swapBackgroundURLs(n["background"], copied) {
			changed = true
		}
		return true
	})
	return changed
}

// bgCopyRecord is the once_markers row: whether the upgrade pass has run, what it copied, and the
// addresses (from it, an import or Try again) that couldn't be copied, with why.
type bgCopyRecord struct {
	Done   bool                     `json:"done"`
	At     time.Time                `json:"at,omitempty"`
	Copied int                      `json:"copied"`
	Failed map[string]bgCopyFailure `json:"failed"`
}

// loadBgCopyRecord reads the record (an empty one when there is none yet).
func loadBgCopyRecord(q configdoc.Querier) (bgCopyRecord, error) {
	rec := bgCopyRecord{Failed: map[string]bgCopyFailure{}}
	var raw string
	err := q.QueryRow("SELECT state FROM once_markers WHERE name = ?", bgCopyMarker).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return rec, nil
	}
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return bgCopyRecord{Failed: map[string]bgCopyFailure{}}, fmt.Errorf("the record of backgrounds HOPS couldn't copy is damaged: %w", err)
	}
	if rec.Failed == nil {
		rec.Failed = map[string]bgCopyFailure{}
	}
	return rec, nil
}

func saveBgCopyRecord(e configdoc.Execer, rec bgCopyRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = e.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)", bgCopyMarker, string(b))
	return err
}

// bgCopyResult is what one pass did.
type bgCopyResult struct {
	Copied map[string]string // address → its copy in HOPS
	Failed map[string]string // address → why it couldn't be copied
	Ran    bool              // the upgrade pass ran this time (false: it had run before)
}

// upgradeBackgroundCopy is the upgrade's one-time pass (NewRouter, before serving): every
// web-address background in the stored dashboards is copied into HOPS within bgUpgradeBudget, and
// the pass is marked done. A failure to run is kept for the notice and logged; it never stops the
// start, and the pass is then tried at the next start (it isn't marked done).
func (r *Router) upgradeBackgroundCopy() bgCopyResult {
	r.bgCopy.mu.Lock()
	defer r.bgCopy.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), bgUpgradeBudget)
	defer cancel()
	res, err := r.backgroundCopyLocked(ctx, nil)
	if err != nil {
		slog.Error("background copy: the upgrade pass couldn't run", "component", "backgrounds", "error", err)
		r.bgCopy.setProblem(plainFailure("When HOPS was updated it couldn't copy backgrounds from other sites into HOPS", err))
		return res
	}
	r.bgCopy.setProblem("")
	return res
}

// tryAgainBackgroundCopy is Try again: exactly the addresses given, failed before or not. busy is
// true (and nothing is done) while another copy is running.
func (r *Router) tryAgainBackgroundCopy(ctx context.Context, only []string) (res bgCopyResult, busy bool, err error) {
	if !r.bgCopy.mu.TryLock() {
		return res, true, nil
	}
	defer r.bgCopy.mu.Unlock()
	r.bgCopy.setRunning(true)
	defer r.bgCopy.setRunning(false)
	if only == nil {
		only = []string{}
	}
	res, err = r.backgroundCopyLocked(ctx, only)
	return res, false, err
}

// backgroundCopyLocked copies and puts the copies in place. only nil is the upgrade pass (every
// web-address background in use, once: nothing when it is already done); only given is Try again.
func (r *Router) backgroundCopyLocked(ctx context.Context, only []string) (bgCopyResult, error) {
	res := bgCopyResult{Copied: map[string]string{}, Failed: map[string]string{}}
	upgrade := only == nil
	before, err := loadBgCopyRecord(r.db)
	if err != nil {
		return res, err
	}
	if upgrade && before.Done {
		return res, nil // done at an earlier start: never again
	}
	doc, err := configdoc.Load(r.db)
	if err != nil {
		return res, err
	}
	var targets []string
	if upgrade {
		targets = sortedAddrs(webBackgroundUses(doc))
	} else {
		for _, a := range only {
			if isWebBackground(a) {
				targets = append(targets, a)
			}
		}
	}
	res.Ran = upgrade
	if len(targets) > 0 {
		slog.Info("background copy: copying backgrounds from other sites into HOPS", "component", "backgrounds", "count", len(targets), "upgrade", upgrade)
		res.Copied, res.Failed = r.copyBackgrounds(ctx, targets)
	}

	// Put the copies in place, and record what failed, in one transaction on the dashboards as they
	// are now (an edit may have been saved while the pictures were fetched).
	r.bgCopy.recMu.Lock()
	defer r.bgCopy.recMu.Unlock()
	tx, err := r.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	doc, err = configdoc.Load(tx)
	if err != nil {
		return res, err
	}
	rec, err := loadBgCopyRecord(tx)
	if err != nil {
		return res, err
	}
	leased := r.leases.allLive(leaseWriter{})
	var changed []string
	dashes, _ := doc["dashboards"].([]any)
	for _, dv := range dashes {
		d, ok := dv.(configdoc.Obj)
		if !ok {
			continue
		}
		id, _ := d["id"].(string)
		if _, editing := leased[id]; editing {
			continue // left to its editor, which takes the copy itself
		}
		if swapDashboardBackgrounds(d, res.Copied) {
			if rev, ok := intRevision(d["revision"]); ok {
				d["revision"] = rev + 1
			}
			changed = append(changed, dashboardLabel(d))
		}
	}
	now := time.Now().UTC()
	for a := range res.Copied {
		delete(rec.Failed, a)
	}
	for a, why := range res.Failed {
		rec.Failed[a] = bgCopyFailure{Reason: why, At: now}
	}
	inUse := webBackgroundUses(doc)
	for a := range rec.Failed {
		if _, used := inUse[a]; !used {
			delete(rec.Failed, a) // no longer shown anywhere: nothing to copy
		}
	}
	if upgrade {
		rec.Done, rec.At, rec.Copied = true, now, len(res.Copied)
	}
	if len(changed) > 0 {
		if err := configdoc.Save(tx, doc); err != nil {
			return res, err
		}
	}
	if err := saveBgCopyRecord(tx, rec); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	if len(targets) > 0 {
		slog.Info("background copy: done", "component", "backgrounds", "upgrade", upgrade, "copied", len(res.Copied), "failed", len(res.Failed), "dashboards_changed", strings.Join(changed, ", "))
	}
	for _, a := range sortedAddrs(res.Failed) {
		slog.Warn("background copy: couldn't copy a background into HOPS", "component", "backgrounds", "address", a, "reason", res.Failed[a])
	}
	return res, nil
}

// The notices about backgrounds copied into HOPS from other sites.
const (
	noticeBgCopy     = "background-copy-failed"
	noticeBgCopyDone = "background-copy-done"
)

// bgCopyNotice is the admin notice for the backgrounds copied into HOPS from other sites (the Task
// 154 start-up notice pattern): after the upgrade, what it copied (information, dismissible); and a
// sticky warning while any background still in use couldn't be copied (it goes once each is copied
// or changed), with both counts and where to see which. A pass that couldn't run, or a record that
// can't be read, is said.
func (r *Router) bgCopyNotice(stored configdoc.Obj) (notice, bool) {
	link := &noticeLink{Href: "/settings/backgrounds", Label: "Settings › Backgrounds"}
	_, problem := r.bgCopy.snapshot()
	if problem != "" {
		return notice{ID: noticeBgCopy, Level: "warning", Sticky: true, Link: link,
			Text: problem + ". Those backgrounds are still shown from their own sites, and HOPS tries again when it next starts. " + checkDataFolder}, true
	}
	rec, err := loadBgCopyRecord(r.db)
	if err != nil {
		slog.Error("background copy: couldn't read its record", "component", "backgrounds", "error", err)
		return notice{ID: noticeBgCopy, Level: "warning", Sticky: true, Link: link,
			Text: plainFailure("HOPS couldn't read which backgrounds it couldn't copy into HOPS", err) + ". Settings › Backgrounds still lists every background that is a web address."}, true
	}
	m := 0
	if stored != nil {
		inUse := webBackgroundUses(stored)
		for a := range rec.Failed {
			if _, ok := inUse[a]; ok {
				m++
			}
		}
	}
	n := rec.Copied
	if m > 0 {
		lead := ""
		if n > 0 {
			lead = fmt.Sprintf("Copied %s into HOPS from other sites when HOPS was updated; ", countOf(n, "background", "backgrounds"))
		}
		text := fmt.Sprintf("%s%s couldn't be copied (see Settings › Backgrounds, which says why, with Try again). Until then %s still shown from %s own site%s and won't show with no internet.",
			lead, countOf(m, "background", "backgrounds"), map[bool]string{true: "it is", false: "they are"}[m == 1],
			map[bool]string{true: "its", false: "their"}[m == 1], map[bool]string{true: "", false: "s"}[m == 1])
		return notice{ID: noticeBgCopy, Text: capitalize(text), Level: "warning", Sticky: true, Link: link}, true
	}
	if n > 0 {
		return notice{ID: noticeBgCopyDone, Link: link,
			Text: fmt.Sprintf("Copied %s into HOPS from other sites when HOPS was updated: they are in Your backgrounds (Uploads) and now show with no internet.", countOf(n, "background", "backgrounds"))}, true
	}
	return notice{}, false
}

// webAddressRow is one web-address background in use, for Settings › Backgrounds.
type webAddressRow struct {
	URL    string  `json:"url"`
	Reason string  `json:"reason,omitempty"` // why the last copy failed; "" when not tried yet
	At     string  `json:"at,omitempty"`
	Uses   []bgUse `json:"uses"`
}

// handleBackgroundWebAddresses: /api/backgrounds/web-addresses (admin).
//
//   - GET lists every background in use that is still a web address, with why it couldn't be
//     copied (when tried) and where it is used.
//   - POST {"urls": [...]} is Try again: those addresses are fetched and copied now, and put in
//     place in every dashboard not open in edit mode; {"copied": {address: copy}, "failed":
//     {address: why}} says how each went. No urls: every one in use.
func (r *Router) handleBackgroundWebAddresses(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		doc, err := configdoc.Load(r.db)
		if err != nil {
			slog.Error("background web addresses: could not read the dashboards", "component", "backgrounds", "error", err)
			writeJSONError(w, plainFailure("Couldn't read the dashboards to find backgrounds that are web addresses", err), http.StatusInternalServerError)
			return
		}
		rec, err := loadBgCopyRecord(r.db)
		if err != nil {
			slog.Error("background web addresses: could not read the copy record", "component", "backgrounds", "error", err)
			writeJSONError(w, plainFailure("Couldn't read which backgrounds HOPS couldn't copy", err), http.StatusInternalServerError)
			return
		}
		failed := rec.Failed
		uses := webBackgroundUses(doc)
		rows := []webAddressRow{}
		for _, a := range sortedAddrs(uses) {
			row := webAddressRow{URL: a, Uses: uses[a]}
			if f, ok := failed[a]; ok {
				row.Reason, row.At = f.Reason, f.At.Format(time.RFC3339)
			}
			rows = append(rows, row)
		}
		running, problem := r.bgCopy.snapshot()
		resp := map[string]any{"fetchedAt": time.Now().UTC().Format(time.RFC3339), "addresses": rows, "running": running}
		if problem != "" {
			resp["problem"] = problem
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, resp)
	case http.MethodPost:
		var body struct {
			URLs []string `json:"urls"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(&body); err != nil {
			writeDevRefusal(w, "The request needs a JSON body: {\"urls\": [\"https://…\"]}", http.StatusBadRequest)
			return
		}
		if len(body.URLs) > maxBgCopyAddresses {
			writeDevRefusal(w, fmt.Sprintf("At most %d addresses at once", maxBgCopyAddresses), http.StatusBadRequest)
			return
		}
		only := body.URLs
		if len(only) == 0 {
			doc, err := configdoc.Load(r.db)
			if err != nil {
				slog.Error("background web addresses: could not read the dashboards", "component", "backgrounds", "error", err)
				writeJSONError(w, plainFailure("Couldn't read the dashboards to find backgrounds that are web addresses", err), http.StatusInternalServerError)
				return
			}
			only = sortedAddrs(webBackgroundUses(doc))
		}
		if !r.lookupLimiter.Allow(r.clientIP(req)) {
			writeJSONError(w, "Too many background addresses were tried in the last minute. Wait a minute, then try again.", http.StatusTooManyRequests)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), bgCopyPassBudget)
		defer cancel()
		res, busy, err := r.tryAgainBackgroundCopy(ctx, only)
		if busy {
			writeJSONError(w, "HOPS is already copying backgrounds into HOPS. Try again in a moment.", http.StatusTooManyRequests)
			return
		}
		if err != nil {
			slog.Error("background web addresses: Try again failed", "component", "backgrounds", "error", err)
			writeJSONError(w, plainFailure("Couldn't copy the backgrounds into HOPS", err)+". See Settings › Logs.", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"copied": res.Copied, "failed": res.Failed})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// importedBackgroundLines copies the imported dashboards' web-address backgrounds into HOPS (before
// the import is saved), puts the copies in place, and returns a line for each that couldn't be
// copied (the import still goes ahead; the address stays, and Try again is on Settings ›
// Backgrounds) and the failures to remember once the import is saved.
func (r *Router) importedBackgroundCopies(ctx context.Context, imported []configdoc.Obj) (lines []string, failed map[string]string) {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	uses := webBackgroundUses(configdoc.Obj{"dashboards": dashes})
	if len(uses) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, bgCopyImportBudget)
	defer cancel()
	copied, failed := r.copyBackgrounds(ctx, sortedAddrs(uses))
	for _, d := range imported {
		swapDashboardBackgrounds(d, copied)
	}
	const maxLines = 20
	clip := func(x string, n int) string {
		if r := []rune(x); len(r) > n {
			return string(r[:n-1]) + "…"
		}
		return x
	}
	for i, a := range sortedAddrs(failed) {
		if i == maxLines {
			lines = append(lines, fmt.Sprintf("And %s from other sites couldn't be copied into HOPS: Settings › Backgrounds lists every one, with why and Try again.", countOf(len(failed)-maxLines, "more background", "more backgrounds")))
			break
		}
		var names []string
		seen := map[string]bool{}
		for _, u := range uses[a] {
			n := strings.TrimSpace(u.Name)
			if n == "" {
				n = "(no name)"
			}
			if !seen[n] {
				seen[n] = true
				names = append(names, fmt.Sprintf("%q", clip(n, 80)))
			}
		}
		if len(names) > 5 {
			names = append(names[:5], fmt.Sprintf("%d more", len(names)-5))
		}
		lines = append(lines, fmt.Sprintf("Background for %s (%s): couldn't copy it into HOPS (%s). It is still shown from that site; Try again on Settings › Backgrounds.",
			joinNames(names), clip(a, 100), failed[a]))
	}
	return lines, failed
}

// joinNames is "a", "a and b", "a, b and c".
func joinNames(n []string) string {
	switch len(n) {
	case 0:
		return ""
	case 1:
		return n[0]
	}
	return strings.Join(n[:len(n)-1], ", ") + " and " + n[len(n)-1]
}

// recordImportedCopyFailures remembers, once an import is saved, the backgrounds it couldn't copy
// (so the notice, Settings › Backgrounds and the picker's mark say why, and the start-up pass
// doesn't fetch them again). A failure to remember is logged: the import's result already named each
// one, and the next start's pass tries them again.
func (r *Router) recordImportedCopyFailures(failed map[string]string) {
	if len(failed) == 0 {
		return
	}
	r.bgCopy.recMu.Lock()
	defer r.bgCopy.recMu.Unlock()
	rec, err := loadBgCopyRecord(r.db)
	if err == nil {
		now := time.Now().UTC()
		for a, why := range failed {
			rec.Failed[a] = bgCopyFailure{Reason: why, At: now}
		}
		err = saveBgCopyRecord(r.db, rec)
	}
	if err != nil {
		slog.Error("import: couldn't remember the backgrounds it couldn't copy into HOPS", "component", "import", "error", err)
	}
}
