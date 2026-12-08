//go:build !dev

package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// lookOnlyChecks: a build without the dev tag has no look-only preview, so its status checks run as set.
func lookOnlyChecks(*config.Config, *status.Checker) {}

// reworkStart, in a build without the dev tag, runs nothing new (controller, 2026-11-30, Q3): while the data
// rework's batch 3 is unfinished (until phase 3.12), such a build shows the start-up page saying it can't run
// yet, and serves nothing else. It never opens the database. Removed at phase 3.12, when start-up runs the
// upgrade in every build.
func reworkStart(cfg *config.Config) (*sql.DB, api.UpgradeOutcome, restoreAtStart, bool) {
	unsafe := reworkNotFinished(cfg.DataDir)
	slog.Error("refusing to start", "component", "upgrade", "error", unsafe.Msg)
	runSafeMode(cfg, unsafe)
	return nil, api.UpgradeOutcome{}, restoreAtStart{}, false
}

// slowStepAhead, in a build without the dev tag, is "": such a build runs no start-up step before it serves (it
// shows the can't-run-yet page at once), so it never shows the "HOPS is updating" page. Removed at phase 3.12 with
// reworkStart, when every build runs the dev build's.
func slowStepAhead(context.Context, string, string) string { return "" }

// resetPasswordDB is the database `hops reset-password` changes: hops.db (a build without the dev tag has no
// switch).
func resetPasswordDB(dataDir string) (string, error) { return filepath.Join(dataDir, "hops.db"), nil }

// releasesPage is where HOPS's releases are downloaded.
const releasesPage = "https://github.com/weaversgrainthorpe/HOPS/releases"

// reworkNotFinished is that page.
func reworkNotFinished(dataDir string) *database.UnsafeStartError {
	var files []string
	if db := filepath.Join(dataDir, "hops.db"); exists(db) {
		files = []string{db}
	}
	return &database.UnsafeStartError{
		Msg:   "this build of HOPS can't run yet: the change to how it stores your data isn't finished",
		Lead:  "This build of HOPS can't run yet: the change to how it stores your data isn't finished. HOPS didn't open or change your data.",
		Files: files,
		Steps: []string{"1. Stop this build, then start the release of HOPS you had before on this data folder (download it from " +
			releasesPage + " if you no longer have it): your data is as it left it."},
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
