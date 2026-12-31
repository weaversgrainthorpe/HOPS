#!/usr/bin/env bash
# Update the dev box's HOPS from this computer, without going through GitHub Releases.
#
#   ./scripts/deploy-local.sh --dev-only
#
# It builds the latest COMMIT in a clean checkout, installs it into DEV_DIR on MIRROR_HOST and restarts the
# persistent dev box's service (DEV_SERVICE), against dev's OWN data dir (never prod's).
#
# It has no other mode: run without --dev-only it says so and changes nothing. Prod is upgraded with the install
# command (DEPLOY.md), never by this script.
set -euo pipefail

# --- Arguments --------------------------------------------------------------
# Read before anything else, so that a run without --dev-only starts no other program and reads no setting.
DEV_ONLY=0
for arg in "$@"; do
  case "$arg" in
    --dev-only) DEV_ONLY=1 ;;
    *) echo "Usage: $0 --dev-only" >&2; exit 2 ;;
  esac
done
if [[ "$DEV_ONLY" == 0 ]]; then
  echo "Nothing was changed. This script only updates the dev box: it builds the last commit, installs it there and" >&2
  echo "restarts HOPS there. To do that, run: ./scripts/deploy-local.sh --dev-only" >&2
  echo "It never touches prod. Prod is upgraded with the install command: see DEPLOY.md." >&2
  exit 2
fi

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
# Targets come from scripts/deploy-local.conf (gitignored: real hosts never go in
# the public repo), not from env vars. It sets MIRROR_HOST (the dev box; "" disables the
# dev update), DEV_DIR (dev's OWN install dir, never the working tree; only this script
# writes it) and DEV_SERVICE (the dev box's systemd service). See deploy-local.conf.example.
# PROD_ lines in an older file are not used.
CONF="$REPO_DIR/scripts/deploy-local.conf"
[[ -f "$CONF" ]] || { echo "✗ $CONF is missing: copy deploy-local.conf.example and fill in your hosts" >&2; exit 2; }
# shellcheck source=/dev/null
source "$CONF"
for v in DEV_DIR DEV_SERVICE; do
  [[ -n "${!v:-}" ]] || { echo "✗ $v is not set in $CONF" >&2; exit 2; }
done
MIRROR_HOST="${MIRROR_HOST-}"

cd "$REPO_DIR"

# shellcheck source=lib/node.sh
source "$REPO_DIR/scripts/lib/node.sh" || exit 1

if [[ -z "$MIRROR_HOST" ]]; then
  echo "✗ --dev-only needs MIRROR_HOST set"
  exit 1
fi

# The build is from a clean checkout of HEAD, so only COMMITTED code ever
# reaches dev — never half-finished work sitting in the working tree.
BUILD_TMP=$(mktemp -d)
trap 'git -C "$REPO_DIR" worktree remove --force "$BUILD_TMP/src" >/dev/null 2>&1 || true; rm -rf "$BUILD_TMP"' EXIT
git -C "$REPO_DIR" worktree add --detach --quiet "$BUILD_TMP/src" HEAD
ln -s "$REPO_DIR/frontend/node_modules" "$BUILD_TMP/src/frontend/node_modules"
BUILD_ROOT="$BUILD_TMP/src"
if [[ -n "$(git -C "$REPO_DIR" status --porcelain --untracked-files=no)" ]]; then
  echo "  (uncommitted changes in the working tree are NOT included)"
fi
echo "▸ Building commit $(git -C "$REPO_DIR" rev-parse --short HEAD) in a clean checkout"

"$BUILD_ROOT/scripts/check-versions.sh"

# Frontend first: it gets embedded into the binary, so it must be built and
# staged inside the backend module before `go build` runs.
echo "▸ Building frontend"
(cd "$BUILD_ROOT/frontend" && npm run build >/dev/null)
# The build regenerates the icon bundle inside the page. If that changed a committed file, an icon the code
# now uses is missing from the commit's bundle. Refuse, so it gets committed, rather than deploy a page whose
# bundle isn't the one in the commit.
if ! git -C "$BUILD_ROOT" diff --quiet -- frontend/src/lib/icons/offline-bundle.ts; then
  echo "✗ The committed offline icon bundle is out of date (the build added icons):" >&2
  git -C "$BUILD_ROOT" diff --stat -- frontend/src/lib/icons/offline-bundle.ts >&2
  echo "  Run 'npm run icons:bundle' in frontend/, commit frontend/src/lib/icons/offline-bundle.ts, and deploy again." >&2
  exit 1
