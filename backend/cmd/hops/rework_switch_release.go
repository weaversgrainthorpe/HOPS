//go:build !dev

package main

import (
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/weaversgrainthorpe/HOPS/internal/api"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// reworkStart, in a build without the dev tag, runs nothing new (controller, 2026-11-30, Q3): while the data
// rework's batch 3 is unfinished (until phase 3.12), such a build shows the start-up page saying it can't run
// yet, and serves nothing else. It never opens the database. Removed at phase 3.12, when start-up runs the
// upgrade in every build.
func reworkStart(cfg *config.Config) (string, *sql.DB, api.UpgradeOutcome, bool) {
	unsafe := reworkNotFinished(cfg.DataDir)
	slog.Error("refusing to start", "component", "upgrade", "error", unsafe.Msg)
	runSafeMode(cfg, unsafe)
	return "", nil, api.UpgradeOutcome{}, false
}

// reworkNotFinished is that page.
func reworkNotFinished(dataDir string) *database.UnsafeStartError {
	var files []string
	if db := filepath.Join(dataDir, "hops.db"); exists(db) {
		files = []string{db}
	}
	return &database.UnsafeStartError{
		Msg:   "this build of HOPS can't run yet: its data change isn't finished",
		Lead:  "This build of HOPS can't run yet: its data change isn't finished.",
		Files: files,
		Steps: []string{"1. Start the release of HOPS you had before on this data folder (from HOPS's releases page): your data is as it left it."},
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
