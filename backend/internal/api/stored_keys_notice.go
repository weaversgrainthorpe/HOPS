package api

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Task 166 fix round (owner, 2026-11-25): addresses an import brought in before HOPS stripped keys may
// still hold a password or key, which every viewer of the dashboard can see. Once, when HOPS starts
// after the update, they are listed in one admin notice (kept until dismissed: armed_notices), by tile
// and dashboard name, never the key, with exactly how to edit one. Nothing is changed by itself: HOPS
// can't tell an imported link from one typed by hand. The check is the import's own
// (configdoc.StripURLSecrets: logbuf.IsSensitiveParam). Done once: once_markers "stored-address-keys".

const storedKeysMarker = "stored-address-keys"

// noticeStoredKeysPrefix starts the id of that notice (a hash of its text follows).
const noticeStoredKeysPrefix = "addresses-with-keys-"

// noticeStoredKeysUnchecked is the warning when the check couldn't run (it runs again at the next start).
const noticeStoredKeysUnchecked = "addresses-with-keys-unchecked"

// tileDialogHow is THE words for opening a tile's dialog (tenet 12: the import result and this notice).
const tileDialogHow = "open the dashboard, click the pencil in the top bar, then the tile's own pencil to open its dialog"

var storedKeysLead = "Some tiles' addresses, brought in by an import before this version of HOPS, hold a password or key, " +
	"which everyone who can see the dashboard can read. HOPS hasn't changed them. To take one out: " + tileDialogHow +
	", remove the password (the name:password@ part) or the key (the part after \"?\" that holds it) from Address or Away address, and click Save. The tiles: "

// storedKeyItems lists each tile in doc whose address or away address holds a password or key.
func storedKeyItems(doc configdoc.Obj) []string {
	var out []string
	configdoc.Walk(doc, func(dash, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "folder" {
			return true
		}
		var which []string
		if s, ok := n["url"].(string); ok {
			if _, has := configdoc.StripURLSecrets(s); has {
				which = append(which, "its address")
			}
		}
		if s, ok := n[configdoc.AwayURLKey].(string); ok {
			if _, has := configdoc.StripURLSecrets(s); has {
				which = append(which, "its away address")
			}
		}
		if len(which) > 0 {
			name := strings.TrimSpace(fmt.Sprint(n["name"]))
			if name == "" || name == "<nil>" {
				name = "(no name)"
			}
			// The name itself could be an address (an older import named a link after it): masked too.
			out = append(out, fmt.Sprintf("%q on dashboard %q (%s)", trunc(configdoc.MaskURLSecrets(name), 80), trunc(dashboardLabel(dash), 80), strings.Join(which, " and ")))
		}
		return true
	})
	return out
}

// storedKeysOnce runs the check once (NewRouter, after the update's other steps). A failure to read, or
// a notice that couldn't be saved, leaves it not done: it runs again at the next start, and the page says
// so. A failure to mark it done is logged (the notice keeps its id, so a dismissed one stays dismissed).
func (r *Router) storedKeysOnce() {
	var state string
	err := r.db.QueryRow("SELECT state FROM once_markers WHERE name = ?", storedKeysMarker).Scan(&state)
	if err == nil {
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		slog.Error("stored address keys: couldn't read whether the check ran", "component", "import", "error", err)
		r.storedKeysProblem = plainFailure("HOPS couldn't check your tiles' addresses for a password or key when it started", err)
		return
	}
	doc, err := configdoc.Load(r.db)
	if err != nil {
		slog.Error("stored address keys: couldn't read the dashboards", "component", "import", "error", err)
		r.storedKeysProblem = plainFailure("HOPS couldn't check your tiles' addresses for a password or key when it started", err)
		return
	}
	if items := storedKeyItems(doc); len(items) > 0 {
		r.keyNotes.prefix, r.keyNotes.lead, r.keyNotes.retried = noticeStoredKeysPrefix, func(int) string { return storedKeysLead }, true
		r.keyNotes.add(items...)
		r.armList(&r.keyNotes) // kept until dismissed, across restarts
		r.keyNotes.mu.Lock()
		unsaved := r.keyNotes.unsaved
		r.keyNotes.mu.Unlock()
		if unsaved != "" {
			// Shown this run, saying so; not marked done, so the check runs and saves it at the next start.
			slog.Error("stored address keys: the notice couldn't be saved; the check runs again at the next start", "component", "import")
			return
		}
	}
	if _, err := r.db.Exec("INSERT OR REPLACE INTO once_markers (name, state, updated_at) VALUES (?, 'done', "+hopstime.SQLNow+")", storedKeysMarker); err != nil {
		slog.Error("stored address keys: couldn't record that the check ran; it runs again at the next start", "component", "import", "error", err)
	}
}

// storedKeysProblemNotice is the warning when the check couldn't run.
func (r *Router) storedKeysProblemNotice() (notice, bool) {
	if r.storedKeysProblem == "" {
		return notice{}, false
	}
	return notice{ID: noticeStoredKeysUnchecked, Level: "warning", Sticky: true,
		Text: r.storedKeysProblem + ". It tries again when HOPS next starts; if this stays, see Settings › Logs."}, true
}
