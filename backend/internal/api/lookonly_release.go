//go:build !dev

package api

import (
	"net/http"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
)

// A build without the dev tag has no batch-3 switch, so no look-only preview (lookonly_dev.go). Removed at
// phase 3.12, with the switch.

// LookOnly is never true here.
func LookOnly(*config.Config) bool { return false }

// tablesHoldData is never true here: a release build has no switch to the new tables yet (phase 3.12).
func tablesHoldData(*config.Config) bool { return false }

func (r *Router) lookOnlyRefusal(*http.Request) *apiError { return nil }

func (r *Router) lookOnlyFetchRefusal() *apiError { return nil }

func (r *Router) lookOnlyNotice() (notice, bool) { return notice{}, false }

func lookOnlyLine(*config.Config) string { return "" }

func lookOnlyStatus(*config.Config) string { return "" }

func lookOnlyDeadLinks(*config.Config) string { return "" }

// oldDocWriteText: a release build never holds the dashboards in the new tables yet, so never refuses this.
const oldDocWriteText = "Nothing was changed: HOPS keeps your dashboards somewhere else now. Reload the page."
