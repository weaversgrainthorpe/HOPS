#!/usr/bin/env bash
# Build the candidate (this working tree) for the upgrade proof: scripts/build.sh
# (frontend build + UI embedded + backend), then the same embedded tree once more
# with -tags dev so the candidate, like the old 3.x builds, runs with
# --no-lan-multicast. Written outside the repo, next to the old binaries.
set -euo pipefail
REPO="$(cd "$(dirname "$0")/../../.." && pwd)"
OUT="$HOME"/dev/hops-upgrade-wt/bin/hops-new
mkdir -p "$(dirname "$OUT")"
(cd "$REPO" && ./scripts/build.sh) >&2
# build.sh removes the tracked web/build/.gitkeep placeholder; put it back (so the build info
# below says vcs.modified=false for a clean tree).
git -C "$REPO" checkout -- backend/internal/web/build/.gitkeep
(cd "$REPO/backend" && CGO_ENABLED=0 go build -tags dev -o "$OUT" ./cmd/hops)
git -C "$REPO" rev-parse HEAD > "$OUT.commit"
echo "[build-new] $OUT built from $(cat "$OUT.commit")$( [[ -n "$(git -C "$REPO" status --porcelain --untracked-files=no)" ]] && echo ' (with uncommitted changes)')" >&2
