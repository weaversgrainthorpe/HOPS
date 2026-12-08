package api

import (
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// notice is a one-time message for the admin (store.Notice, the wire form generated to the browser: review B13),
// shown while it applies until dismissed. GET /api/config carries the current ones as `notices` (never stored in
// the document: a write drops the key, transientDashboardKeys).
type notice = store.Notice

// noticeLink is a labelled in-app link (the page renders it as text + <a>, never from markup in the notice text).
type noticeLink = store.NoticeLink

// noticeLine is one line of a notice's list.
type noticeLine = store.NoticeLine

// withMoment gives n the moment its text names where it says store.MomentMark: the page puts the moment there in
// the Date and time style. HOPS never writes the time in the words itself (review R1, round 3).
func withMoment(n notice, at time.Time) notice {
	n.At = hopstime.Stamp(at)
	n.AtText = store.MomentMark
	return n
}

// noticeGoneText is the refusal for a notice that is already gone (or never
// was): it never names the notice's id.
const noticeGoneText = "That notice is already gone. Reload the page."

// noticeTileSizesPrefix starts the id of the tile-size notice. The
// rest is a hash of its text, so a later import's tiles get a fresh notice
// even after an earlier one was dismissed.
const noticeTileSizesPrefix = "tile-sizes-medium-"

// sizeNoteState lists, for this process, the tiles whose unknown v2 size was
// set to Medium by the start-up migration or an import, until the notice
// naming them is dismissed.
type sizeNoteState struct {
	mu    sync.Mutex
	items []string
	// prefix and lead, when set, make this list another one-time notice (its id prefix, and the words
	// before the list for how many it lists); unset, it is the tile-size notice.
	prefix string
	lead   func(n int) string
	// tail, when set, is the words after the list for how many it lists (without the closing full stop); unset,
	// the list ends the notice.
	tail func(n int) string
	// unsaved is why the list could not be saved to armed_notices (empty when
	// it was, or was never tried): the notice then says so.
	unsaved string
	// retried: a list that couldn't be saved is worked out again at the next
	// start (the stored-keys check), so its notice says that instead.
	retried bool
}

func (s *sizeNoteState) add(items ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, items...)
}

// notice returns the current tile-size notice, or false when there is none.
func (s *sizeNoteState) notice() (notice, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return notice{}, false
	}
	lead, tail, prefix := s.lead, s.tail, s.prefix
	if prefix == "" {
		lead, tail, prefix = tileSizesLead, tileSizesTail, noticeTileSizesPrefix
	}
	text := lead(len(s.items)) + strings.Join(s.items, "; ") + "."
	if tail != nil {
		text += " " + tail(len(s.items)) + "."
	}
	h := fnv.New32a()
	h.Write([]byte(text)) // #nosec G104 -- hash.Hash.Write never returns an error
	n := notice{ID: fmt.Sprintf("%s%08x", prefix, h.Sum32()), Text: text}
	if s.unsaved != "" {
		if s.retried {
			n.Text += " (This notice could not be saved: " + s.unsaved + ". HOPS checks again and shows it when it next starts.)"
		} else {
			n.Text += " (This notice could not be saved, so it will not be shown again after a restart: " + s.unsaved + ")"
		}
		n.Level = "warning"
	}
	return n, true
}

// tileSizesLead and tileSizesTail are THE words around n tiles whose size HOPS didn't know: the start-up notice and
// the import result (review 3.6c list r6, R6-8; r7, R7-9: one wording, one order). The tail has no closing full stop.
func tileSizesLead(n int) string {
	return counted.Words(n, "tile had a size HOPS doesn't know and is now Medium: ",
		"tiles had a size HOPS doesn't know and are now Medium: ")
}

func tileSizesTail(n int) string {
	how := "To change one"
	if n == 1 {
		how = "To change it"
	}
	return how + ": open its dashboard, click the pencil in the top bar, then the tile's pencil, and choose a size"
}

