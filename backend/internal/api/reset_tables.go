package api

import (
	"errors"
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The factory reset (USER_GUIDE "Factory reset"): POST /api/config/reset answers from
// store.BackupService.FactoryReset. Refused while any dashboard is being edited
// (anyEditLeaseRefusal, naming it from the tables), before anything is done; then the pinned safety backup, and if it
// can't be made nothing is reset; then every dashboard goes and Sample 3.2 and Admin tools 3.2 come back. Over a
// damaged database a copy of it is kept aside instead of the backup, and once the reset is done HOPS makes new
// secret keys and signs everyone out, so the ones in that copy no longer work; the answer says so first
// (resetWarning), and the notice of the kept copy says it too.

func (r *Router) handleResetTables(w http.ResponseWriter, req *http.Request) {
	lease := leaseTokenOf(req)
	done, err := r.backups.FactoryReset(req.Context(), store.FactoryResetOptions{BeingEdited: func() error {
		if le := r.anyEditLeaseRefusal("Nothing was reset: ", lease); le != nil {
			return le
		}
		return nil
	}})
	r.helperRuns.TilesChanged()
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
		// The keys first, then the notice that lasts (the copy is listed on Settings › Backups, with Download and
		// Delete), which says whether the copy's keys still work, as the answer does (review B, M5). A notice that
		// can't be raised is logged: the answer and the page's list still say the copy is there.
		words, renewed := r.renewKeysAfterDamagedCopy()
		if err := store.RaiseNotice(req.Context(), r.storeDB, damagedCopyNotice(done, renewed)); err != nil {
			logRaw("factory reset: couldn't raise the notice of the kept damaged copy", err)
		}
		answer["resetWarning"] = words
	}
	writeJSON(w, answer)
}

// damagedCopyNotice is the lasting notice of the damaged database's copy a factory reset kept aside: whether HOPS made
// new secret keys after it (keysRenewed), and that the copy may not be whole, when it may not.
func damagedCopyNotice(done *store.FactoryResetDone, keysRenewed bool) store.NewNotice {
	n := store.NewNotice{Kind: "damaged-copy-kept", Subject: store.DamagedCopyKeysNotRenewed, At: hopstime.NowMillis()}
	if keysRenewed {
		n.Subject = store.DamagedCopyKeysRenewed
	}
	if !done.DamagedCopyWhole {
		n.Items = []store.NoticeItem{{Kind: store.ItemCopyMayNotBeWhole}}
	}
	return n
}
