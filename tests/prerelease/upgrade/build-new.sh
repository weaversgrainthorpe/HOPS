#!/usr/bin/env bash
# Builds the candidate (this working tree) for the upgrade proof. README.md here says how it is built and what it needs.
set -euo pipefail
REPO="$(cd "$(dirname "$0")/../../.." && pwd)"
OUT="$HOME"/dev/hops-upgrade-wt/bin/hops-new
mkdir -p "$(dirname "$OUT")"
(cd "$REPO" && ./scripts/build.sh --offline) >&2
(cd "$REPO/backend" && GOPROXY=off CGO_ENABLED=0 go build -tags dev -o "$OUT" ./cmd/hops)
git -C "$REPO" rev-parse HEAD > "$OUT.commit"
echo "[build-new] $OUT built from $(cat "$OUT.commit")$( [[ -n "$(git -C "$REPO" status --porcelain --untracked-files=no)" ]] && echo ' (with uncommitted changes)')" >&2