// grownLead is the start-up "folders made bigger" notice's words before its n folders: counted, concise, and how
// much it matters ("Nothing to do"), in the upgrade list's own order (store.ChangeFolderGrown: "was slightly too …
// for HOPS 3.2, so it is now a little …"; review 3.6c list r6, R6-2; r7, R7-8).
func grownLead(n int) string {
	if n == 1 {
		return "1 folder was slightly too small for HOPS 3.2, so it is now a little bigger. Nothing was lost. Nothing " +
			"to do, but you may want to look at its tab and tidy it: "
	}
	return counted.Text(n) + " folders were slightly too small for HOPS 3.2, so they are now a little bigger. " +
		"Nothing was lost. Nothing to do, but you may want to look at their tabs and tidy them: "
}

// isCurrent reports whether id is the current tile-size notice.
func (s *sizeNoteState) isCurrent(id string) bool {
	n, ok := s.notice()
	return ok && n.ID == id
}

// clearIf drops the listed tiles when id is still their notice (dismissed).
func (s *sizeNoteState) clearIf(id string) {
	if s.isCurrent(id) {
		s.mu.Lock()
		s.items, s.unsaved = nil, ""
		s.mu.Unlock()
	}
}

// noticeFoldersGrownPrefix starts the id of the notice naming the folders the
// move to 3.2 made bigger (ruling E): a hash of its text follows.
const noticeFoldersGrownPrefix = "folders-made-bigger-"

// grownNoteItems describes each folder the layout upgrade made bigger, with its dashboard and tab from doc, in the
// upgrade list's words (store.GrownWords): never grid numbers or a dashboard's id (review 3.6c list r5, R5-4).
func grownNoteItems(grown []configdoc.FolderGrowth, doc configdoc.Obj) []string {
	dashes := storedDashboards(doc)
	out := make([]string, 0, len(grown))
	for _, g := range grown {
		_, bigger := store.GrownWords(g.OldW, g.OldH, g.NewW, g.NewH)
		w := "the folder " + quotedName(g.FolderName)
		if d, ok := dashes[g.DashboardID]; ok {
			w += " on dashboard " + quotedName(dashboardLabel(d))
			if tab := tabNameOf(d, g.TabID); tab != "" {
				w += ", tab " + quotedName(tab)
			}
		}
		out = append(out, w+", now a little "+bigger+movedPart(g.Moved))
	}
	return out
}

// movedPart is what a folder made bigger pushed down, in the upgrade list's words (store.MovedWords; review 3.6c
// list r6, R6-1): ", and the tile "Router" moved down to make room", or "" when nothing moved.
func movedPart(moved []configdoc.MovedItem) string {
	if len(moved) == 0 {
		return ""
	}
	return ", and " + store.MovedWords(moved) + " moved down to make room"
}

// grownFolderLine is an import's line for a folder it made bigger, in the upgrade list's words
// (store.GrownWords; review 3.6c list r5, R5-4): where it is, what changed, and that there is nothing to do.
func grownFolderLine(dash configdoc.Obj, g configdoc.FolderGrowth) string {
	short, bigger := store.GrownWords(g.OldW, g.OldH, g.NewW, g.NewH)
	where := "Dashboard " + quotedName(dashboardLabel(dash))
	tab := tabNameOf(dash, g.TabID)
	if tab == "" {
		tab = g.TabName // the import gave the tab a new id after the folder grew
	}
	if tab != "" {
		where += ", tab " + quotedName(tab)
	}
	return where + ": the folder " + quotedName(g.FolderName) + " was slightly too " + short + " for HOPS 3.2, so it is now a " +
		"little " + bigger + movedPart(g.Moved) + ". Nothing was lost. Nothing to do, but you may want to look at its tab and tidy it."
}

// tabNameOf is the name of dashboard d's tab with id ("" when there is none).
func tabNameOf(d configdoc.Obj, id string) string {
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		if tm, _ := t.(configdoc.Obj); tm != nil && tm["id"] == id {
			name, _ := tm["name"].(string)
			return configdoc.Untitled(name)
		}
	}
	return ""
}

// quotedName is a name in double quotes, "Untitled" when it has none.
func quotedName(name string) string {
	return fmt.Sprintf("%q", configdoc.Untitled(name))
}

