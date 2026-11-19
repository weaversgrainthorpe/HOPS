//go:build dev || partycycle

package api

// partyCycle: the owner's internal builds (hops-staging, built by scripts/deploy-local.sh --dev-only with
// -tags partycycle, and local -tags dev servers) show the party themes (the edit-mode logo easter
// egg) in order, one per party, so every theme can be checked. GET /api/config says so
// (`partyCycle: true`). Release builds have neither tag: partycycle_off.go, no flag, a random theme.
const partyCycle = true
