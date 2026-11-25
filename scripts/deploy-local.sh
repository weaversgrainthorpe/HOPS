#!/usr/bin/env bash
# Deploy the locally-built HOPS without going through GitHub Releases.
#
# Two separate modes — a run does exactly one:
#   1. (default, main branch only) PROD_HOST — build backend +
#      frontend, SCP artifacts, swap binary, restart hops, health-check.
#   2. --dev-only — build the latest COMMIT in a clean checkout, install it
#      into DEV_DIR on MIRROR_HOST and restart the persistent
#      dev box's service (DEV_SERVICE), against dev's OWN data dir
#      (never prod's). A prod deploy never touches dev.
#
# Use this during rapid iteration when the release workflow is disabled.
# Re-enable the workflow and use ~/deploy-hops.sh <tag> on prod for proper releases.
set -euo pipefail

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
# Targets come from scripts/deploy-local.conf (gitignored: real hosts never go in
# the public repo), not from env vars. It sets PROD_HOST, PROD_DIR, MIRROR_HOST
# (the dev box; "" disables the dev update), DEV_DIR (dev's OWN install dir,
# never the working tree; only this script writes it) and DEV_SERVICE (the dev box's systemd
# service). See deploy-local.conf.example.
CONF="$REPO_DIR/scripts/deploy-local.conf"
[[ -f "$CONF" ]] || { echo "✗ $CONF is missing: copy deploy-local.conf.example and fill in your hosts" >&2; exit 2; }
# shellcheck source=/dev/null
source "$CONF"
for v in PROD_HOST PROD_DIR DEV_DIR DEV_SERVICE; do
  [[ -n "${!v:-}" ]] || { echo "✗ $v is not set in $CONF" >&2; exit 2; }
done
MIRROR_HOST="${MIRROR_HOST-}"

cd "$REPO_DIR"

# shellcheck source=lib/node.sh
source "$REPO_DIR/scripts/lib/node.sh" || exit 1

# --- Arguments --------------------------------------------------------------
# --dev-only: build HEAD, then update ONLY the dev box (DEV_DIR + DEV_SERVICE).
# Never touches PROD_HOST. This is the only mode allowed off the main branch.
DEV_ONLY=0
for arg in "$@"; do
  case "$arg" in
    --dev-only) DEV_ONLY=1 ;;
    *) echo "Usage: $0 [--dev-only]" >&2; exit 2 ;;
  esac
done

if [[ "$DEV_ONLY" == 1 && -z "$MIRROR_HOST" ]]; then
  echo "✗ --dev-only needs MIRROR_HOST set"
  exit 1
fi

# Prod guard: only main may be deployed to prod. v3 work never goes to prod.
BRANCH=$(git rev-parse --abbrev-ref HEAD)
if [[ "$DEV_ONLY" == 0 && "$BRANCH" != "main" ]]; then
  echo "✗ Refusing to deploy branch '$BRANCH' to prod. Use --dev-only (v3 work never goes to prod)."
  exit 1
fi


# --dev-only builds from a clean checkout of HEAD, so only COMMITTED code ever
# reaches dev — never half-finished work sitting in the working tree.
BUILD_ROOT="$REPO_DIR"
if [[ "$DEV_ONLY" == 1 ]]; then
  BUILD_TMP=$(mktemp -d)
  trap 'git -C "$REPO_DIR" worktree remove --force "$BUILD_TMP/src" >/dev/null 2>&1 || true; rm -rf "$BUILD_TMP"' EXIT
  git -C "$REPO_DIR" worktree add --detach --quiet "$BUILD_TMP/src" HEAD
  ln -s "$REPO_DIR/frontend/node_modules" "$BUILD_TMP/src/frontend/node_modules"
  BUILD_ROOT="$BUILD_TMP/src"
  if [[ -n "$(git -C "$REPO_DIR" status --porcelain --untracked-files=no)" ]]; then
    echo "  (uncommitted changes in the working tree are NOT included)"
  fi
  echo "▸ Building commit $(git -C "$REPO_DIR" rev-parse --short HEAD) in a clean checkout"
fi

"$BUILD_ROOT/scripts/check-versions.sh"

# Frontend first: it gets embedded into the binary, so it must be built and
# staged inside the backend module before `go build` runs.
echo "▸ Building frontend"
(cd "$BUILD_ROOT/frontend" && npm run build >/dev/null)
# The build regenerates the offline icon bundle. If that changed a committed file, an icon the code
# now uses is missing from the commit: the deployed UI would fetch it online (or show nothing
# offline). Refuse, so it gets committed, rather than deploy a quietly incomplete bundle.
if [[ "$BUILD_ROOT" != "$REPO_DIR" ]] && ! git -C "$BUILD_ROOT" diff --quiet -- frontend/src/lib/icons/offline-bundle.ts; then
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
# A dev deploy says which internal build it is: 3.2.0-dev.<changes since the last
# release tag>.<commit>, so About, /api/health and this script's own messages all name
# the exact build. Release builds (CI) and release candidates never get this label.
LDFLAGS="-s -w"
if [[ "$DEV_ONLY" == 1 ]]; then
  LAST_TAG=$(git -C "$REPO_DIR" describe --tags --abbrev=0 --match 'v[0-9]*' HEAD)
  DEV_LABEL="dev.$(git -C "$REPO_DIR" rev-list --count "$LAST_TAG"..HEAD).$(git -C "$REPO_DIR" rev-parse --short=8 HEAD)"
  VERSION="$VERSION-$DEV_LABEL"
  LDFLAGS="$LDFLAGS -X github.com/weaversgrainthorpe/HOPS/internal/version.Prerelease=$DEV_LABEL"
