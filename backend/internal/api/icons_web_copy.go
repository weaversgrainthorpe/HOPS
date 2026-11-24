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
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
)

// Task 156: Task 155's rule for icons. An icon picture that arrives as a web address on another site
// (a dashboard's, tab's, folder's or tile's iconUrl) is fetched once into Your icons (Uploads, named
// after the address; the same picture twice is one icon) and that copy is used. There is no "online"
// mode for an icon you add. Built-in icon sets chosen by name (mdi:server, Simple Icons) are names,
// not pictures at an address: they keep their own "Online only" set mark and are never copied here.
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
	img, err := discovery.FetchImage(ctx, u, limit, nil)
	if err != nil {
		return fetchFailure(err, uploadIcon.largest, limit)
	}
	saved, err := r.saveFoundPicture(img.ContentType, img.Data, nameFromIconAddress(raw), pictureSubject, addressIconPrefix, database.UploadsCategoryID)
	if err != nil {
		return copyOutcome{Reason: err.Error()}
	}
	return copyOutcome{URL: saved.URL, Created: saved.Created}
}

// webIconUses is every web-address icon in doc (dashboards, tabs, folders, tiles), with its places.
func webIconUses(doc configdoc.Obj) map[string][]iconUse {
	out := map[string][]iconUse{}
	for u, uses := range iconUsageByURL(doc) {
		if isWebBackground(u) { // the same test: an http(s) address
			out[u] = uses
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
		extraAddrs: func(q rowsQuerier) ([]string, error) {
			m, err := r.webIconExtras(q)
			return sortedAddrs(m), err
		},
		swapExtra:   swapExtraIcons,
		afterCommit: r.swapBackgroundCategoryIcons}
}

// webIconExtras is every icon kept outside the dashboards that is a web address (Task 156 rulings:
// older data's detector and category icons are copied at the upgrade too): your icon categories,
// Discovery's categories and detectors (read through q), and your background categories
// (backgrounds.json).
func (r *Router) webIconExtras(q rowsQuerier) (map[string][]iconUse, error) {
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
	r.bgMu.Lock()
	data, err := r.loadBackgroundData()
	r.bgMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("read the background categories: %w", err)
	}
	for _, c := range data.Categories {
		if isWebBackground(c.Icon) {
			u := strings.TrimSpace(c.Icon)
			out[u] = append(out[u], iconUse{Kind: "background-category", ID: c.ID, Name: c.Name})
		}
	}
	return out, nil
}

// webIconAddrs is every icon web address in use: in the dashboards and outside them. A failure to read
// those outside is logged; the dashboards' are still given.
func (r *Router) webIconAddrs(doc configdoc.Obj) []string {
	m := map[string]bool{}
	for u := range webIconUses(doc) {
		m[u] = true
	}
	extra, err := r.webIconExtras(r.db)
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

// swapBackgroundCategoryIcons puts the copies in place in your background categories
// (backgrounds.json), after the pass committed. A failure is logged: those categories keep the
// address, and their icon field shows the mark with Retry.
func (r *Router) swapBackgroundCategoryIcons(copied map[string]string) {
	r.bgMu.Lock()
	defer r.bgMu.Unlock()
	data, err := r.loadBackgroundData()
	if err != nil {
		slog.Error("icon copy: couldn't read the background categories to put copied icons in place", "component", "icons", "error", err)
		return
	}
	changed := false
	for i, c := range data.Categories {
		if to, ok := copied[strings.TrimSpace(c.Icon)]; ok {
			data.Categories[i].Icon = to
			changed = true
		}
	}
	if !changed {
		return
	}
	if err := r.saveBackgroundData(data); err != nil {
		slog.Error("icon copy: couldn't put copied icons in place in the background categories", "component", "icons", "error", err)
	}
}

// upgradeIconCopy is the icons' upgrade pass (NewRouter, before serving).
func (r *Router) upgradeIconCopy() bgCopyResult {
	r.iconCopy.mu.Lock()
	defer r.iconCopy.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), iconUpgradeBudget)
	defer cancel()
	res, err := r.copyLocked(ctx, r.iconPass(), nil)
	if err != nil {
		slog.Error("icon copy: the upgrade pass couldn't run", "component", "icons", "error", err)
		r.iconCopy.setProblem(plainFailure("When HOPS was updated it couldn't copy icons from other sites into HOPS", err))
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
	URL    string    `json:"url"`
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
		rec, err := r.copyFailuresNow(iconCopyMarker, &r.iconCopy)
		if err != nil {
			slog.Error("icon web addresses: could not read the copy record", "component", "icons", "error", err)
			writeJSONError(w, plainFailure("Couldn't read which icons HOPS couldn't copy", err), http.StatusInternalServerError)
			return
		}
		uses := webIconUses(doc)
		extra, err := r.webIconExtras(r.db)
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
			if f, ok := rec.Failed[a]; ok {
				row.Reason, row.At = f.Reason, f.At.Format(time.RFC3339)
			}
			rows = append(rows, row)
		}
		running, problem := r.iconCopy.snapshot()
		resp := map[string]any{"fetchedAt": time.Now().UTC().Format(time.RFC3339), "addresses": rows, "running": running}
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
			writeJSONError(w, "Too many icon addresses were tried in the last minute. Wait a minute, then try again.", http.StatusTooManyRequests)
			return
		}
		budget := r.copyReplyBudget()
		if budget == 0 {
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
// the import is saved), within budget, and puts the copies in place.
func (r *Router) importedIconCopies(ctx context.Context, imported []configdoc.Obj, budget time.Duration) importCopy {
	dashes := make([]any, len(imported))
	for i, d := range imported {
		dashes[i] = d
	}
	uses := webIconUses(configdoc.Obj{"dashboards": dashes})
	if len(uses) == 0 {
		return importCopy{}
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
	return importCopy{lines: lines, failed: b.Failed, created: b.Created}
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