fi

echo "▸ Embedding frontend into backend module"
rm -rf "$BUILD_ROOT/backend/internal/web/build"
mkdir -p "$BUILD_ROOT/backend/internal/web/build"
cp -r "$BUILD_ROOT/frontend/build/." "$BUILD_ROOT/backend/internal/web/build/"

VERSION=$(tr -d '[:space:]' < "$BUILD_ROOT/VERSION")
# The build says which internal build it is: 3.2.0-dev.<changes since the last
# release tag>.<commit>, so About, /api/health and this script's own messages all name
# the exact build. Release builds (CI) and release candidates never get this label.
LAST_TAG=$(git -C "$REPO_DIR" describe --tags --abbrev=0 --match 'v[0-9]*' HEAD)
DEV_LABEL="dev.$(git -C "$REPO_DIR" rev-list --count "$LAST_TAG"..HEAD).$(git -C "$REPO_DIR" rev-parse --short=8 HEAD)"
VERSION="$VERSION-$DEV_LABEL"
LDFLAGS="-s -w -X github.com/weaversgrainthorpe/HOPS/internal/version.Prerelease=$DEV_LABEL"
# The HOPS helper downloads, with this HOPS's version, embedded too
# (Settings › HOPS helpers). A failed helper build stops the deploy.
echo "▸ Building the HOPS helper downloads to embed"
"$BUILD_ROOT/scripts/build-helper-bundle.sh" "$VERSION"

echo "▸ Building backend (linux/amd64, UI and HOPS helper downloads embedded)"
# -tags partycycle: the dev box shows the party themes (the edit-mode logo easter egg) in order, one per party,
# so each can be checked (backend/internal/api/partycycle_on.go). build.sh, build-rc.sh and CI never add it; this
# script never adds -tags dev (other test hooks).
(cd "$BUILD_ROOT/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags partycycle -ldflags="$LDFLAGS" -o /tmp/hops-linux-amd64 ./cmd/hops)

echo "▸ Local build version: $VERSION"

# --- Dev box (MIRROR_HOST): install into DEV_DIR + restart DEV_SERVICE ------
# The dev box's service runs $DEV_DIR/hops (UI embedded) against $DEV_DIR/data — dev's OWN
# data, never prod's. Nothing else writes DEV_DIR, so tests and builds in the
# working tree can never change what dev serves.

echo "▸ Installing into $MIRROR_HOST:$DEV_DIR and restarting $DEV_SERVICE"
scp -q /tmp/hops-linux-amd64 "$MIRROR_HOST:$DEV_DIR/hops.new"
DEV_RESULT=$(ssh "$MIRROR_HOST" "set -e
    chmod +x $DEV_DIR/hops.new
    mv $DEV_DIR/hops.new $DEV_DIR/hops
    old=\$(systemctl show $DEV_SERVICE -p MainPID --value)
    sudo systemctl restart $DEV_SERVICE
    # A health answer alone proves nothing (dev.sh can also listen on :8080). Require a NEW dev-box process
    # that is active AND is the one listening on :8080.
    for i in \$(seq 1 40); do
      sleep 1
      pid=\$(systemctl show $DEV_SERVICE -p MainPID --value)
      state=\$(systemctl show $DEV_SERVICE -p ActiveState --value)
      [ \"\$pid\" != 0 ] && [ \"\$pid\" != \"\$old\" ] && [ \"\$state\" = active ] || continue
      ss -ltnpH 'sport = :8080' 2>/dev/null | grep -q \"pid=\$pid,\" || continue
      if v=\$(curl -sf http://localhost:8080/api/health); then echo \"\$v\"; exit 0; fi
    done
    echo \"NOT CONFIRMED (no new active $DEV_SERVICE process serving :8080 within 40s; MainPID was \$old)\"") || DEV_RESULT="SSH FAILED"
DEV_VERSION=$(python3 -c "import json,sys; d=json.loads(sys.argv[1]); print(f\"{d['version']} ({d['status']})\")" "$DEV_RESULT" 2>/dev/null || echo "$DEV_RESULT")
echo "  $DEV_VERSION"
if [[ "$DEV_VERSION" == "$VERSION (ok)" ]]; then
  echo "✓ $DEV_SERVICE restarted on commit $(git -C "$REPO_DIR" rev-parse --short HEAD) ($VERSION)"
else
  echo "✗ $DEV_SERVICE update failed: $DEV_VERSION"
  exit 1
fi
