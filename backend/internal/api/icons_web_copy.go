package api

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/assets"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Task 156: Task 155's rule for icons. An icon picture that arrives as a web address on another site
// (a dashboard's, tab's, folder's or tile's iconUrl) is fetched once into Your icons (Uploads, named
// after the address; the same picture twice is one icon) and that copy is used. There is no "online"
// mode for an icon you add. Built-in icon sets chosen by name (mdi:server, Simple Icons) are names,
// not pictures at an address: every one of them is built into HOPS (Task 171), so none is copied here.
//
// The fetch is the icon From address route's exactly (icons_found.go): discovery.FetchImage (the
// shared SSRF guard, bounded redirects, no credentials, 5 s per picture), the icon size limit, and
// saveFoundPicture (an upload's checks, the 128×128 re-encode, the de-duplication by picture). The
// fetch never holds iconFilesMu: saveFoundPicture takes it only to store.
//
// Everything else is Task 155's shared machinery (backgrounds_web_copy.go) with the icons' own
// marker, lock, notice and words:
//   - Upgrade: upgradeIconCopy runs in NewRouter right after the backgrounds' pass, before serving,
//     with its OWN 30 s budget (iconUpgradeBudget; ruling: a shared budget would let many slow
//     backgrounds leave icons no time at all), 4 at a time; marked done ("icon-web-copy"), and not
//     marked done when nothing answered at all (no network at boot).
//   - Import: one reply budget shared with the backgrounds (handlers.go), only for dashboards imported.
//   - Retry: POST /api/icons/web-addresses {"url"}, one address per request.
//   - The editor and Add to HOPS never set a web address (the page's own icon is saved through
//     /api/icons/found when the tile is made); an older one shows "Not copied into HOPS yet: <why>."
//     with Retry, and Settings › Icons lists every one.

// iconCopyMarker is the once_markers row of the icons' copy record.
const iconCopyMarker = "icon-web-copy"

// iconUpgradeBudget caps the icons' upgrade pass (its own; the backgrounds' pass has bgUpgradeBudget).
var iconUpgradeBudget = 30 * time.Second

// nameFromIconAddress names a copied icon after its address ("Icon" last).
func nameFromIconAddress(raw string) string {
	if n := nameFromBackgroundAddress(raw); n != "Background" {
		return n
	}
	return "Icon"
}

// copyIconIn fetches one web address the icon From address way and keeps it in Your icons (Uploads).
func (r *Router) copyIconIn(ctx context.Context, raw string) copyOutcome {
	u, err := discovery.ParseLookupURL(raw)
	if err != nil {
		return copyOutcome{Reason: "it isn't a whole web address starting with http:// or https://"}
	}
	limit := int64(r.settings.GetInt(uploadIcon.key))
	img, err := discovery.FetchImage(ctx, u, limit, pictureCopyLookup)
	if err != nil {
		return fetchFailure(err, uploadIcon.largest, limit)
	}
	// The store waits for iconFilesMu only as long as the time allowed (fix round 2, M3: an import's
	// save can hold it), so a Retry always answers within its reply time.
	if !lockWithin(ctx, &r.iconFilesMu) {
		return copyOutcome{Reason: "HOPS was busy saving other icons and the time allowed ran out; click Retry"}
	}
	saved, err := r.saveFoundPictureLocked(img.ContentType, img.Data, nameFromIconAddress(raw), pictureSubject, addressIconPrefix, database.UploadsCategoryID)
	r.iconFilesMu.Unlock()
	if err != nil {
		return copyOutcome{Reason: err.Error()}
	}
	return copyOutcome{URL: saved.URL, Created: saved.Created}
}

// webIconUses is every icon in doc (dashboards, tabs, folders, tiles) that is a web address, with its
// places: those to copy in, and those that are Dashboard Icons HOPS ships (Task 157: the copy pass
// and Retry put HOPS's own copy in place of those, never fetching them; until then they are listed,
// with builtInWhy, fix round 1, M3).
func webIconUses(doc configdoc.Obj) map[string][]iconUse {
	out := map[string][]iconUse{}
	for u, uses := range iconUsageByURL(doc) {
		if isWebBackground(u) { // the same test: an http(s) address
			out[u] = uses
		}
	}
	return out
}

// dropBuiltInIcons leaves out the Dashboard Icons addresses HOPS ships (Task 157).
func dropBuiltInIcons(m map[string][]iconUse) map[string][]iconUse {
	for u := range m {
		if _, ok := assets.BuiltInIconForAddress(u); ok {
			delete(m, u)
		}
	}
	return m
}

