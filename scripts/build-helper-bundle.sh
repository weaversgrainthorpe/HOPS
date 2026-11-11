#!/usr/bin/env bash
# Builds the HOPS helper downloads that `go build` embeds into the HOPS server
# (backend/internal/helperbundle/bundle/, git-ignored apart from .gitkeep).
#
#   scripts/build-helper-bundle.sh <version>   build the seven helpers with this
#                                              HOPS version, gzip -9 each, write
#                                              manifest.json
#   scripts/build-helper-bundle.sh --clean     empty the bundle again (so a later
#                                              plain `go build` never embeds an old one)
#
# <version> must be the version the HOPS binary reports (VERSION, or
# VERSION-<label> for a release candidate): HOPS refuses a bundle for another
# version, visibly. The manifest gives, per download, its os, arch, file name,
# uncompressed size and the SHA-256 of the uncompressed bytes.
#
# Any failure stops the script with a non-zero exit and an EMPTY bundle: the
# old bundle is removed before anything is built, so a failed build can never
# leave a half bundle (or an older one) to be embedded.
set -euo pipefail

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
out="$REPO_DIR/backend/internal/helperbundle/bundle"

clean() {
  mkdir -p "$out"
  find "$out" -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
}

if [[ "${1:-}" == "--clean" ]]; then
  clean
  exit 0
fi

version="${1:-}"
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9][A-Za-z0-9.]*)?$ ]]; then
  echo "usage: $0 <version>   (X.Y.Z or X.Y.Z-label, the HOPS version)  |  $0 --clean" >&2
  exit 2
fi

# Stale-data rule: the old bundle goes first; on any failure it stays empty.
clean
trap 'status=$?; if [[ $status -ne 0 ]]; then clean; echo "✗ HOPS helper bundle NOT built (left empty)" >&2; fi' EXIT

start=$SECONDS
"$REPO_DIR/helper/scripts/build-release.sh" "$version" >/dev/null
dist="$REPO_DIR/helper/dist"

entries=()
for t in "windows amd64 .exe" "windows arm64 .exe" "linux amd64 -" "linux arm64 -" "linux armv7 -" "darwin amd64 -" "darwin arm64 -"; do
  read -r os arch ext <<<"$t"
  [[ "$ext" == - ]] && ext=""
  name="hops-helper-${version}-${os}-${arch}${ext}"
  src="$dist/$name"
  [[ -s "$src" ]] || { echo "✗ the helper build made no $name" >&2; exit 1; }
  size=$(wc -c < "$src" | tr -d '[:space:]')
  sha=$(sha256sum "$src" | cut -d' ' -f1)
  gzip -9 -n -c "$src" > "$out/$name.gz"
  # The gzipped copy must give back exactly the bytes the manifest describes.
  [[ "$(gzip -dc "$out/$name.gz" | sha256sum | cut -d' ' -f1)" == "$sha" ]] || { echo "✗ $name.gz doesn't decompress to the built file" >&2; exit 1; }
  entries+=("{\"os\":\"$os\",\"arch\":\"$arch\",\"file\":\"$name\",\"size\":$size,\"sha256\":\"$sha\"}")
done

manifest="{\"version\":\"$version\",\"files\":[$(IFS=,; echo "${entries[*]}")]}"
printf '%s\n' "$manifest" > "$out/manifest.json"

count=$(find "$out" -maxdepth 1 -name '*.gz' | wc -l | tr -d '[:space:]')
[[ "$count" == 7 ]] || { echo "✗ expected 7 helper downloads in the bundle, found $count" >&2; exit 1; }
echo "  HOPS helper bundle $version: 7 downloads, $(du -sh "$out" | cut -f1) compressed, built in $((SECONDS - start)) s"
