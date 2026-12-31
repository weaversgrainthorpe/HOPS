#!/usr/bin/env bash
# Verify that every place that states the HOPS release number agrees with VERSION: the build's own
# sources (backend/internal/version/version.go, frontend/package.json) and each document and website
# page listed below that names the current version.
#
# Two releases (v2.0.0 and v2.0.1) shipped with the frontend chip stuck at an older version because the
# sources drifted out of sync. This catches that before a push and in CI. A place that should state the
# version and doesn't is reported as MISSING, which fails: it is never taken as agreeing.
set -euo pipefail

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"

version_file=$(<"$REPO_DIR/VERSION")
version_file=${version_file//[$'\t\r\n ']/}

# String() is `return withPrerelease("X.Y.Z")` (Prerelease is stamped at build
# time for release candidates); accept the older bare `return "X.Y.Z"` too.
go_string=$(grep -oE 'return (withPrerelease\()?"[0-9]+\.[0-9]+\.[0-9]+"' \
  "$REPO_DIR/backend/internal/version/version.go" | head -1 | \
  grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")

go_major=$(grep -oE 'Major = [0-9]+' "$REPO_DIR/backend/internal/version/version.go" | grep -oE '[0-9]+' || echo "MISSING")
go_minor=$(grep -oE 'Minor = [0-9]+' "$REPO_DIR/backend/internal/version/version.go" | grep -oE '[0-9]+' || echo "MISSING")
go_patch=$(grep -oE 'Patch = [0-9]+' "$REPO_DIR/backend/internal/version/version.go" | grep -oE '[0-9]+' || echo "MISSING")
go_constants="${go_major}.${go_minor}.${go_patch}"

pkg_version=$(grep -oE '"version": "[0-9]+\.[0-9]+\.[0-9]+"' \
  "$REPO_DIR/frontend/package.json" | head -1 | \
  grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")

ok=1
build_problems=()
if [[ "$version_file" != "$go_string" ]]; then ok=0; build_problems+=("version.go String() = $go_string"); fi
if [[ "$version_file" != "$go_constants" ]]; then ok=0; build_problems+=("version.go Major.Minor.Patch = $go_constants"); fi
if [[ "$version_file" != "$pkg_version" ]]; then ok=0; build_problems+=("frontend/package.json = $pkg_version"); fi

# User-facing docs that name a specific version. CHANGELOG and ROADMAP
# legitimately reference older versions in their history, so they are
# excluded. Every place below must match the current VERSION.
declare -A doc_versions
doc_versions[README.md]=$(grep -oE '\*\*Version [0-9]+\.[0-9]+\.[0-9]+\*\*' "$REPO_DIR/README.md" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
doc_versions[DEPLOY.md]=$(grep -oE '\*\*Version [0-9]+\.[0-9]+\.[0-9]+\*\*' "$REPO_DIR/DEPLOY.md" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
doc_versions[USER_GUIDE.md]=$(grep -oE '\(v[0-9]+\.[0-9]+\.[0-9]+\)' "$REPO_DIR/USER_GUIDE.md" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
doc_versions[docs/index.html]=$(grep -oE 'class="badge">v[0-9]+\.[0-9]+\.[0-9]+' "$REPO_DIR/docs/index.html" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
# The website states it twice more: in the page's own data (what search engines read), and on the badge of the
# page about other dashboards.
doc_versions["docs/index.html softwareVersion"]=$(grep -oE '"softwareVersion": *"[0-9]+\.[0-9]+\.[0-9]+"' "$REPO_DIR/docs/index.html" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
doc_versions[docs/compare.html]=$(grep -oE 'class="badge">v[0-9]+\.[0-9]+\.[0-9]+' "$REPO_DIR/docs/compare.html" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
# The log-output example in DEPLOY-DETAILS.md must match the current version.
doc_versions["DEPLOY-DETAILS.md log example"]=$(grep -oE 'version="HOPS v[0-9]+\.[0-9]+\.[0-9]+"' "$REPO_DIR/DEPLOY-DETAILS.md" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || echo "MISSING")
# The docker pin is optional (the v3 guide uses :latest); when one is written, it must match.
docker_pin=$(grep -oE 'hops:v[0-9]+\.[0-9]+\.[0-9]+' "$REPO_DIR/QUICKSTART.md" 2>/dev/null | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' || true)
[[ -n "$docker_pin" ]] && doc_versions["QUICKSTART.md docker pin"]=$docker_pin

doc_problems=()
for f in "${!doc_versions[@]}"; do
  v="${doc_versions[$f]}"
  if [[ "$v" != "$version_file" ]]; then
    ok=0
    doc_problems+=("$f = $v")
  fi
done

if [[ $ok -eq 1 ]]; then
  echo "✓ Versions aligned at $version_file (build sources + ${#doc_versions[@]} places in the documents and the website)"
  exit 0
fi

{
  echo "✗ Version sources disagree — VERSION says $version_file but:"
  for p in "${build_problems[@]}"; do echo "    [build] $p"; done
  for p in "${doc_problems[@]}"; do echo "    [docs]  $p"; done
  echo ""
  echo "Update whichever is wrong and re-run. (CHANGELOG and ROADMAP are excluded — they reference historical versions intentionally.)"
} >&2
exit 1