// builtInIcons is, for each address given that is a Dashboard Icon HOPS ships, its own address.
func builtInIcons(addrs []string) map[string]string {
	out := map[string]string{}
	for _, a := range addrs {
		if b, ok := assets.BuiltInIconForAddress(a); ok {
			out[a] = b
		}
	}
	return out
}

// swapIconURL puts the copy in place of o's iconUrl. It reports whether it changed.
func swapIconURL(o configdoc.Obj, copied map[string]string) bool {
	if s, ok := o["iconUrl"].(string); ok {
		if c, ok := copied[s]; ok {
			o["iconUrl"] = c
			return true
		}
	}
	return false
}

// swapDashboardIcons puts the copies in place in one dashboard (its own icon, its tabs', folders'
// and tiles'). It reports whether anything changed.
func swapDashboardIcons(d configdoc.Obj, copied map[string]string) bool {
	changed := swapIconURL(d, copied)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tab, ok := t.(configdoc.Obj); ok && swapIconURL(tab, copied) {
			changed = true
		}
	}
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if swapIconURL(n, copied) {
			changed = true
		}
		return true
	})
	return changed
}

func (r *Router) iconPass() copyPass {
	return copyPass{marker: iconCopyMarker, state: &r.iconCopy, what: "icon", component: "icons",
		uses:    func(d configdoc.Obj) []string { return sortedAddrs(webIconUses(d)) },
		copyOne: r.copyIconIn, swap: swapDashboardIcons,
		builtIn:    assets.BuiltInIconForAddress,
		outsideNow: r.backgroundCategoriesNow,
		extraAddrs: func(q rowsQuerier, outside []BackgroundCategory) ([]string, error) {
			m, err := webIconExtras(q, outside)
			return sortedAddrs(m), err
		},
		placeOutside: r.placeBackgroundCategoryIcons,
		swapExtra:    swapExtraIcons}
}

