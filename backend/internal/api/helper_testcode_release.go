//go:build !dev

package api

// Release builds mint pairing codes only for a signed-in admin (POST
// /api/helpers/codes). The dev-only test hook is helper_testcode_dev.go.
func (r *Router) devMintHelperCode() {}
