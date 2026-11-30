//go:build dev

package store

// keepOldFiles is the batch-3 switch's part in the upgrade (controller, 2026-11-30; dev builds only): while
// HOPS's areas move over to the new tables one phase at a time, the areas not yet switched still run on a copy
// of the old database (hops-old.db) and read the old files in the data folder, so the upgrade doesn't remove
// them. Removed at phase 3.12, with the switch.
var keepOldFiles = true // a variable only so the store's own tests can check the release behaviour too
