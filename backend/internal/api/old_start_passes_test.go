package api

import (
	"log/slog"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// runOldStartPasses runs, for the tests of the old code's own areas still in the tree, the start-up passes
// NewRouter ran over the old database before phase 3.12 b4a (dismissed notices, the 3.2 background category rename,
// icon leftovers and adoption, the one-time copy of outside pictures, stored keys, the old migration's notices, the
// old check at start). HOPS itself no longer runs them (TestNewRouterRunsNoOldStartPasses): the tables have their
// own. Goes with the old code (phase 3.12 b5).
func runOldStartPasses(r *Router, migration configdoc.MigrationResult) {
	// As they were gated before: not on the switch's copy (the look-only preview, dev builds).
	if tablesHoldData(r.config) {
		return
	}
	r.notices.load(r.db)
	if err := r.renameUploadedBackgroundCategory(); err != nil {
		r.bgRenameErr = err
	}
	r.sweepIconLeftovers()
	r.adoptOrphanIcons()
	if !migration.Failed {
		r.outsidePicturesAtStart()
		r.storedKeysOnce()
	}
	if len(migration.SizeChanges) > 0 {
		doc, err := configdoc.Load(r.db)
		if err != nil {
			slog.Error("test: cannot read config to name normalised tiles' dashboards", "error", err)
		}
		r.sizeNotes.add(sizeNoteItems(migration.SizeChanges, doc)...)
		r.armList(&r.sizeNotes)
	}
	r.v2Notes.set(v2GlobalLines(migration.V2Globals, v2FromUpgrade()))
	if len(migration.LayoutUpgrade.FoldersGrown) > 0 {
		doc, err := configdoc.Load(r.db)
		if err != nil {
			slog.Error("test: cannot read config to name the folders made bigger", "error", err)
		}
		r.grownNotes.add(grownNoteItems(migration.LayoutUpgrade.FoldersGrown, doc)...)
		r.armList(&r.grownNotes)
	}
	r.startDatabaseCheck()
}