// lockWithin takes mu, waiting no longer than ctx allows; false when it ran out first.
func lockWithin(ctx context.Context, mu *sync.Mutex) bool {
	for {
		if mu.TryLock() {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// backgroundCategoriesNow reads your background categories (backgrounds.json) under bgMu. Lock
// order: never called while a transaction is open.
func (r *Router) backgroundCategoriesNow() ([]BackgroundCategory, error) {
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	data, err := r.loadBackgroundData()
	if err != nil {
		return nil, fmt.Errorf("read the background categories: %w", err)
	}
	return data.Categories, nil
}

// webIconExtras is every icon kept outside the dashboards that is a web address (Task 156 rulings:
// older data's detector and category icons are copied at the upgrade too): your icon categories,
// Discovery's categories and detectors (read through q), and your background categories (given:
// read beforehand, never under a transaction).
func webIconExtras(q rowsQuerier, bgCats []BackgroundCategory) (map[string][]iconUse, error) {
	out := map[string][]iconUse{}
	for _, t := range []struct{ kind, query string }{
		{"icon-category", "SELECT id, name, icon FROM icon_categories WHERE is_preset = 0"},
		{"detector-category", "SELECT slug, name, icon FROM discovery_categories"},
		{"detector", "SELECT id, name, icon FROM user_detectors"},
	} {
		rows, err := q.Query(t.query)
		if err != nil {
			return nil, fmt.Errorf("read the %ss' icons: %w", t.kind, err)
		}
		for rows.Next() {
			var id, name, icon string
			if err := rows.Scan(&id, &name, &icon); err != nil {
				rows.Close()
				return nil, fmt.Errorf("read the %ss' icons: %w", t.kind, err)
			}
			if isWebBackground(icon) {
				icon = strings.TrimSpace(icon)
				out[icon] = append(out[icon], iconUse{Kind: t.kind, ID: id, Name: name})
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("read the %ss' icons: %w", t.kind, err)
		}
	}
	for _, c := range bgCats {
		if isWebBackground(c.Icon) {
			u := strings.TrimSpace(c.Icon)
			out[u] = append(out[u], iconUse{Kind: "background-category", ID: c.ID, Name: c.Name})
		}
	}
	return out, nil
}

// webIconExtrasNow is webIconExtras through r.db, with the background categories read first.
func (r *Router) webIconExtrasNow() (map[string][]iconUse, error) {
	cats, err := r.backgroundCategoriesNow()
	if err != nil {
		return nil, err
	}
	return webIconExtras(r.db, cats)
}

// webIconAddrs is every icon web address in use: in the dashboards and outside them. A failure to read
// those outside is logged; the dashboards' are still given.
func (r *Router) webIconAddrs(doc configdoc.Obj) []string {
	m := map[string]bool{}
	for u := range webIconUses(doc) {
		m[u] = true
	}
	extra, err := r.webIconExtrasNow()
	if err != nil {
		slog.Error("icon copy: couldn't read the detector and category icons", "component", "icons", "error", err)
	}
	for u := range extra {
		m[u] = true
	}
	return sortedAddrs(m)
}

// swapExtraIcons puts the copies in place in the icon categories, Discovery categories and detectors.
func swapExtraIcons(tx *sql.Tx, copied map[string]string) error {
	for from, to := range copied {
		for _, q := range []string{
			"UPDATE icon_categories SET icon = ? WHERE TRIM(icon) = ? AND is_preset = 0",
			"UPDATE discovery_categories SET icon = ? WHERE TRIM(icon) = ?",
			"UPDATE user_detectors SET icon = ? WHERE TRIM(icon) = ?",
		} {
			if _, err := tx.Exec(q, to, from); err != nil {
				return fmt.Errorf("put a copied icon in place: %w", err)
			}
		}
	}
	return nil
}

// builtInWhy is why a Dashboard Icons address HOPS ships is listed (Task 157, fix round 1, M3): it
// arrived after HOPS started (the start puts HOPS's own copy in place of each), and Retry uses it now.
const builtInWhy = "This is one of the Dashboard Icons that come with HOPS. Click Retry to use HOPS's own copy."

// The built-in icon couldn't be put in place in your background categories (Task 157, fix round 1,
// I1): recorded, listed and counted like any failure, never dropped.
const (
	builtInPlaceNotReadable = "This is one of the Dashboard Icons that come with HOPS, but HOPS couldn't read your " +
		"background categories to use its own copy there (see Settings › Logs); click Retry"
	builtInPlaceNotPossible = "This is one of the Dashboard Icons that come with HOPS, but HOPS couldn't change your " +
		"background categories to use its own copy there (see Settings › Logs); click Retry"
)

// builtInPlaceFailure reports whether why is a built-in icon's placement failure (kept in the record).
func builtInPlaceFailure(why string) bool {
	return why == builtInPlaceNotReadable || why == builtInPlaceNotPossible
}

// placeWhy is the reason recorded for an address that couldn't be put in place in your background
// categories: the built-in icon's words for a Dashboard Icon HOPS ships, else a copy's.
func placeWhy(addr, copyWhy, builtInWords string) string {
	if _, ok := assets.BuiltInIconForAddress(addr); ok {
		return builtInWords
	}
	return copyWhy
}

// placeNotReadable is why, when your background categories couldn't be read to put the copy in place.
const placeNotReadable = "HOPS copied it but couldn't read your background categories to put it in place (see Settings › Logs); click Retry"

// placeNotPossible is why a copied icon couldn't be put in place in your background categories.
const placeNotPossible = "HOPS copied it but couldn't put it in place in your background categories (see Settings › Logs); click Retry"

// placeBackgroundCategoryIcons puts the copies in place in your background categories
// (backgrounds.json), before the pass's transaction (lock order: bgMu is never taken inside one). It
// returns each copied address still used there that couldn't be put in place, with why, so the pass
// records it as failed (listed, counted, and Retry fixes it): never only logged (fix round 2, I2).
func (r *Router) placeBackgroundCategoryIcons(copied map[string]string, outside []BackgroundCategory) map[string]string {
	failed := map[string]string{}
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	data, err := r.loadBackgroundData()
	if err != nil {
		// What is there now isn't known: each copied address the categories held when the pass began
		// is recorded as failed, so it is never shown as "hasn't tried yet" (follow-up, N3).
		slog.Error("icon copy: couldn't read the background categories to put copied icons in place", "component", "icons", "error", err)
		for _, c := range outside {
			if _, ok := copied[strings.TrimSpace(c.Icon)]; ok {
				a := strings.TrimSpace(c.Icon)
				failed[a] = placeWhy(a, placeNotReadable, builtInPlaceNotReadable)
			}
		}
		return failed
	}
	changed := false
	var placed []string
	for i, c := range data.Categories {
		if to, ok := copied[strings.TrimSpace(c.Icon)]; ok {
			placed = append(placed, strings.TrimSpace(c.Icon))
			data.Categories[i].Icon = to
			changed = true
		}
	}
	if !changed {
		return failed
	}
	if err := r.saveBackgroundData(data); err != nil {
		slog.Error("icon copy: couldn't put copied icons in place in the background categories", "component", "icons", "error", err)
		for _, a := range placed {
			failed[a] = placeWhy(a, placeNotPossible, builtInPlaceNotPossible)
		}
	}
	return failed
}

// upgradeIconCopy is the icons' upgrade pass (NewRouter, before serving).
func (r *Router) upgradeIconCopy() bgCopyResult {
	r.iconCopy.mu.Lock()
	defer r.iconCopy.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), iconUpgradeBudget)
	defer cancel()
	// Once the update's pass is done, each start only puts HOPS's own Dashboard Icons in place (Task
	// 157): a failure then is said as what it is (fix round 1, M1), never as the update's.
	words := "When HOPS was updated it couldn't copy icons from other sites into HOPS"
	if before, _, rerr := loadCopyRecordLenient(r.db, iconCopyMarker); rerr == nil && before.Done {
		words = "When HOPS started it couldn't switch icons at Dashboard Icons web addresses to the copies that come with HOPS"
	}
	res, err := r.copyLocked(ctx, r.iconPass(), nil)
	if err != nil {
		slog.Error("icon copy: the pass at start couldn't run", "component", "icons", "error", err)
		r.iconCopy.setProblem(plainFailure(words, err))
		return res
	}
	r.iconCopy.setProblem("")
	return res
}

// tryAgainIconCopy is Retry for one icon address.
func (r *Router) tryAgainIconCopy(ctx context.Context, addr string) (res bgCopyResult, busy bool, err error) {
	if !r.iconCopy.mu.TryLock() {
		return res, true, nil
	}
	defer r.iconCopy.mu.Unlock()
	r.iconCopy.setRunning(true)
	defer r.iconCopy.setRunning(false)
	res, err = r.copyLocked(ctx, r.iconPass(), []string{addr})
	return res, false, err
}

// webIconRow is one web-address icon in use, for Settings › Icons and the icon editor's mark.
type webIconRow struct {
	URL string `json:"url"`
	// Shown is the address to show when it holds a password or key (an older import's): masked, never
	// quoted (Task 166). URL stays as stored, for Retry.
	Shown  string    `json:"shown,omitempty"`
	Reason string    `json:"reason,omitempty"`
	At     string    `json:"at,omitempty"`
	Uses   []iconUse `json:"uses"`
}

// handleIconWebAddresses: /api/icons/web-addresses (admin), as /api/backgrounds/web-addresses.
func (r *Router) handleIconWebAddresses(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		doc, err := configdoc.Load(r.db)
		if err != nil {
			slog.Error("icon web addresses: could not read the dashboards", "component", "icons", "error", err)
			writeJSONError(w, plainFailure("Couldn't read the dashboards to find icons that are web addresses", err), http.StatusInternalServerError)
			return
		}
		rec, damaged, err := r.copyFailuresNow(iconCopyMarker, &r.iconCopy)
		if err != nil {
			slog.Error("icon web addresses: could not read the copy record", "component", "icons", "error", err)
			writeJSONError(w, plainFailure("Couldn't read which icons HOPS couldn't copy", err), http.StatusInternalServerError)
			return
		}
		uses := webIconUses(doc)
		extra, err := r.webIconExtrasNow()
		if err != nil {
			slog.Error("icon web addresses: could not read the detector and category icons", "component", "icons", "error", err)
			writeJSONError(w, plainFailure("Couldn't read the detector and category icons to find those that are web addresses", err), http.StatusInternalServerError)
			return
		}
		for u, us := range extra {
			uses[u] = append(uses[u], us...)
		}
		rows := []webIconRow{}
		for _, a := range sortedAddrs(uses) {
			row := webIconRow{URL: a, Uses: uses[a]}
			if m := configdoc.MaskURLSecrets(a); m != a {
				row.Shown = m
			}
			if _, builtIn := assets.BuiltInIconForAddress(a); builtIn {
				// Only a placement failure is kept for one (copyLocked); else Retry uses HOPS's own copy.
				row.Reason = builtInWhy
				if f, ok := rec.Failed[a]; ok && builtInPlaceFailure(f.Reason) {
					row.Reason, row.At = f.Reason, hopstime.Stamp(f.At)
				}
			} else if f, ok := rec.Failed[a]; ok {
				row.Reason, row.At = f.Reason, hopstime.Stamp(f.At)
			} else if damaged {
				row.Reason = damagedWhy
			}
			rows = append(rows, row)
		}
		running, problem := r.iconCopy.snapshot()
		resp := map[string]any{"fetchedAt": hopstime.Stamp(time.Now()), "addresses": rows, "running": running}
		if problem != "" {
			resp["problem"] = problem
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, resp)
	case http.MethodPost:
		addr, ok := tryAgainBody(w, req)
		if !ok {
			return
		}
		if !r.lookupLimiter.Allow(r.clientIP(req)) {
			writeJSONError(w, limitWords(), http.StatusTooManyRequests)
			return
		}
		budget := r.copyReplyBudget()
		// A Dashboard Icon HOPS ships is put in place, never fetched (Task 157): no reply time needed.
		if _, builtIn := assets.BuiltInIconForAddress(addr); budget == 0 && !builtIn {
			writeJSON(w, map[string]any{"copied": map[string]string{}, "failed": map[string]string{addr: noReplyTime}})
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), budget)
		defer cancel()
		res, busy, err := r.tryAgainIconCopy(ctx, addr)
		if busy {
			writeJSONError(w, "HOPS is already copying icons into HOPS. Wait a moment, then click Retry.", http.StatusTooManyRequests)
			return
		}
		if err != nil {
			slog.Error("icon web addresses: Retry failed", "component", "icons", "error", err)
			writeJSONError(w, plainFailure("Couldn't copy the icon into HOPS", err)+". See Settings › Logs.", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"copied": res.Copied, "failed": res.Failed})
	default:
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// importedIconCopies copies the web-address icons of the dashboards being imported into HOPS (before
// the import is saved), within budget, and puts the copies in place. A Dashboard Icons address HOPS
// ships (a HOPS file's, say: Homer's and Dashy's are turned into it when converted) uses HOPS's own
// copy instead, never fetched (Task 157); how many is builtIn.
func (r *Router) importedIconCopies(ctx context.Context, imported []configdoc.Obj, budget time.Duration) importCopy {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	all := webIconUses(configdoc.Obj{"dashboards": dashes})
	builtIn := builtInIcons(sortedAddrs(all))
	builtInCount := 0
	for a := range builtIn {
		builtInCount += len(all[a])
	}
	if len(builtIn) > 0 {
		for _, d := range imported {
			swapDashboardIcons(d, builtIn)
		}
		slog.Info(fmt.Sprintf("import: %d icon web address(es) used HOPS's built-in icon", builtInCount), "component", "icons", "used_builtin", builtInCount)
	}
	uses := dropBuiltInIcons(all)
	if len(uses) == 0 {
		return importCopy{builtIn: builtInCount}
	}
	var b copyBatch
	if budget <= 0 {
		b = failAll(sortedAddrs(uses), noReplyTime)
	} else {
		ctx, cancel := context.WithTimeout(ctx, budget)
		defer cancel()
		b = copyEach(ctx, sortedAddrs(uses), r.copyIconIn)
	}
	for _, d := range imported {
		swapDashboardIcons(d, b.Copied)
	}
	lines := importCopyLines("Icon", "Settings › Icons", "icons", b.Failed, func(a string) []string {
		var n []string
		for _, u := range uses[a] {
			n = append(n, u.Name)
		}
		return n
	})
	return importCopy{lines: lines, failed: b.Failed, created: b.Created, builtIn: builtInCount}
}

// recordImportedIconFailures is recordImportedFailures for icons.
func (r *Router) recordImportedIconFailures(failed map[string]string) {
	r.recordImportedFailures(iconCopyMarker, &r.iconCopy, failed)
}

// removeCreatedIcons removes the icons a failed import made (row and file): only those it created.
func (r *Router) removeCreatedIcons(urls []string) {
	if len(urls) == 0 {
		return
	}
	r.iconFilesMu.Lock()
	defer r.iconFilesMu.Unlock()
	for _, u := range urls {
		if _, err := r.db.Exec("DELETE FROM icons WHERE image_url = ? AND is_preset = 0", u); err != nil {
			slog.Warn("import: couldn't remove an icon it copied in (the import wasn't saved); it stays in Your icons › Uploads", "component", "import", "icon", u, "error", err)
			continue
		}
		p := filepath.Join(r.config.DataDir, "icons", filepath.Base(strings.TrimPrefix(u, "/icons/")))
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) { // #nosec G304 -- a name HOPS made (addr-<hash>.<ext>)
			slog.Warn("import: couldn't remove an icon file it copied in", "component", "import", "path", p, "error", err)
		} else {
			slog.Info("import: removed an icon it copied in (the import wasn't saved)", "component", "import", "path", p)
		}
	}
}
