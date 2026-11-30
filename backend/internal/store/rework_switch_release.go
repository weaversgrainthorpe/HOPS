//go:build !dev

package store

// keepOldFiles: a build without the dev tag has no batch-3 switch, so the upgrade removes the old files as the
// listing says (rework_switch_dev.go). Removed at phase 3.12, with the switch.
const keepOldFiles = false
