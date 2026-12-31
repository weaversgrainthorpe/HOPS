package api

import (
	"fmt"
	"net/http"
	"net/netip"
)

const (
	// defaultBodyCap is the request-body limit of every route that does not
	// name its own in ownBodyCap.
	defaultBodyCap int64 = 1 << 20
	// loginBodyCap bounds the sign-in and change-password bodies.
	loginBodyCap int64 = 4 << 10
)

// ownBodyCap lists the routes that take more than defaultBodyCap and enforce
// a limit of their own inside the handler. Router.handle leaves these
// unwrapped; every other route is wrapped in capBody(defaultBodyCap, ...).
var ownBodyCap = map[string]string{
	"/api/dashboards":                   "a whole dashboard (Save as a new dashboard) up to 16 MiB, a name and an address up to 1 MiB (dashboard_v3.go)",
	"/api/dashboards/":                  "PUT and transfer up to 16 MiB, undo up to 32 MiB (dashboard_v3.go, dashboard_handlers.go)",
	"/api/config/import":                "limited by the upload.max_bytes_import setting (upload_limits.go)",
	"/api/backups/":                     "backup upload limited by the upload.max_bytes_backup setting (upload_limits.go)",
	"/api/icons/upload":                 "limited by the upload.max_bytes_icon setting (upload_limits.go)",
	"/api/icons/found":                  "a data: address of up to the upload.max_bytes_icon setting (pictures_tables.go readDataBody)",
	"/api/icons/from-address":           "a data: address of up to the upload.max_bytes_icon setting (pictures_tables.go readDataBody)",
	"/api/backgrounds":                  "limited by the upload.max_bytes_background setting (upload_limits.go)",
	"/api/icons/replace-picture/":       "limited by the upload.max_bytes_icon setting (upload_limits.go)",
	"/api/backgrounds/replace-picture/": "limited by the upload.max_bytes_background setting (upload_limits.go)",
	"/api/backgrounds/from-address":     "a data: address of up to the upload.max_bytes_background setting (pictures_tables.go readDataBody)",
	"/api/helpers/report":               "its own 1 MiB limit and its report-too-large code (helpers_link.go)",
	"/api/discovery/scan/file":          "limited by the upload.max_bytes_import setting (file_sites_handlers.go's readUploadedFile)",
}

// capBody refuses a request whose declared length is over limit at once, and
// bounds the body of every other request, so an unbounded stream is cut off
// with a visible error instead of being read whole.
func capBody(limit int64, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.ContentLength > limit {
			writeJSONError(w, bodyTooLargeText(limit), http.StatusRequestEntityTooLarge)
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, limit)
		h(w, req)
	}
}

func bodyTooLargeText(limit int64) string {
	if limit >= 1<<20 && limit%(1<<20) == 0 {
		return fmt.Sprintf("That's more than HOPS accepts in one go (%d MB). Make it smaller (fewer tiles, icons or backgrounds) and try again.", limit>>20)
	}
	return fmt.Sprintf("That's more than HOPS accepts in one go (%d KB). Make it smaller and try again.", limit>>10)
}

// clientBucket is the rate-limit key for a client address. An IPv6 client
// owns a whole /64, so its bucket is that prefix; anything else (an IPv4
// address, a v4-mapped one, a helper id) is keyed by itself.
func clientBucket(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	return netip.PrefixFrom(a, 64).Masked().String()
}
