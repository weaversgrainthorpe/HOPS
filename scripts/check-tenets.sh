#!/usr/bin/env bash
# Mechanical guards for the HOPS tenets (see TENETS.md). Each check maps to a
# tenet and fails if a change would silently break it — the kind of drift that
# let the "single binary" promise rot for the web UI across every public
# release until v2.2.0.
#
# These are STATIC checks (greps) and run fast with no toolchain. The
# single-file *runtime* smoke (binary serves the embedded UI with no
# --frontend) lives in the CI `tenets` job, which has Go + Node available.
# (--frontend itself exists only in `-tags dev` builds; release builds reject it.)
#
# Run locally any time:  ./scripts/check-tenets.sh
set -uo pipefail

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_DIR"

fail=0
note() { printf '    %s\n' "$1"; }

echo "▸ Tenet 1 (GUI-first, zero config files): no env-var / config-file runtime config"
# HOPS reads only CLI bootstrap flags; everything user-tunable lives in the
# SQLite-backed Settings GUI. An os.Getenv / os.LookupEnv creeping into the
# backend is the tell that config is leaking out of the GUI.
# The ONE allowed call: restart_service.go reads INVOCATION_ID, which systemd sets for a service's
# processes, only to tell whether HOPS runs under systemd (to word the restart instructions). It is
# process/deployment environment, not a setting. Allowed by file + variable name; any other call fails.
if grep -rnE 'os\.(Getenv|LookupEnv)' backend --include='*.go' | grep -v '_test.go' \
     | grep -vE '^backend/internal/api/restart_service\.go:[0-9]+:.*os\.Getenv\("INVOCATION_ID"\)'; then
  fail=1; note "✗ env-var config found in backend — runtime config must go through the GUI/SQLite (TENET 1)."
else
  note "✓ no env-var config in backend"
fi

echo "▸ Tenet 4 (Runs anywhere): pure Go, no CGO"
# CGO would break the static cross-compile that gives us the full
# linux/darwin/windows × amd64/arm64 matrix from one toolchain.
if grep -rnE '^[[:space:]]*import "C"|//[[:space:]]*#cgo' backend --include='*.go' | grep -v '_test.go'; then
  fail=1; note "✗ cgo usage found — backend must stay pure Go / CGO_ENABLED=0 (TENET 4)."
else
  note "✓ no cgo in backend"
fi

echo "▸ Tenet 10 (No telemetry): no analytics / telemetry / update-check hosts in source"
# The version check's one GitHub address lives in backend/internal/updatecheck/updatecheck.go only
# (the admin's Check now). That it is ON DEMAND ONLY is guarded by the Go test
# TestStatusNeverCallsClient in that package (Status never touches the HTTP client), and the router
# test TestVersionLatestPublicRead (reads never reach GitHub); this grep only keeps the address
# out of every other file.
if grep -rniE 'sentry\.io|posthog|google-analytics|googletagmanager|mixpanel|amplitude|api\.github\.com/repos' \
     backend frontend/src --include='*.go' --include='*.ts' --include='*.svelte' 2>/dev/null | grep -v '_test.go' \
     | grep -v '^frontend/src/lib/icons/icon-names.ts:' \
     | grep -vE '^frontend/src/lib/icons/set-categories-(mdi|dashboard)\.ts:' \
     | grep -v '^backend/internal/updatecheck/updatecheck.go:'; then  # generated icon-name lists (an mdi "google-analytics" icon, a Dashboard Icons one), not hosts
  fail=1; note "✗ telemetry/analytics/update-check reference found — HOPS must never phone home (TENET 10)."
else
  note "✓ no telemetry/analytics/update-check references"
fi

