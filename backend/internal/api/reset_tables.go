package api

import (
	"errors"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The factory reset on the tables (phase 3.9 b10; USER_GUIDE "Factory reset"): POST /api/config/reset answers from
// store.BackupService.FactoryReset when the tables hold the dashboards. Refused while any dashboard is being edited
// (anyEditLeaseRefusal, naming it from the tables), before anything is done; then the pinned safety backup, and if it
// can't be made nothing is reset; then every dashboard goes and Sample 3.2 and Admin tools 3.2 come back. Over a
// damaged database a copy of it is kept aside instead of the backup, and once the reset is done HOPS makes new
// secret keys and signs everyone out, so the ones in that copy no longer work; the answer says so first
// (resetWarning), as the old code's did.

// resetChange: the request is the factory reset (it makes its own safety backup, so HOPS takes no backup before it).
func resetChange(method, path string) bool {
	return method == http.MethodPost && path == "/api/config/reset"
}

func (r *Router) handleResetTables(w http.ResponseWriter, req *http.Request) {
	lease := leaseTokenOf(req)
	done, err := r.backups.FactoryReset(req.Context(), store.FactoryResetOptions{BeingEdited: func() error {
		if le := r.anyEditLeaseRefusal("Nothing was reset: ", lease); le != nil {
			return le
		}
		return nil
	}})
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) {
			writeAPIError(w, ae)
			return
		}
		logRaw("Couldn't do the factory reset", err)
		writeJSONError(w, storePlain(err), http.StatusInternalServerError)
		return
	}
	answer := map[string]any{"success": true, "dashboards": done.Dashboards}
	if done.DamagedCopy != "" {
		// Its own notice, as the old code's reset raised (the copy is listed on Settings › Backups); the keys' words
		// are added to it.
		r.backupManager.NoteDamagedCopyKept(database.FactoryResetReason, done.DamagedCopyWhole)
		answer["resetWarning"] = r.renewKeysAfterDamagedCopy()
	}
	writeJSON(w, answer)
}
