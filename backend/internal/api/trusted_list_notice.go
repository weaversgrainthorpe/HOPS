package api

// trustedListNotice is the sticky admin notice for a saved Trusted proxy addresses list that couldn't be
// read at start (R2): HOPS then trusts no proxy, so behind a reverse proxy every visitor looks like the
// proxy's own address (sign-in limits included) until the list is saved again.
func (r *Router) trustedListNotice() (notice, bool) {
	if !r.trustedListBad {
		return notice{}, false
	}
	return notice{
		ID: "trusted-proxies-unreadable",
		Text: "The saved trusted proxy list couldn't be read, so HOPS trusts no proxy until it is saved again. " +
			"Open Settings › Global settings › Sign-in & security, check Trusted proxy addresses, click Save, then restart HOPS.",
		Level:  "warning",
		Sticky: true,
	}, true
}
