#!/usr/bin/env bash
# The main tests, in one go. CONTRIBUTING.md › Running Tests says what this leaves out.
#
# Stages, in order. It stops at the first that fails:
#   1.  Version drift          (scripts/check-versions.sh)
#   2.  Backend tests          (Go)
#   3.  Frontend type-check    (svelte-check)
#   4.  Frontend unit tests    (vitest)
#   5.  Upgrade safety         (covered by stage 2)
#   6.  Playwright suite       (tests/prerelease — E2E + API contract + boundaries)
set -euo pipefail

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_DIR"
source "$REPO_DIR/scripts/lib/node.sh" || exit 1

start=$(date +%s)
stage() { echo; echo "▸ $*" >&2; }
ok()    { echo "  ✓ $*"; }

stage "1/6  Version alignment"
"$REPO_DIR/scripts/check-versions.sh"

stage "2/6  Backend tests (Go)"
(cd backend && CGO_ENABLED=0 go test -timeout 27m ./...)
(cd backend && CGO_ENABLED=0 go test -tags dev ./internal/api/ -run 'Race')
ok "backend tests"

stage "3/6  Frontend type-check (svelte-check)"
(cd frontend && npm run check)
ok "type-check"

stage "4/6  Frontend unit tests (vitest)"
(cd frontend && npm test)
ok "unit tests"

stage "5/6  Upgrade safety (covered by stage 2 — internal/store)"
ok "see TestOldTablesOfEachReleaseConvert and TestUpgradeKilledAtEachStep in backend/internal/store"

stage "6/6  Pre-release E2E + API contract suite (Playwright)"
# First-run bootstrap: install npm deps + Chromium if missing.
if [[ ! -d "$REPO_DIR/tests/prerelease/node_modules" ]]; then
  echo "  (first run — installing test dependencies)"
  (cd tests/prerelease && npm install)
fi
# chromium_is_there: prints yes or no, and fails if it can't tell. Playwright says where each part of its Chromium
# belongs (this needs no network), and puts a file INSTALLATION_COMPLETE in each part it has finished installing.
chromium_is_there() {
  local plan places place
  plan="$(npx playwright install --dry-run chromium)" || return 1
  places="$(sed -n 's/^ *Install location: *//p' <<<"$plan")"
  if [[ -z "$places" ]]; then
    echo "  ✗ Couldn't tell whether Chromium is on this computer: npx playwright install --dry-run chromium named no folder for it." >&2
    return 1
  fi
  while IFS= read -r place; do
    [[ -f "$place/INSTALLATION_COMPLETE" ]] || { echo no; return 0; }
  done <<<"$places"
  echo yes
}
chromium="$(cd tests/prerelease && chromium_is_there)"
if [[ "$chromium" == yes ]]; then
  echo "  (Chromium for the tests is already on this computer)"
else
  echo "  (Chromium for the tests is not on this computer: downloading it)"
  (cd tests/prerelease && npx playwright install chromium)
fi
(cd tests/prerelease && npx playwright test)
ok "playwright"

elapsed=$(( $(date +%s) - start ))
echo
echo "✓ All pre-release stages passed in ${elapsed}s."
echo "  You are clear to tag + push."