echo "▸ Tenet 3/10 (Everything embedded, offline-capable): built UI shell loads no external origin"
# Note on Iconify: api.iconify.design legitimately stays in the JS bundle as the
# fallback for arbitrary icon names typed by hand, so grepping the bundle for it
# would false-positive. The real guarantee — the app's OWN icons render offline —
# is enforced elsewhere: `npm run icons:check` (every referenced icon is in the
# committed offline bundle) and tests/prerelease/e2e/offline-icons.spec.ts
# (blocks the Iconify API, asserts the UI still renders). This check covers the
# rest of the shell.
#
# Only meaningful after a frontend build. The app shell must not pull
# scripts/styles/fonts from a CDN — everything ships embedded.
if [[ -f frontend/build/index.html ]]; then
  ext=$(grep -oEh 'https?://[^"'"'"' )]+' frontend/build/*.html 2>/dev/null | sort -u || true)
  if [[ -n "$ext" ]]; then
    fail=1
    note "✗ external origin(s) referenced in built UI shell (TENET 3/10):"
    printf '        %s\n' $ext
  else
    note "✓ built UI shell references no external origins"
  fi
else
  note "• frontend/build not present — skipping built-UI check (run 'npm run build' first)"
fi

echo "▸ Nothing private in the shipped sample: made-up .lan names or well-known public sites only"
# The full rule (every address a made-up name under .lan, or one of an allow-list of well-known public
# sites) is the Go test TestSample_AddressesAreMadeUpOrWellKnown (backend/internal/database/sample_test.go).
# TestSample_NoPrivateTextAnywhere checks every other string. This static check keeps the address test
# in place and refuses any numeric address in sample.json (in an address or anywhere else), where a
# real private address (192.168.x, 10.x …) would most likely slip in.
sample=backend/internal/database/sample.json
if grep -nE '"(url|awayUrl)": *"[a-z]+://([^/@"]*@)?\[?[0-9a-fA-F.:]+\]?([:/"])|(^|[^0-9.])[0-9]{1,3}(\.[0-9]{1,3}){3}([^0-9.]|$)' "$sample"; then
  fail=1; note "✗ $sample has a numeric address — the sample's internal addresses are made-up names under .lan."
elif ! grep -q 'func TestSample_AddressesAreMadeUpOrWellKnown' backend/internal/database/sample_test.go \
     || ! grep -q 'func TestSample_NoPrivateTextAnywhere' backend/internal/database/sample_test.go; then
  fail=1; note "✗ the sample's address tests (TestSample_AddressesAreMadeUpOrWellKnown, TestSample_NoPrivateTextAnywhere) are missing."
else
  note "✓ the sample has no numeric addresses, and its address test is present"
fi

echo "▸ Nothing private in tracked files: no address from the owner's home network outside design/"
# Real home-network addresses (the range the pattern below names, test machines included) must never
# go public. Examples use 192.168.1.x (or 192.0.2.x / 10.0.0.x). design/ is local only (gitignored).
# The pattern also catches a regex-escaped address in a test.
# git grep exits 0 when it finds a match, 1 when it finds none, and >1 when it couldn't search: that last
# one is a failure, never a pass. The leading (^|[^0-9]) keeps e.g. 110.10.1.1 from matching.
priv=$(git grep -nE '(^|[^0-9])10\\?\.10\\?\.[0-9]{1,3}\\?\.[0-9]{1,3}' -- . ':!design' 2>&1); rc=$?
if [[ $rc -eq 0 ]]; then
  fail=1
  note "✗ a real home-network address is in a tracked file; use a 192.168.1.x example:"
  printf '%s\n' "$priv" | cut -c1-160 | sed 's/^/        /'
elif [[ $rc -eq 1 ]]; then
  note "✓ no real home-network address in any tracked file outside design/"
else
  fail=1
  note "✗ couldn't search tracked files for home-network addresses (git grep exit $rc): $priv"
fi

echo "▸ No dev code in the product: every shipped build has no build tags"
# Dev-only code (the dev tag) and the owner's hops-staging extras (partycycle) are behind build tags that no
# shipped build sets: the release, RC, Docker and plain builds run `go build` with no -tags at all.
# (release.yml's `go test -tags dev` is a test run, not a build, so only `go build` commands are read.)
# A command continued over several lines (a trailing \) is read whole; a listed file that is missing fails.
tagged=""
for f in scripts/build.sh scripts/build-rc.sh Dockerfile .github/workflows/release.yml; do
  if [[ ! -f "$f" ]]; then
    tagged+="$f: missing, so its builds can't be checked"$'\n'
    continue
  fi
  # Join continued lines, then keep each `go build` command that sets tags.
  hits=$(sed -e ':a' -e '/\\$/N; s/\\\n/ /; ta' "$f" | grep -nE 'go build' | grep -E -- '-tags' || true)
  [[ -n "$hits" ]] && tagged+="$(printf '%s\n' "$hits" | sed "s|^|$f:|")"$'\n'
done
if [[ -n "$tagged" ]]; then
  fail=1; note "✗ a shipped build sets build tags (or its file is missing), so dev-only code could ship:"
  printf '%s' "$tagged" | sed 's/^/        /'
else
  note "✓ no shipped build sets build tags"
fi

echo "▸ Tenet 12 (One way to do each thing): consistency guard tests present"
# The guards themselves run in vitest (CI frontend job). This static check only
# makes sure none of them has been deleted or renamed away.
missing=0
for g in buttonVocabulary dialogConsistency formControlConsistency iconVocabulary \
         errorLookGuard wordingThemeGuard clipboardGuard dateTimeGuard settings/settingsPages; do
  if [[ ! -f "frontend/src/lib/$g.test.ts" ]]; then
    missing=1; note "✗ frontend/src/lib/$g.test.ts is missing (TENET 12)."
  fi
done
if [[ $missing -ne 0 ]]; then fail=1; else note "✓ consistency guard tests present"; fi

echo
if [[ $fail -ne 0 ]]; then
  echo "✗ tenet guard FAILED — a change conflicts with TENETS.md. Fix it, or if the"
  echo "  tenet itself is being redefined, update TENETS.md in the same change."
  exit 1
fi
echo "✓ tenet guards passed"
