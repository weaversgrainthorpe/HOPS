package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// runOldStartPasses runs, for the tests of the old code's own areas still in the tree, the start-up pass NewRouter
// ran over the old database before phase 3.12 b4a that is still in the tree: the old check at start (the old
// backups and database check, phase 3.12 b5d). HOPS itself no longer runs it (TestNewRouterRunsNoOldStartPasses):
// the tables have their own. Goes with the old code (phase 3.12 b5).
func runOldStartPasses(r *Router, _ configdoc.MigrationResult) {
	r.startDatabaseCheck()
}
