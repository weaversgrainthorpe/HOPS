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
		Text: "A saved trusted proxy address couldn't be read, so HOPS doesn't trust that proxy until the list is saved again. " +
			"Open Settings › Global settings › Sign-in & security, check Trusted proxy addresses, click Save, then restart HOPS.",
		Level:  "warning",
		Sticky: true,
	}, true
}