// armList stores list s's current notice in armed_notices (kept until it is
// dismissed, across restarts) and empties s. If the write fails the list stays
// in memory, still shown this run, and its notice says it could not be saved
// (never log-only).
func (r *Router) armList(s *sizeNoteState) {
	s.mu.Lock()
	s.unsaved = "" // the notice saved is the plain text
	s.mu.Unlock()
	n, ok := s.notice()
	if !ok {
		return
	}
	if _, err := r.db.Exec(`INSERT OR IGNORE INTO armed_notices (id, text) VALUES (?, ?)`, n.ID, n.Text); err != nil {
		slog.Error("notices: cannot save a one-time notice; it is shown until this process stops", "component", "api", "notice", n.ID, "error", err)
		s.mu.Lock()
		s.unsaved = plainerr.Reason(err) // plain words; the raw error is in the log above
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	s.items = nil
	s.mu.Unlock()
}

// armedNotices are the saved one-time notices not yet dismissed. A read
// failure is itself a notice (never silent).
func (r *Router) armedNotices() []notice {
	unreadable := func(err error) notice {
		slog.Error("notices: cannot read saved notices", "component", "api", "error", err)
		return notice{ID: "armed-notices-unreadable", Level: "warning", Sticky: true, Text: plainFailure("HOPS couldn't read its saved notices, so some may be missing", err)}
	}
	rows, err := r.db.Query(`SELECT id, text FROM armed_notices ORDER BY created_at, id`)
	if err != nil {
		return []notice{unreadable(err)}
	}
	defer rows.Close()
	var out []notice
	var readErr error // the first saved notice that could not be read (said once: one id)
	for rows.Next() {
		var n notice
		if err := rows.Scan(&n.ID, &n.Text); err != nil {
			// The rest are still shown; the one that cannot be read is said.
			if readErr == nil {
				readErr = err
			}
			continue
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil && readErr == nil {
		readErr = err
	}
	if readErr != nil {
		out = append(out, unreadable(readErr))
	}
	return out
}

// isArmed reports whether id is a saved one-time notice. err is set when the
// saved notices couldn't be read: that is not "not armed" (Task 162, L4).
func (r *Router) isArmed(id string) (bool, error) {
	var one int
	switch err := r.db.QueryRow(`SELECT 1 FROM armed_notices WHERE id = ?`, id).Scan(&one); {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, err
	}
}

// sizeNoteItems describes each normalised tile for the notice, naming its
// dashboard from doc (by id; the id itself when it is not found).
func sizeNoteItems(changes []configdoc.SizeChange, doc configdoc.Obj) []string {
	names := map[string]string{}
	for id, d := range storedDashboards(doc) {
		names[id] = dashboardLabel(d)
	}
	out := make([]string, 0, len(changes))
	for _, sc := range changes {
		// Named as the admin sees it (never an id); the old size only when it is one they could have seen, a word
		// ("custom"), never a stored number (review 3.6c list r5, R5-7).
		w := quotedName(sc.TileName)
		if dash, ok := names[sc.DashboardID]; ok {
			w += " on dashboard " + quotedName(dash)
		}
		if old, ok := sc.OldSize.(string); ok && strings.TrimSpace(old) != "" {
			w += fmt.Sprintf(" (was %q)", old)
		}
		out = append(out, w)
	}
	return out
}

// noticeIDPattern bounds a notice id taken from a URL.
var noticeIDPattern = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// noticeState holds the dismissed notice ids for this process: loaded from
// dismissed_notices at startup and kept current by dismissals. The notices themselves are computed per GET
// /api/config from the current config, so they never go stale.
type noticeState struct {
	mu        sync.Mutex
	loaded    bool // false until the table has been read successfully
	dismissed map[string]bool
	loadErr   bool // a load failure was already logged (log once, retry quietly)
}

// load reads dismissed_notices into memory. It reports
// whether they are loaded; while they aren't, every notice is shown (an extra
// notice is visible and harmless; a hidden one is silent) and the next GET
// retries.
func (s *noticeState) load(db *sql.DB) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded {
		return true
	}
	ids, err := readIDs(db, `SELECT id FROM dismissed_notices`)
	if err != nil {
		if !s.loadErr {
			slog.Error("notices: cannot read dismissed notices; showing all until it succeeds",
				"component", "api", "error", err)
			s.loadErr = true
		}
		return false
	}
	if s.loadErr {
		slog.Info("notices: dismissed notices read", "component", "api")
	}
	for id := range s.dismissed { // dismissed meanwhile in this process
		ids[id] = true
	}
	s.dismissed, s.loaded, s.loadErr = ids, true, false
	return true
}

func readIDs(db *sql.DB, query string) (map[string]bool, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func (s *noticeState) isDismissed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dismissed[id]
}

func (s *noticeState) dismiss(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dismissed == nil {
		s.dismissed = map[string]bool{}
	}
	s.dismissed[id] = true
}

// currentNotices is the notices for GET /api/config, computed from stored
// (the document the handler just loaded), leaving out dismissed ones.
func (r *Router) currentNotices(stored configdoc.Obj) []notice {
	var out []notice
	if n, ok := r.sampleNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.sampleAddNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.iconSetsNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.iconSetCategoriesNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.bgRenameNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.bgUploadsClashNotice(); ok {
		out = append(out, n)
	}
	out = append(out, r.removedNotices()...) // Task 195: what the one-time copy of outside pictures did
	if n, ok := r.storedKeysProblemNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.listenFallbackNotice(); ok {
		out = append(out, n)
	}
	if n, ok := r.sizeNotes.notice(); ok {
		out = append(out, n)
	}
	if n, ok := r.v2Notes.notice(); ok {
		out = append(out, n)
	}
	if n, ok := r.grownNotes.notice(); ok {
		out = append(out, n)
	}
	if n, ok := r.keyNotes.notice(); ok { // only when it couldn't be saved (armList keeps it in memory)
		out = append(out, n)
	}
	out = append(out, r.armedNotices()...)
	out = append(out, r.dashboardOverrideNotices(stored)...)
	if !r.notices.load(r.db) { // retries if the startup read failed
		// Every notice is shown meanwhile; the admin is told why hidden ones came back (Task 162, L5).
		out = append(out, notice{
			ID:     "dismissed-notices-unreadable",
			Text:   "HOPS couldn't read which notices you hid, so notices you hid may show again. This goes once HOPS can read them. " + plainerr.ReloadAgain,
			Level:  "warning",
			Sticky: true,
			Link:   logsPageLink,
		})
	}
	if len(out) == 0 {
		return out
	}
	kept := out[:0]
	for _, n := range out {
		// A sticky notice is never hidden by a dismissal: it goes when its cause is fixed.
		if n.Sticky || !r.notices.isDismissed(n.ID) {
			kept = append(kept, n)
		}
	}
	return kept
}

// handleNotices serves POST /api/notices/{id}/dismiss (protected: auth +
// CSRF). The dismissal is stored, so the notice stays gone after a restart.
func (r *Router) handleNotices(w http.ResponseWriter, req *http.Request) {
	rest := strings.TrimPrefix(req.URL.Path, "/api/notices/")
	id, action, ok := strings.Cut(rest, "/")
	if ok && action == "report" && req.Method == http.MethodGet && noticeIDPattern.MatchString(id) {
		r.serveReport(w, req, id) // a report's Download (round 29)
		return
	}
	if !ok || action != "dismiss" {
		writeJSONError(w, "That's no longer on HOPS. Reload the page.", http.StatusNotFound)
		return
	}
	if req.Method != http.MethodPost {
		writeJSONError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !noticeIDPattern.MatchString(id) {
		writeJSONError(w, noticeGoneText, http.StatusBadRequest)
		return
	}
	if r.storeDB != nil {
		// The new tables (phase 3.6c): a stored notice's row is deleted; the rest are facts, sticky, with no Dismiss.
		if !r.dismissStored(w, req, id) {
			writeJSONError(w, noticeGoneText, http.StatusNotFound)
		}
		return
	}
	// The tile-size notice is one-time: dismissing it clears its list.
	if kind, ok := dismissibleBackupNotice(id); ok {
		// Reports of what happened (backups deleted for the ceiling, a restore
		// that couldn't be applied): kept across restarts until dismissed.
		if !r.backupManager.DismissProblem(kind) {
			writeJSONError(w, noticeGoneText, http.StatusNotFound)
			return
		}
		writeJSONSuccess(w)
		return
	}
	if isBackupNoticeID(id) {
		writeJSONError(w, "This notice stays until the backup problem is fixed: see Settings › Backups.", http.StatusConflict)
		return
	}
	known := r.isRemovedNotice(id) || r.isPictureNote(id) || r.sizeNotes.isCurrent(id) || r.v2Notes.isCurrent(id) || r.grownNotes.isCurrent(id) || r.keyNotes.isCurrent(id)
	armed, armedErr := r.isArmed(id)
	if armedErr != nil {
		if !known {
			// Can't tell whether it is one: never "That's no longer on HOPS" for a read failure.
			writePlainErrorNext(w, http.StatusInternalServerError, "Couldn't hide the notice: HOPS couldn't read its saved notices",
				plainerr.TryAgain, armedErr, "notice", id)
			return
		}
		slog.Error("notices: cannot read the saved notices; hiding a known one anyway", "component", "api", "notice", id, "error", armedErr)
	}
	if !known && !armed {
		writeJSONError(w, noticeGoneText, http.StatusNotFound)
		return
	}
	if _, err := r.db.Exec(`INSERT OR IGNORE INTO dismissed_notices (id) VALUES (?)`, id); err != nil {
		slog.Error("notices: cannot store dismissal", "component", "api", "notice", id, "error", err)
		writeJSONError(w, plainFailureNext("Couldn't hide the notice", err, plainerr.TryAgain), http.StatusInternalServerError)
		return
	}
	r.notices.dismiss(id)
	r.noticeDismissed(id) // Task 195: a copy-only pass's record goes with its notice
	if armed {
		if _, err := r.db.Exec(`DELETE FROM armed_notices WHERE id = ?`, id); err != nil {
			// Dismissed (stored above), so it is not shown again; the row is only left behind.
			slog.Error("notices: cannot remove a dismissed saved notice", "component", "api", "notice", id, "error", err)
		}
	}
	r.sizeNotes.clearIf(id)
	r.v2Notes.clearIf(id)
	r.grownNotes.clearIf(id)
	r.keyNotes.clearIf(id)
	writeJSONSuccess(w)
}

// dashboardsLink is Settings › Dashboards, where each dashboard's Edit dashboard dialog opens.
var dashboardsLink = &noticeLink{Href: "/settings/dashboards", Label: "Settings › Dashboards"}

// dashboardOverrideNotices: one sticky notice per dashboard with a stored
// setting HOPS can't use (configdoc.InvalidOverrides), so the global value
// applying instead is said, never only logged (Task 162, M4). It goes once a
// valid value is saved.
func (r *Router) dashboardOverrideNotices(stored configdoc.Obj) []notice {
	if r.settings == nil {
		return nil
	}
	var out []notice
	list, _ := stored["dashboards"].([]any)
	for _, raw := range list {
		d, ok := raw.(configdoc.Obj)
		if !ok {
			continue
		}
		bad := configdoc.InvalidOverrides(r.settings, d)
		if len(bad) == 0 {
			continue
		}
		id, _ := d["id"].(string)
		name, _ := d["name"].(string)
		var parts []string
		for _, b := range bad {
			if b.Key == "" {
				parts = append(parts, "its settings can't be read, so HOPS uses the global settings for it")
				continue
			}
			parts = append(parts, fmt.Sprintf("its \"%s\" setting (%s) isn't allowed any more, so HOPS uses the global value (%s)", b.Label, b.Stored, b.Global))
		}
		out = append(out, notice{
			ID: "dashboard-settings-invalid-" + id,
			Text: fmt.Sprintf("Dashboard \"%s\": %s. To fix it: in Settings › Dashboards, click the pencil (Edit dashboard) beside \"%s\", "+
				"open its Settings tab and save a new value.", name, strings.Join(parts, "; "), name),
			Level:  "warning",
			Sticky: true,
			Link:   dashboardsLink,
		})
	}
	return out
}
