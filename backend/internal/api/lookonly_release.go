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

func (r *Router) lookOnlyRefusal(*http.Request) *apiError { return nil }

func (r *Router) lookOnlyNotice() (notice, bool) { return notice{}, false }

func lookOnlyLine(*config.Config) string { return "" }