fi
# The HOPS helper downloads, with this HOPS's version, embedded too
# (Settings › HOPS helpers). A failed helper build stops the deploy.
echo "▸ Building the HOPS helper downloads to embed"
# (A --dev-only build's clean checkout is removed on exit; in the working tree, empty the bundle on exit.)
[[ "$DEV_ONLY" == 1 ]] || trap '"$REPO_DIR/scripts/build-helper-bundle.sh" --clean' EXIT
"$BUILD_ROOT/scripts/build-helper-bundle.sh" "$VERSION"

echo "▸ Building backend (linux/amd64, UI and HOPS helper downloads embedded)"
# -tags partycycle, --dev-only ONLY: the dev box shows the party themes (the edit-mode logo easter egg) in
# order, one per party, so each can be checked (backend/internal/api/partycycle_on.go). A prod deploy
# (normal mode), build.sh, build-rc.sh and CI never add it; this script never adds -tags dev (other test hooks).
# (${BUILD_TAGS[@]+"${BUILD_TAGS[@]}"}: an empty array is safe under set -u on bash before 4.4 too.)
BUILD_TAGS=()
[[ "$DEV_ONLY" == 1 ]] && BUILD_TAGS=(-tags partycycle)
(cd "$BUILD_ROOT/backend" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ${BUILD_TAGS[@]+"${BUILD_TAGS[@]}"} -ldflags="$LDFLAGS" -o /tmp/hops-linux-amd64 ./cmd/hops)
# The embed step deletes the tracked placeholder; put it back in the working tree.
[[ "$DEV_ONLY" == 1 ]] || git -C "$REPO_DIR" checkout -- backend/internal/web/build/.gitkeep 2>/dev/null || true
# Empty the bundle again so a later plain `go build` in this tree can't embed it.
"$BUILD_ROOT/scripts/build-helper-bundle.sh" --clean

echo "▸ Local build version: $VERSION"

if [[ "$DEV_ONLY" == 0 ]]; then
echo "▸ Currently running on $PROD_HOST:"
CURRENT=$(ssh "$PROD_HOST" "curl -s http://localhost:8080/api/health" | python3 -c "import json,sys; print(json.load(sys.stdin)['version'])")
echo "  $CURRENT"

echo "▸ Copying artifact to prod"
# The UI is embedded in the binary now, so the binary is the only artifact.
scp -q /tmp/hops-linux-amd64 "$PROD_HOST:/tmp/hops-new"

echo "▸ Swapping binary, restarting hops"
# Stage the new binary as a sibling file, then atomically rename it onto
# the running one. cp would hit "Text file busy" because the kernel
# refuses to open the in-use executable for writing; mv (rename(2))
# leaves the running process holding the old inode and replaces the
# directory entry only. The same-filesystem requirement is why we
# stage inside PROD_DIR rather than /tmp.
#
# Only the systemctl restart needs sudo, which fits a NOPASSWD line
# scoped to "restart hops".
ssh "$PROD_HOST" "cp /tmp/hops-new $PROD_DIR/backend/hops.new && \
  chmod +x $PROD_DIR/backend/hops.new && \
  mv $PROD_DIR/backend/hops.new $PROD_DIR/backend/hops && \
  sudo systemctl restart hops"

echo "▸ Health check"
sleep 1
DEPLOYED=$(ssh "$PROD_HOST" "curl -s http://localhost:8080/api/health" | python3 -c "import json,sys; d=json.load(sys.stdin); print(f\"{d['version']} ({d['status']})\")")
echo "  $DEPLOYED"

if [[ "$DEPLOYED" == "$VERSION"* ]]; then
  echo "✓ Deployed and healthy. $CURRENT → $VERSION"
else
  echo "✗ Version mismatch after deploy. Expected $VERSION, got $DEPLOYED"
  exit 1
fi
fi  # end prod-only section (skipped by --dev-only)

# --- Dev box (MIRROR_HOST): install into DEV_DIR + restart DEV_SERVICE ------
# The dev box's service runs $DEV_DIR/hops (UI embedded) against $DEV_DIR/data — dev's OWN
# data, never prod's. Nothing else writes DEV_DIR, so tests and builds in the
# working tree can never change what dev serves.

# Only --dev-only touches dev. A prod deploy builds main, and main's build must
# never land on dev (dev runs v3 against v3 data — dev/prod isolation).
if [[ "$DEV_ONLY" == 1 && -n "$MIRROR_HOST" ]]; then
  echo "▸ Installing into $MIRROR_HOST:$DEV_DIR and restarting $DEV_SERVICE"
  scp -q /tmp/hops-linux-amd64 "$MIRROR_HOST:$DEV_DIR/hops.new"
  DEV_RESULT=$(ssh "$MIRROR_HOST" "set -e
    chmod +x $DEV_DIR/hops.new
    mv $DEV_DIR/hops.new $DEV_DIR/hops
    old=\$(systemctl show $DEV_SERVICE -p MainPID --value)
    sudo systemctl restart $DEV_SERVICE
    # Every v3 build reports the same VERSION, so a health answer alone proves
    # nothing (dev.sh can also listen on :8080). Require a NEW dev-box process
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
    echo "✗ $DEV_SERVICE update failed: $DEV_VERSION (prod deploy above is unaffected)"
    exit 1
  fi
fi
