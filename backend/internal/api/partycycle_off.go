//go:build !dev && !partycycle

package api

// partyCycle is off in every release build (no dev or partycycle tag): GET /api/config carries no
// partyCycle flag, and each party picks its theme at random. See partycycle_on.go.
const partyCycle = false
