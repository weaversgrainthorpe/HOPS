#!/usr/bin/env bash
# Builds the seven HOPS helper release downloads into helper/dist/:
#   hops-helper-<version>-windows-amd64.exe   hops-helper-<version>-windows-arm64.exe
#   hops-helper-<version>-linux-amd64         hops-helper-<version>-linux-arm64
#   hops-helper-<version>-linux-armv7
#   hops-helper-<version>-darwin-amd64        hops-helper-<version>-darwin-arm64
# Each is the whole helper: "hops-helper install", with HOPS's address and a
# code (the command from HOPS gives both), sets it up as a service. Pure Go,
# no CGO, release build (no dev test flags).
# The release and CI workflows call this script; run it locally the same way.
#
# The Windows downloads carry the HOPS icon and version information
# (Properties → Details). go-winres makes them from
# cmd/hops-helper/winres/ (winres.json and the icon PNGs that
# scripts/build-icons.sh draws). go-winres is a build-time tool only,
# pinned to an exact version in helper/tools/go.mod (hashes in
# helper/tools/go.sum) and run with `go tool`; nothing of it is in the
# helper. To change its version: cd helper/tools && go get -tool
# github.com/tc-hib/go-winres@vX.Y.Z.
#
# Usage: helper/scripts/build-release.sh <version>    e.g. 3.2.0 or 3.2.0-rc1
set -euo pipefail

version="${1:-}"
if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9][A-Za-z0-9.]*)?$ ]]; then
  echo "usage: $0 <version>   (X.Y.Z or X.Y.Z-label, e.g. 3.2.0-rc1)" >&2
  exit 2
fi

cd "$(dirname "$0")/.."
dist="dist"
# Old builds go first, so a failed build can never leave an older file
# standing in for this version's.
rm -rf "$dist"
mkdir -p "$dist"

# The Windows resources (icon + version info) as .syso files, which go build
# links into the matching GOOS/GOARCH only. Made fresh for this version and
# removed afterwards, so none is ever left to stand in for another build.
syso=(cmd/hops-helper/rsrc_windows_amd64.syso cmd/hops-helper/rsrc_windows_arm64.syso)
rm -f "${syso[@]}"
trap 'rm -f "${syso[@]}"' EXIT
(cd tools && go tool go-winres make --in ../cmd/hops-helper/winres/winres.json \
  --arch amd64,arm64 --out ../cmd/hops-helper/rsrc \
  --product-version "$version" --file-version "$version")
for f in "${syso[@]}"; do
  [[ -s "$f" ]] || { echo "✗ go-winres didn't make $f" >&2; exit 1; }
done

targets=(
  "windows amd64 ''  windows-amd64.exe"
  "windows arm64 ''  windows-arm64.exe"
  "linux   amd64 ''  linux-amd64"
  "linux   arm64 ''  linux-arm64"
  "linux   arm   7   linux-armv7"
  "darwin  amd64 ''  darwin-amd64"
  "darwin  arm64 ''  darwin-arm64"
)

for t in "${targets[@]}"; do
  read -r goos goarch goarm suffix <<<"$t"
  goarm="${goarm//\'/}"
  out="$dist/hops-helper-${version}-${suffix}"
  ldflags="-s -w -X main.version=${version}"
  # Windows too is a console program (no -H windowsgui): the install and
  # uninstall run from PowerShell and must show what they say. The service
  # itself runs as a startup task, with no window.
  echo "→ $out"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" GOARM="$goarm" \
    go build -trimpath -ldflags="$ldflags" -o "$out" ./cmd/hops-helper
  # The dev-only test code must not be in a release download. The build
  # settings (kept even in a stripped binary) must show no dev tag; the dev
  # flags' names are checked too, as a second net.
  if go version -m "$out" | grep -E '^[[:space:]]+build[[:space:]]+-tags=' | grep -qw dev; then
    echo "✗ $out was built with the dev tag" >&2
    exit 1
  fi
  if grep -q -a -e 'test-hops' -e 'test-code' -e 'test-folder' -e 'test-time-scale' "$out"; then
    echo "✗ $out contains dev-only code (the test flags)" >&2
    exit 1
  fi
  # A Windows download must carry the icon (all six sizes) and this
  # version's information.
  if [[ "$goos" == windows ]]; then
    (cd tools && go run ./checkres "../$out" "$version")
  fi
done

count=$(find "$dist" -maxdepth 1 -name "hops-helper-${version}-*" -type f | wc -l)
if [[ "$count" -ne 7 ]]; then
  echo "✗ expected 7 downloads in $dist, found $count" >&2
  exit 1
fi
(cd "$dist" && ls -l && sha256sum hops-helper-*)
