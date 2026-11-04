#!/usr/bin/env bash
# Prepare the old HOPS binaries the upgrade proof (upgrade.spec.ts) runs against.
#
#   - v3.0.1 and v3.1.0 are built from their git tags in worktrees under
#     /home/user/dev/hops-upgrade-wt/<tag> (never /tmp: a reboot empties it),
#     with -tags dev so they accept --no-lan-multicast (Discovery sends nothing
#     onto the LAN). The UI is embedded exactly as that tag's build.sh did.
#   - v2.2.1 is the linux-amd64 asset of our own public GitHub release, downloaded
#     into /home/user/dev/hops-upgrade-cache/v2.2.1 and checked against the
#     release's SHA256SUMS.txt. 2.2.1 has no multicast switch: the spec only ever
#     runs it inside a Docker container started with --network none (loopback only),
#     so this script makes sure Docker works and the seeding image is present.
#
# Any failing step stops the script with an error. Nothing here is committed.
set -euo pipefail

REPO="$(cd "$(dirname "$0")/../../.." && pwd)"
WT_ROOT=/home/user/dev/hops-upgrade-wt
CACHE=/home/user/dev/hops-upgrade-cache
GH_REPO="weaversgrainthorpe/HOPS"

log() { echo "[prepare-old] $*" >&2; }
die() { echo "[prepare-old] ERROR: $*" >&2; exit 1; }

[[ -d "$HOME/.local/hops-node/bin" ]] && export PATH="$HOME/.local/hops-node/bin:$PATH"
command -v go >/dev/null || die "go is not installed"
command -v node >/dev/null || die "node is not installed"
mkdir -p "$WT_ROOT" "$CACHE"

# Binaries and their "built from" markers live in $WT_ROOT/bin, outside the
# worktrees, so each worktree stays clean and Go stamps vcs.modified=false.
build_tag() {
  local tag="$1" wt="$WT_ROOT/$1" bin="$WT_ROOT/bin/hops-$1" want
  want="$(git -C "$REPO" rev-parse "$tag^{commit}")" || die "$tag: no such tag"
  mkdir -p "$WT_ROOT/bin"
  if [[ -x "$bin" && -f "$bin.commit" && "$(cat "$bin.commit")" == "$want" ]]; then
    log "$tag: already built ($bin)"
    return
  fi
  rm -f "$bin" "$bin.commit"
  if [[ ! -d "$wt" ]]; then
    log "$tag: adding worktree $wt"
    git -C "$REPO" worktree add --detach "$wt" "$tag" >&2 || die "$tag: git worktree add failed"
  fi
  [[ "$(git -C "$wt" rev-parse HEAD)" == "$want" ]] || die "$tag: worktree $wt is not at $tag"
  # The web/build/.gitkeep placeholder is removed by an embed step; put it back before checking.
  git -C "$wt" checkout -- backend/internal/web/build/.gitkeep
  [[ -z "$(git -C "$wt" status --porcelain --untracked-files=no)" ]] || die "$tag: worktree $wt has local changes"
  log "$tag: building the frontend (npm ci && npm run build)"
  (cd "$wt/frontend" && npm ci --no-audit --no-fund >&2 && npm run build >&2) || die "$tag: frontend build failed"
  log "$tag: embedding the UI and building the backend with -tags dev"
  find "$wt/backend/internal/web/build" -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
  cp -r "$wt/frontend/build/." "$wt/backend/internal/web/build/"
  (cd "$wt/backend" && CGO_ENABLED=0 go build -tags dev -o "$bin" ./cmd/hops) || die "$tag: go build failed"
  go version -m "$bin" | grep -q 'vcs.modified=false' || die "$tag: built from a modified tree (go version -m says vcs.modified is not false)"
  echo "$want" > "$bin.commit"
}

build_tag v3.0.1
build_tag v3.1.0

# v2.2.1: the release asset, verified.
V2DIR="$CACHE/v2.2.1"
mkdir -p "$V2DIR"
if [[ ! -f "$V2DIR/hops-linux-amd64" || ! -f "$V2DIR/SHA256SUMS.txt" ]]; then
  log "v2.2.1: downloading hops-linux-amd64 and SHA256SUMS.txt from $GH_REPO"
  rm -f "$V2DIR/hops-linux-amd64" "$V2DIR/SHA256SUMS.txt"
  for f in hops-linux-amd64 SHA256SUMS.txt; do
    curl -fsSL --retry 2 -o "$V2DIR/$f" "https://github.com/$GH_REPO/releases/download/v2.2.1/$f" || die "v2.2.1: download of $f failed"
  done
fi
want="$(awk '$2 == "hops-linux-amd64" || $2 == "*hops-linux-amd64" {print $1}' "$V2DIR/SHA256SUMS.txt")"
[[ -n "$want" ]] || die "v2.2.1: SHA256SUMS.txt has no hops-linux-amd64 line"
have="$(sha256sum "$V2DIR/hops-linux-amd64" | awk '{print $1}')"
[[ "$want" == "$have" ]] || die "v2.2.1: SHA256 mismatch (want $want, have $have)"
log "v2.2.1: SHA256 OK ($have)"
chmod 0755 "$V2DIR/hops-linux-amd64"

# None of these builds has a --version flag (an unknown flag exits 2), so the
# version is read from each binary's embedded Go build info; the spec also checks
# /api/version of every process it starts.
for b in "$WT_ROOT/bin/hops-v3.0.1" "$WT_ROOT/bin/hops-v3.1.0" "$V2DIR/hops-linux-amd64"; do
  [[ -x "$b" ]] || die "missing binary $b"
  echo "== $b"
  go version -m "$b" | grep -E '^\S|vcs\.(revision|modified)|-tags' || die "cannot read build info of $b"
done
for t in v3.0.1 v3.1.0; do
  echo "== $t source VERSION: $(cat "$WT_ROOT/$t/VERSION")"
done

# 2.2.1 is run only in a --network none container (image as in upgrade.spec.ts SEED_IMAGE).
SEED_IMAGE=node:24-alpine
docker info >/dev/null 2>&1 || die "docker is not usable (2.2.1 is only ever run inside a --network none container)"
docker image inspect "$SEED_IMAGE" >/dev/null 2>&1 || docker pull "$SEED_IMAGE" >&2 || die "cannot pull $SEED_IMAGE"
[[ "$(docker run --rm --network none "$SEED_IMAGE" ls /sys/class/net)" == "lo" ]] || die "a --network none container has more than loopback"
log "docker: $SEED_IMAGE ready; a --network none container sees loopback only"
log "done"
