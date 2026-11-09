#!/usr/bin/env bash
# Builds the five HOPS helper release downloads into helper/dist/:
#   hops-helper-<version>-windows-amd64.exe   hops-helper-<version>-windows-arm64.exe
#   hops-helper-<version>-linux-amd64         hops-helper-<version>-linux-arm64
#   hops-helper-<version>-linux-armv7
# Each is the whole helper: run it and it installs itself for the account
# that ran it. Pure Go, no CGO, release build (no dev test flags).
# The release and CI workflows call this script; run it locally the same way.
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

targets=(
  "windows amd64 ''  windows-amd64.exe"
  "windows arm64 ''  windows-arm64.exe"
  "linux   amd64 ''  linux-amd64"
  "linux   arm64 ''  linux-arm64"
  "linux   arm   7   linux-armv7"
)

for t in "${targets[@]}"; do
  read -r goos goarch goarm suffix <<<"$t"
  goarm="${goarm//\'/}"
  out="$dist/hops-helper-${version}-${suffix}"
  ldflags="-s -w -X main.version=${version}"
  # Windows: a GUI program, so double-clicking it opens no console window;
  # it speaks through message boxes.
  [[ "$goos" == windows ]] && ldflags+=" -H windowsgui"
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
  if grep -q -a -e 'test-auto-allow' -e 'test-time-scale' "$out"; then
    echo "✗ $out contains dev-only code (the test flags)" >&2
    exit 1
  fi
done

count=$(find "$dist" -maxdepth 1 -name "hops-helper-${version}-*" -type f | wc -l)
if [[ "$count" -ne 5 ]]; then
  echo "✗ expected 5 downloads in $dist, found $count" >&2
  exit 1
fi
(cd "$dist" && ls -l && sha256sum hops-helper-*)
