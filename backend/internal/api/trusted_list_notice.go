package api

// trustedListNotice is the sticky admin notice for a saved Trusted proxy addresses list with an address
// HOPS couldn't read at start (R2: one HOPS didn't write): HOPS doesn't trust that one, so behind that proxy
// every visitor looks like the proxy's own address (sign-in limits included) until the list is saved again.
func (r *Router) trustedListNotice() (notice, bool) {
	if !r.trustedListBad {
		return notice{}, false
	}
	return notice{
		ID: "trusted-proxies-unreadable",
		// What that does to the admin (review 3.6c list r7, R7-10), and where to put it right.
		Text: "A saved trusted proxy address couldn't be read, so HOPS doesn't trust that proxy: everyone who reaches HOPS " +
			"through it looks like the proxy itself, and the sign-in limits count them all as one. Open Settings › Global " +
			"settings › Sign-in & security, check Trusted proxy addresses, click Save, then " + restartHow + ".",
		Level:  "warning",
		Sticky: true,
	}, true
}
